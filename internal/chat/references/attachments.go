package references

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/project"
)

var (
	_ chat.AttachmentVerifier     = (*Resolver)(nil)
	_ chat.ProjectPictureVerifier = (*Resolver)(nil)
)

// VerifyAttachment turns a client claim about an image or a 3D model into the
// canonical platform facts. Every ID is checked against the owner, and every
// Task or capture against the chat session, before it is returned. A claim
// that fails any check is rejected without saying which ID was wrong, and a
// claim never carries an upstream URL or ID.
func (resolver *Resolver) VerifyAttachment(
	ctx context.Context,
	ownerID, sessionID string,
	ref chat.AttachmentRef,
) (chat.Attachment, error) {
	if ownerID == "" || sessionID == "" {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	owner := generation.OwnerID(ownerID)
	var (
		attachment chat.Attachment
		err        error
	)
	switch ref.Kind {
	case chat.AttachmentKindImage:
		attachment, err = resolver.verifyImage(ctx, owner, sessionID, ref)
	case chat.AttachmentKindModel:
		attachment, err = resolver.verifyModel(ctx, owner, sessionID, ref)
	default:
		err = chat.ErrAttachmentRejected
	}
	if err != nil {
		return chat.Attachment{}, rejection(err)
	}
	attachment.ImageSlot = ref.ImageSlot
	return attachment, nil
}

// rejection hides why a claim failed, except that the storage could not answer
// (#1300). The cause is kept as text for the log, never as a typed error.
func rejection(err error) error {
	if errors.Is(err, chat.ErrAttachmentUnverified) || generation.IsCode(err, generation.ErrUnavailable) {
		return fmt.Errorf("%w: %v", chat.ErrAttachmentUnverified, err)
	}
	return chat.ErrAttachmentRejected
}

// VerifyProjectPicture turns a client claim about a Task picture of another
// session into the canonical facts when the turn's frozen project registers
// exactly that (task, asset) pair (#1283). It is the rule taskReferenceAllowed
// applies to an @projectN picture, so a picture accepted here is one a
// generation of the same turn may read. projectID comes from the stored
// session, never from the claim; VerifyAttachment keeps its session rule.
// Nothing is copied: the attachment names the Task picture itself.
func (resolver *Resolver) VerifyProjectPicture(
	ctx context.Context,
	ownerID, projectID string,
	ref chat.AttachmentRef,
) (chat.Attachment, error) {
	if ownerID == "" || projectID == "" || resolver.projectReferences == nil ||
		ref.Kind != chat.AttachmentKindImage || ref.CaptureID != "" {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	taskID, assetID := generation.TaskID(ref.TaskID), generation.AssetID(ref.AssetID)
	if value := strings.TrimSpace(ref.URL); value != "" {
		referencePath, err := resolver.localPath(value)
		if err != nil {
			return chat.Attachment{}, chat.ErrAttachmentRejected
		}
		values, matched := matchRoute(resolver.taskAssetRoute, referencePath)
		if !matched || len(values) != 2 {
			return chat.Attachment{}, chat.ErrAttachmentRejected
		}
		taskID, assetID = generation.TaskID(values[0]), generation.AssetID(values[1])
	}
	if taskID == "" || assetID == "" || !claimNamesTaskAsset(ref, taskID, assetID) {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	owner := generation.OwnerID(ownerID)
	registered, err := resolver.projectReferences.RegisteredPicture(ctx, ownerID, projectID, string(taskID), string(assetID))
	if err != nil {
		return chat.Attachment{}, fmt.Errorf("%w: %v", chat.ErrAttachmentUnverified, err)
	}
	if !registered {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	task, err := resolver.tasks.Get(ctx, owner, taskID)
	if err != nil {
		return chat.Attachment{}, rejection(err)
	}
	if task.ID != taskID || task.OwnerID != owner {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	attachment, err := resolver.taskPicture(task, assetID)
	if err != nil {
		return chat.Attachment{}, err
	}
	attachment.ImageSlot = ref.ImageSlot
	return attachment, nil
}

// ItemReferenceAttachments turns the stored references of one production-list
// item into the attachments its sub-session starts with (#328). The item row
// was verified by the service, so this server path does not apply the client's
// session rule: a picture of the proposal session is the source of a different
// session's turn by design. It accepts exactly the frozen references and
// still checks the owner (and that a Task picture is a file of that Task);
// VerifyAttachment stays as strict as before and never reads item context.
//
// A stored crop is attached with the crop role (#331), and the scene picture
// it was cut from follows once per item set with the source_scene role, so the
// Agent reads the crop as the identity/composition reference and the scene as
// the style reference. A source that cannot be read any more (deleted after
// the cut) is left out; the crop is still usable.
func (resolver *Resolver) ItemReferenceAttachments(
	ctx context.Context,
	ownerID string,
	references []project.Reference,
) ([]chat.Attachment, error) {
	owner := generation.OwnerID(ownerID)
	if owner == "" {
		return nil, chat.ErrAttachmentRejected
	}
	result := make([]chat.Attachment, 0, len(references))
	attached := map[generation.AssetID]bool{}
	var sources []generation.AssetID
	for _, reference := range references {
		attachment, source, err := resolver.itemReferenceAttachment(ctx, owner, reference)
		if err != nil {
			return nil, err
		}
		if attachment.AssetID != "" {
			attached[generation.AssetID(attachment.AssetID)] = true
		}
		if source != "" && !attached[source] && !slices.Contains(sources, source) {
			sources = append(sources, source)
		}
		result = append(result, attachment)
	}
	for _, source := range sources {
		if attached[source] {
			// A later explicit reference already attached this picture.
			continue
		}
		attachment, err := resolver.itemSourceAttachment(ctx, owner, source)
		if err != nil {
			continue
		}
		result = append(result, attachment)
	}
	return result, nil
}

// itemReferenceAttachment turns one frozen reference into its attachment and
// reports the source scene of a crop (empty for other references). The crop
// role comes from the stored provenance, never from a client claim.
func (resolver *Resolver) itemReferenceAttachment(
	ctx context.Context,
	owner generation.OwnerID,
	reference project.Reference,
) (chat.Attachment, generation.AssetID, error) {
	if !reference.Valid() {
		return chat.Attachment{}, "", chat.ErrAttachmentRejected
	}
	if reference.InputAssetID != "" {
		id := generation.AssetID(reference.InputAssetID)
		asset, body, err := resolver.inputs.OpenOwned(ctx, owner, id)
		if err != nil {
			return chat.Attachment{}, "", err
		}
		if err := body.Close(); err != nil {
			return chat.Attachment{}, "", err
		}
		role, source := chat.AttachmentRoleUpload, generation.AssetID("")
		if resolver.crops != nil {
			if cropSource, found, err := resolver.crops.CropSource(ctx, owner, id); err != nil {
				return chat.Attachment{}, "", err
			} else if found {
				role, source = chat.AttachmentRoleCrop, cropSource
			}
		}
		if role == chat.AttachmentRoleUpload && resolver.renderAssetType != "" && asset.AssetType == resolver.renderAssetType {
			role = chat.AttachmentRoleRender
		}
		return chat.Attachment{
			Kind:    chat.AttachmentKindImage,
			Role:    role,
			AssetID: string(id),
			URL:     resolver.inputAssetURL(id),
		}, source, nil
	}
	taskID := generation.TaskID(reference.TaskID)
	assetID := generation.AssetID(reference.AssetID)
	task, err := resolver.tasks.Get(ctx, owner, taskID)
	if err != nil {
		return chat.Attachment{}, "", err
	}
	if task.ID != taskID || task.OwnerID != owner {
		return chat.Attachment{}, "", chat.ErrAttachmentRejected
	}
	found := false
	for _, asset := range task.Assets {
		if asset.ID == assetID {
			found = true
			break
		}
	}
	if !found {
		return chat.Attachment{}, "", chat.ErrAttachmentRejected
	}
	return chat.Attachment{
		Kind:    chat.AttachmentKindImage,
		Role:    chat.AttachmentRoleGenerated,
		AssetID: string(assetID),
		TaskID:  string(taskID),
		URL:     resolver.taskAssetURL(taskID, assetID),
	}, "", nil
}

// itemSourceAttachment attaches the scene picture a crop was cut from with the
// source_scene role. The owner check is the ordinary input-asset one; a source
// that cannot be opened is an error the caller skips.
func (resolver *Resolver) itemSourceAttachment(
	ctx context.Context,
	owner generation.OwnerID,
	id generation.AssetID,
) (chat.Attachment, error) {
	_, body, err := resolver.inputs.OpenOwned(ctx, owner, id)
	if err != nil {
		return chat.Attachment{}, err
	}
	if err := body.Close(); err != nil {
		return chat.Attachment{}, err
	}
	return chat.Attachment{
		Kind:    chat.AttachmentKindImage,
		Role:    chat.AttachmentRoleSourceScene,
		AssetID: string(id),
		URL:     resolver.inputAssetURL(id),
	}, nil
}

func (resolver *Resolver) verifyImage(
	ctx context.Context,
	owner generation.OwnerID,
	sessionID string,
	ref chat.AttachmentRef,
) (chat.Attachment, error) {
	if ref.CaptureID != "" {
		return resolver.verifyCapture(ctx, owner, sessionID, ref)
	}
	value := strings.TrimSpace(ref.URL)
	if strings.HasPrefix(value, "data:") {
		// A pasted or uploaded picture has no platform identity yet; the
		// reference resolver uploads it as an owned input asset when used.
		if ref.AssetID != "" || ref.TaskID != "" {
			return chat.Attachment{}, chat.ErrAttachmentRejected
		}
		return chat.Attachment{Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload}, nil
	}
	if value != "" {
		referencePath, err := resolver.localPath(value)
		if err != nil {
			return chat.Attachment{}, err
		}
		for _, route := range resolver.inputAssetRoutes {
			if values, matched := matchRoute(route, referencePath); matched && len(values) == 1 {
				return resolver.verifyInputAsset(ctx, owner, ref, generation.AssetID(values[0]))
			}
		}
		if values, matched := matchRoute(resolver.taskAssetRoute, referencePath); matched && len(values) == 2 {
			return resolver.verifyTaskAsset(ctx, owner, sessionID, ref,
				generation.TaskID(values[0]), generation.AssetID(values[1]))
		}
		if values, matched := matchRoute(resolver.generatedImageRoute, referencePath); matched && len(values) == 1 {
			return resolver.verifyLegacyGenerated(ctx, owner, sessionID, ref, values[0])
		}
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	switch {
	case ref.TaskID != "" && ref.AssetID != "":
		return resolver.verifyTaskAsset(ctx, owner, sessionID, ref,
			generation.TaskID(ref.TaskID), generation.AssetID(ref.AssetID))
	case ref.AssetID != "" && ref.TaskID == "":
		return resolver.verifyInputAsset(ctx, owner, ref, generation.AssetID(ref.AssetID))
	}
	return chat.Attachment{}, chat.ErrAttachmentRejected
}

func (resolver *Resolver) verifyInputAsset(
	ctx context.Context,
	owner generation.OwnerID,
	ref chat.AttachmentRef,
	id generation.AssetID,
) (chat.Attachment, error) {
	if ref.TaskID != "" || ref.CaptureID != "" || (ref.AssetID != "" && ref.AssetID != string(id)) {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	if records, ok := resolver.inputs.(InputAssetRecords); ok && ref.RecordOnly {
		if _, err := records.OwnedInputAsset(ctx, owner, id); err != nil {
			return chat.Attachment{}, err
		}
		return chat.Attachment{Kind: chat.AttachmentKindImage, Role: chat.AttachmentRoleUpload,
			AssetID: string(id), URL: resolver.inputAssetURL(id)}, nil
	}
	asset, body, err := resolver.inputs.OpenOwned(ctx, owner, id)
	if err != nil {
		return chat.Attachment{}, err
	}
	if err := body.Close(); err != nil {
		return chat.Attachment{}, err
	}
	role := chat.AttachmentRoleUpload
	// A crop_image_regions crop shown as a picture of a reply (#552) keeps the
	// crop role, from the stored provenance like an item reference, so it is
	// never labelled as the person's own upload.
	if resolver.crops != nil {
		if _, found, err := resolver.crops.CropSource(ctx, owner, id); err != nil {
			return chat.Attachment{}, err
		} else if found {
			role = chat.AttachmentRoleCrop
		}
	}
	if role == chat.AttachmentRoleUpload && resolver.renderAssetType != "" && asset.AssetType == resolver.renderAssetType {
		role = chat.AttachmentRoleRender
	}
	return chat.Attachment{
		Kind:    chat.AttachmentKindImage,
		Role:    role,
		AssetID: string(id),
		URL:     resolver.inputAssetURL(id),
	}, nil
}

// ownedSessionTask loads a Task of the owner that belongs to this session. A
// picture may also come from a Task made outside any chat (allowUnscoped); a
// model is always a Task this session may read, like the processing tools
// require. A sibling session or another owner is never accepted.
func (resolver *Resolver) ownedSessionTask(
	ctx context.Context,
	owner generation.OwnerID,
	sessionID string,
	id generation.TaskID,
	allowUnscoped bool,
) (generation.Task, error) {
	task, err := resolver.tasks.Get(ctx, owner, id)
	if err != nil {
		return generation.Task{}, err
	}
	if task.ID != id || task.OwnerID != owner {
		return generation.Task{}, chat.ErrAttachmentRejected
	}
	if task.SessionID == sessionID || (allowUnscoped && task.SessionID == "") {
		return task, nil
	}
	// A branch session may reuse a Task of any ancestor session (#186), not
	// just its direct parent. The scope is the branch's own refs; the owner
	// check above is never loosened for another owner or a sibling session.
	if resolver.taskInSession != nil && task.SessionID != "" {
		allowed, err := resolver.taskInSession(ctx, owner, sessionID, id)
		if err != nil {
			return generation.Task{}, fmt.Errorf("%w: %v", chat.ErrAttachmentUnverified, err)
		}
		if allowed {
			return task, nil
		}
	}
	return generation.Task{}, chat.ErrAttachmentRejected
}

func (resolver *Resolver) verifyTaskAsset(
	ctx context.Context,
	owner generation.OwnerID,
	sessionID string,
	ref chat.AttachmentRef,
	taskID generation.TaskID,
	assetID generation.AssetID,
) (chat.Attachment, error) {
	if !claimNamesTaskAsset(ref, taskID, assetID) {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	task, err := resolver.ownedSessionTask(ctx, owner, sessionID, taskID, true)
	if err != nil {
		return chat.Attachment{}, err
	}
	return resolver.taskPicture(task, assetID)
}

// claimNamesTaskAsset reports whether the IDs a claim carries agree with the
// Task picture its URL names.
func claimNamesTaskAsset(ref chat.AttachmentRef, taskID generation.TaskID, assetID generation.AssetID) bool {
	return ref.CaptureID == "" &&
		(ref.TaskID == "" || ref.TaskID == string(taskID)) &&
		(ref.AssetID == "" || ref.AssetID == string(assetID))
}

// taskPicture is the attachment of one asset of a Task the caller has already
// checked for the owner and its scope.
func (resolver *Resolver) taskPicture(task generation.Task, assetID generation.AssetID) (chat.Attachment, error) {
	for _, asset := range task.Assets {
		if asset.ID == assetID {
			return chat.Attachment{
				Kind:    chat.AttachmentKindImage,
				Role:    chat.AttachmentRoleGenerated,
				AssetID: string(assetID),
				TaskID:  string(task.ID),
				URL:     resolver.taskAssetURL(task.ID, assetID),
			}, nil
		}
	}
	return chat.Attachment{}, chat.ErrAttachmentRejected
}

func (resolver *Resolver) verifyLegacyGenerated(
	ctx context.Context,
	owner generation.OwnerID,
	sessionID string,
	ref chat.AttachmentRef,
	filename string,
) (chat.Attachment, error) {
	taskID, ordinal, ok := parseGeneratedFilename(resolver.legacyGeneratedImage, filename)
	if !ok || ref.CaptureID != "" || (ref.TaskID != "" && ref.TaskID != string(taskID)) {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	task, err := resolver.ownedSessionTask(ctx, owner, sessionID, taskID, true)
	if err != nil {
		return chat.Attachment{}, err
	}
	asset, found := generatedAsset(resolver.legacyGeneratedImage, task.Assets, ordinal)
	if ref.AssetID != "" && (!found || ref.AssetID != string(asset.ID)) {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	attachment := chat.Attachment{
		Kind:   chat.AttachmentKindImage,
		Role:   chat.AttachmentRoleGenerated,
		TaskID: string(taskID),
	}
	if found {
		attachment.AssetID = string(asset.ID)
		attachment.URL = resolver.taskAssetURL(taskID, asset.ID)
	}
	return attachment, nil
}

func (resolver *Resolver) verifyCapture(
	ctx context.Context,
	owner generation.OwnerID,
	sessionID string,
	ref chat.AttachmentRef,
) (chat.Attachment, error) {
	if resolver.captures == nil {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	record, err := resolver.captures.Get(ctx, string(owner), ref.CaptureID)
	if err != nil {
		return chat.Attachment{}, err
	}
	if record.ID != ref.CaptureID || record.OwnerID != string(owner) || record.SessionID != sessionID ||
		(ref.AssetID != "" && ref.AssetID != record.ScreenshotAssetID) ||
		(ref.TaskID != "" && ref.TaskID != record.SourceTaskID) {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	assetID := generation.AssetID(record.ScreenshotAssetID)
	if value := strings.TrimSpace(ref.URL); value != "" {
		// The picture the claim describes must be the capture's own screenshot,
		// like a Task picture must be a file of the claimed Task; otherwise the
		// capture lineage would be recorded on an unrelated picture.
		picture, err := resolver.verifyImage(ctx, owner, sessionID, chat.AttachmentRef{Kind: chat.AttachmentKindImage, URL: value})
		if err != nil || picture.AssetID != record.ScreenshotAssetID {
			return chat.Attachment{}, chat.ErrAttachmentRejected
		}
	}
	_, body, err := resolver.inputs.OpenOwned(ctx, owner, assetID)
	if err != nil {
		return chat.Attachment{}, err
	}
	if err := body.Close(); err != nil {
		return chat.Attachment{}, err
	}
	return chat.Attachment{
		Kind:      chat.AttachmentKindImage,
		Role:      chat.AttachmentRoleCapture,
		AssetID:   record.ScreenshotAssetID,
		TaskID:    record.SourceTaskID,
		CaptureID: record.ID,
		URL:       resolver.inputAssetURL(assetID),
	}, nil
}

func (resolver *Resolver) verifyModel(
	ctx context.Context,
	owner generation.OwnerID,
	sessionID string,
	ref chat.AttachmentRef,
) (chat.Attachment, error) {
	if resolver.modelAssetRole == "" || ref.CaptureID != "" {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	taskID := generation.TaskID(ref.TaskID)
	thumbnailURL := ""
	if value := strings.TrimSpace(ref.URL); value != "" {
		// The picture of a model must be a file of that same Task.
		picture, err := resolver.verifyImage(ctx, owner, sessionID, chat.AttachmentRef{Kind: chat.AttachmentKindImage, URL: value})
		if err != nil || picture.TaskID == "" || (taskID != "" && picture.TaskID != string(taskID)) {
			return chat.Attachment{}, chat.ErrAttachmentRejected
		}
		taskID = generation.TaskID(picture.TaskID)
		thumbnailURL = picture.URL
	}
	if taskID == "" {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	task, err := resolver.ownedSessionTask(ctx, owner, sessionID, taskID, false)
	if err != nil {
		return chat.Attachment{}, err
	}
	if task.State != generation.TaskSucceeded {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	modelAsset := ""
	for _, asset := range task.Assets {
		if asset.Role != resolver.modelAssetRole || asset.StorageKey == "" {
			continue
		}
		if ref.AssetID != "" && ref.AssetID != string(asset.ID) {
			continue
		}
		modelAsset = string(asset.ID)
		break
	}
	if modelAsset == "" {
		return chat.Attachment{}, chat.ErrAttachmentRejected
	}
	return chat.Attachment{
		Kind:    chat.AttachmentKindModel,
		Role:    chat.AttachmentRoleGenerated,
		AssetID: modelAsset,
		TaskID:  string(task.ID),
		URL:     thumbnailURL,
	}, nil
}

func (resolver *Resolver) inputAssetURL(id generation.AssetID) string {
	return renderRoute(resolver.inputAssetRoutes[0], string(id))
}

func (resolver *Resolver) taskAssetURL(task generation.TaskID, asset generation.AssetID) string {
	return renderRoute(resolver.taskAssetRoute, string(task), string(asset))
}

// renderRoute fills the {placeholders} of a route template in order.
func renderRoute(template string, values ...string) string {
	parts := strings.Split(template, "/")
	next := 0
	for index, part := range parts {
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") && next < len(values) {
			parts[index] = values[next]
			next++
		}
	}
	return strings.Join(parts, "/")
}
