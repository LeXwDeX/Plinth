package chat

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/project"
)

// verifiedAttachments is the outcome of checking a turn's claims against the
// owner and session, before handles are given out.
type verifiedAttachments struct {
	// images has one entry per message image, in order.
	images        []Attachment
	imageVerified []bool
	// selection holds the verified selected objects, without handles.
	selection []Attachment
	// mentions has one entry per mention that names a verified object.
	mentions []verifiedMention
	// droppedMentions are the tokens left as plain text.
	droppedMentions []string
	// unavailableModels are the dropped tokens that claimed a 3D model.
	unavailableModels []string
	// picked is true when selection is the session's picked candidate and the
	// client sent no selection of its own.
	picked bool
}

// carryChoiceTurnAttachments gives a card answer the pictures and the
// multiview group its card was opened on (#381). The page sends a card answer
// with no attachment of its own, so without this the continuation would judge
// the same design on the low-resolution copy history keeps. Only a turn that
// claims nothing itself is filled, and only from the user message the answered
// card belongs to; the claims then run through the usual verification.
func (service *Service) carryChoiceTurnAttachments(ctx context.Context, command *StartTurn) {
	answer := command.ChoiceAnswer
	if answer == nil || service.choices == nil || service.repository == nil {
		return
	}
	if len(command.ImageURLs) > 0 || len(command.Attachments) > 0 || len(command.Selection) > 0 || len(command.Mentions) > 0 ||
		command.Options.Multiview != nil {
		return
	}
	card, err := service.choices.GetChoice(ctx, command.OwnerID, command.SessionID, answer.ChoiceID)
	if err != nil || card.AssistantMessageID == "" {
		return
	}
	history, err := service.repository.ListMessages(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return
	}
	source := -1
	for index := len(history) - 1; index >= 0; index-- {
		if history[index].ID == card.AssistantMessageID {
			source = index
			break
		}
	}
	if source < 0 {
		return
	}
	for index := source - 1; index >= 0; index-- {
		message := history[index]
		if message.Role != service.userRole {
			continue
		}
		command.ImageURLs = append([]string(nil), message.ImageURLs...)
		for _, attachment := range message.Attachments {
			ref := AttachmentRef{Kind: attachment.Kind, AssetID: attachment.AssetID,
				TaskID: attachment.TaskID, CaptureID: attachment.CaptureID, ImageSlot: attachment.ImageSlot}
			if attachment.Role == AttachmentRoleSelection {
				// A selected object is not one of the message's images: it keeps
				// its own picture URL and claims no image slot.
				ref.ImageSlot, ref.URL = 0, attachment.URL
				command.Selection = append(command.Selection, ref)
				continue
			}
			if attachment.Kind == AttachmentKindImage && attachment.ImageSlot > 0 {
				command.Attachments = append(command.Attachments, ref)
			}
		}
		command.Options.Multiview = message.Multiview
		return
	}
}

// carryChoiceTurnSkill gives a card answer the Skill of the turn that opened
// the card (#1447), whatever the page has picked meanwhile, so a refresh, a
// restart or an answer from another tab continue the same way. A card whose
// turn cannot be read continues without one.
func (service *Service) carryChoiceTurnSkill(ctx context.Context, command *StartTurn) {
	if command.ChoiceAnswer == nil {
		return
	}
	command.Options.SkillID, command.Options.SkillName = "", ""
	if service.choices == nil {
		return
	}
	card, err := service.choices.GetChoice(ctx, command.OwnerID, command.SessionID, command.ChoiceAnswer.ChoiceID)
	if err != nil || card.AssistantMessageID == "" {
		return
	}
	opened, err := service.repository.GetTurn(ctx, command.OwnerID, command.SessionID, card.AssistantMessageID)
	if err != nil {
		return
	}
	command.Options.SkillID, command.Options.SkillName = opened.Options.SkillID, opened.Options.SkillName
	command.Options.SkillCarried = opened.Options.SkillID != ""
}

// verifyTurnClaim verifies one picture claim of a turn: first for the owner and
// session like every claim, then as a picture the turn's frozen project
// registers (#1283). The project tab puts such a picture on the board although
// another session made it, and the turn can already use it as @projectN.
func (service *Service) verifyTurnClaim(ctx context.Context, command StartTurn, ref AttachmentRef) (Attachment, error) {
	attachment, err := service.attachments.VerifyAttachment(ctx, command.OwnerID, command.SessionID, ref)
	if err == nil || ref.Kind != AttachmentKindImage || command.Options.ProjectID == "" {
		return attachment, err
	}
	verifier, ok := service.attachments.(ProjectPictureVerifier)
	if !ok {
		return attachment, err
	}
	picture, projectErr := verifier.VerifyProjectPicture(ctx, command.OwnerID, command.Options.ProjectID, ref)
	if projectErr != nil && errors.Is(err, ErrAttachmentUnverified) {
		return picture, err // the session's own answer is still unknown
	}
	return picture, projectErr
}

// verifyTurnAttachments verifies every claim of the turn. It never fails the
// turn: a claim that does not hold is demoted to a plain upload (message
// images) or dropped (selection), so an unverified ID can never reach the
// Agent or a tool. The IO happens before the session stream lock is taken.
func (service *Service) verifyTurnAttachments(ctx context.Context, command StartTurn) verifiedAttachments {
	policy := service.handles
	if !policy.Enabled() || service.attachments == nil {
		return verifiedAttachments{}
	}
	claims := map[int]AttachmentRef{}
	accepted := 0
	for _, ref := range command.Attachments {
		if policy.MaximumAttachments > 0 && accepted >= policy.MaximumAttachments {
			break
		}
		accepted++
		if ref.ImageSlot < 1 || ref.ImageSlot > len(command.ImageURLs) {
			continue
		}
		if _, claimed := claims[ref.ImageSlot]; !claimed {
			claims[ref.ImageSlot] = ref
		}
	}
	var result verifiedAttachments
	for index, imageURL := range command.ImageURLs {
		slot := index + 1
		ref, claimed := claims[slot]
		ref.Kind, ref.URL, ref.ImageSlot = AttachmentKindImage, imageURL, slot
		if !claimed {
			// No claim: an image that already is a platform URL still gets its
			// lineage when it verifies, but a failure is not a rejection.
			ref.AssetID, ref.TaskID, ref.CaptureID = "", "", ""
		}
		attachment, err := service.verifyTurnClaim(ctx, command, ref)
		result.imageVerified = append(result.imageVerified, err == nil)
		if err != nil {
			attachment = Attachment{Kind: AttachmentKindImage, Role: AttachmentRoleUpload}
		}
		attachment.Kind, attachment.ImageSlot, attachment.URL = AttachmentKindImage, slot, ""
		result.images = append(result.images, attachment)
	}
	canvasMarked := false
	for _, ref := range command.Selection {
		if policy.MaximumSelection > 0 && len(result.selection) >= policy.MaximumSelection {
			break
		}
		ref.ImageSlot = 0
		attachment, err := service.verifyTurnClaim(ctx, command, ref)
		if err != nil {
			continue
		}
		if attachment.AssetID == "" && attachment.TaskID == "" && attachment.CaptureID == "" && attachment.URL == "" {
			// A selected object without a platform identity or a picture (a
			// pasted data URI) would only get a handle that resolves to nothing.
			continue
		}
		if command.Options.InputSource != "" && !canvasMarked {
			canvasMarked = service.markCanvasSnapshot(ctx, command, ref, &attachment)
			if canvasMarked {
				service.reuseIdenticalSnapshot(ctx, command.OwnerID, command.SessionID, &attachment)
			}
		}
		duplicate := false
		for _, other := range result.selection {
			duplicate = duplicate || SameObject(other, attachment)
		}
		if !duplicate {
			result.selection = append(result.selection, attachment)
		}
	}
	if len(result.selection) == 0 && len(command.Selection) == 0 && len(command.Mentions) == 0 && !policy.NamesHandle(command.Content) {
		// Nothing is selected on the workspace and nothing is named: the
		// candidate the user picked ("选用") is the current object. A handle
		// written in the text or an `@` reference is the turn's target and wins
		// over any selection (#557), so the pick does not stand in then. It is
		// verified like any selection, so a pick whose Task is gone is not used.
		if pick, ok, err := service.SessionPick(ctx, command.OwnerID, command.SessionID); err == nil && ok {
			pick.Handle = ""
			result.selection = append(result.selection, pick)
			result.picked = true
		}
	}
	service.verifyMentions(ctx, command, &result)
	return result
}

// markCanvasSnapshot gives the artboard snapshot of a canvas turn its own role
// and layout (#272), so the Agent reads it as the layout the person arranged
// rather than as one more upload. Only a verified owned input asset qualifies
// (the snapshot is uploaded at send time; a generated picture or a capture is
// never relabelled). Its pixel size is read from the asset itself; the
// client's layer count is kept only within the Schema bound. A picture whose
// size cannot be read keeps the upload role. It reports whether it marked.
func (service *Service) markCanvasSnapshot(ctx context.Context, command StartTurn, ref AttachmentRef, attachment *Attachment) bool {
	if attachment.Kind != AttachmentKindImage || attachment.Role != AttachmentRoleUpload || attachment.AssetID == "" ||
		attachment.TaskID != "" || attachment.CaptureID != "" {
		return false
	}
	reader, ok := service.attachments.(ImageDimensionReader)
	if !ok {
		return false
	}
	width, height, err := reader.ImageDimensions(ctx, command.OwnerID, attachment.AssetID)
	if err != nil || width <= 0 || height <= 0 {
		return false
	}
	layers := ref.CanvasLayers
	if layers < 1 || (service.handles.MaximumCanvasLayers > 0 && layers > service.handles.MaximumCanvasLayers) {
		layers = 0
	}
	attachment.Role = AttachmentRoleCanvas
	attachment.Canvas = &CanvasLayout{Width: width, Height: height, Layers: layers,
		Sources: service.canvasSources(ctx, command, ref.CanvasSources)}
	return true
}

// reuseIdenticalSnapshot points an artboard snapshot at the earlier input
// asset of the session with the same bytes (#49). The board is uploaded again
// on every canvas turn, so an unchanged board arrives as a new asset; naming
// the earlier one lets the handle step keep its handle instead of giving the
// same picture one more @img. Only owned uploads (no Task, no capture) are
// compared, and a digest that cannot be read leaves the snapshot as it is.
func (service *Service) reuseIdenticalSnapshot(ctx context.Context, ownerID, sessionID string, attachment *Attachment) {
	digester, ok := service.attachments.(InputAssetDigester)
	if !ok {
		return
	}
	digest, err := digester.InputAssetDigest(ctx, ownerID, attachment.AssetID)
	if err != nil || digest == "" {
		return
	}
	history, err := service.repository.ListMessages(ctx, ownerID, sessionID)
	if err != nil {
		return
	}
	compared := map[string]bool{attachment.AssetID: true}
	for index := len(history) - 1; index >= 0; index-- {
		for _, candidate := range history[index].Attachments {
			if candidate.Kind != AttachmentKindImage || candidate.AssetID == "" || candidate.TaskID != "" ||
				candidate.CaptureID != "" || compared[candidate.AssetID] {
				continue
			}
			compared[candidate.AssetID] = true
			url := AttachmentURL(history[index], candidate)
			if url == "" {
				continue
			}
			if earlier, err := digester.InputAssetDigest(ctx, ownerID, candidate.AssetID); err == nil && earlier == digest {
				attachment.AssetID, attachment.URL = candidate.AssetID, url
				return
			}
		}
	}
}

// canvasSources verifies the picture layers an artboard snapshot claims to
// flatten and keeps the Tasks they come from (#189), so a tool that takes a
// source Task can resolve the snapshot back to the preview it shows. Each URL
// is verified like any image claim of the turn (owner, and for a Task the
// session or the turn's project, #1300); a layer without a Task (an upload, a drawing) or a claim that fails is left
// out, and the list never exceeds the Schema's layer bound.
func (service *Service) canvasSources(ctx context.Context, command StartTurn, urls []string) []string {
	var sources []string
	for index, url := range urls {
		if service.handles.MaximumCanvasLayers > 0 && index >= service.handles.MaximumCanvasLayers {
			break
		}
		layer, err := service.verifyTurnClaim(ctx, command, AttachmentRef{Kind: AttachmentKindImage, URL: url})
		if err != nil || layer.TaskID == "" || layer.CaptureID != "" || slices.Contains(sources, layer.TaskID) {
			continue
		}
		sources = append(sources, layer.TaskID)
	}
	return sources
}

// ItemReferenceResolver turns the stored references of one asset-list item
// into the attachments of its sub-session's turn (#328). The reference
// resolver implements it. The item row was verified by the service, so the
// path accepts exactly its frozen references; it never widens a client
// attachment claim, which VerifyAttachment still checks for the session.
type ItemReferenceResolver interface {
	ItemReferenceAttachments(ctx context.Context, ownerID string, references []project.Reference) ([]Attachment, error)
}

// applyItemTurnReferences adds the item's frozen references to the verified
// selection before handles are assigned. They ride as selection attachments,
// marked by the turn's AssetListItemID: the existing handle assignment, the
// @imgN lookup and selectedImageURLs then work unchanged, and the user
// message's unpictured labels tell the Agent which handles are available.
//
// A reference deleted since the list was confirmed never comes back, so it does
// not stop the item (#1430): the turn starts with the pictures that are left,
// and the returned note, which joins the turn's message, says so to the person
// and the Agent. Any other failure still fails the start.
func (service *Service) applyItemTurnReferences(
	ctx context.Context,
	ownerID, locale string,
	serverOptions *ServerTurnOptions,
	verified *verifiedAttachments,
) (string, error) {
	if serverOptions == nil || len(serverOptions.AssetListReferences) == 0 || !service.handles.Enabled() {
		return "", nil
	}
	resolver, ok := service.attachments.(ItemReferenceResolver)
	if !ok {
		return "", nil
	}
	missing := 0
	attachments, err := resolver.ItemReferenceAttachments(ctx, ownerID, serverOptions.AssetListReferences)
	if itemReferenceGone(err) {
		// Ask for each one alone to learn which are gone, then for the rest
		// together: the scene of several crops is attached once per set.
		var left []project.Reference
		for _, reference := range serverOptions.AssetListReferences {
			_, err := resolver.ItemReferenceAttachments(ctx, ownerID, []project.Reference{reference})
			switch {
			case err == nil:
				left = append(left, reference)
			case itemReferenceGone(err):
				missing++
			default:
				return "", err
			}
		}
		attachments, err = nil, nil
		if len(left) > 0 {
			attachments, err = resolver.ItemReferenceAttachments(ctx, ownerID, left)
		}
	}
	if err != nil {
		return "", err
	}
	for _, attachment := range attachments {
		duplicate := false
		for _, other := range verified.selection {
			duplicate = duplicate || SameObject(other, attachment)
		}
		if !duplicate {
			verified.selection = append(verified.selection, attachment)
		}
	}
	if missing == 0 || service.assetLists == nil {
		return "", nil
	}
	note := service.assetLists.Schema.Messages.ItemReferencesDeleted
	if policy := service.productionPlans; policy != nil && policy.Localize != nil {
		note = policy.Localize(locale, note)
	}
	return strings.ReplaceAll(note, "{count}", strconv.Itoa(missing)), nil
}

// itemReferenceGone reports a stored reference whose picture no longer exists,
// as opposed to a store that cannot answer now.
func itemReferenceGone(err error) bool {
	return generation.IsCode(err, generation.ErrNotFound) ||
		errors.Is(err, ErrAttachmentRejected) && !errors.Is(err, ErrAttachmentUnverified)
}

// applyTurnAttachments gives the verified attachments their handles and
// records them on the user message and, for the selection, on the turn
// options. It runs under the session stream lock so two turns of one session
// cannot hand out the same handle number.
func (service *Service) applyTurnAttachments(
	ctx context.Context,
	command StartTurn,
	verified verifiedAttachments,
	user *Message,
	options *TurnOptions,
) error {
	policy := service.handles
	if !policy.Enabled() || (len(verified.images) == 0 && len(verified.selection) == 0 && len(verified.mentions) == 0) {
		return nil
	}
	history, err := service.repository.ListMessages(ctx, command.OwnerID, command.SessionID)
	if err != nil {
		return err
	}
	// A selected object that the session already shows keeps its handle.
	known := func(attachment Attachment) (Attachment, bool) {
		for index := len(history) - 1; index >= 0; index-- {
			for _, candidate := range history[index].Attachments {
				if SameObject(candidate, attachment) {
					candidate.URL = AttachmentURL(history[index], candidate)
					candidate.ImageSlot = 0
					return candidate, true
				}
			}
		}
		return Attachment{}, false
	}
	pending := make([]Attachment, 0, len(verified.images)+len(verified.selection))
	pending = append(pending, verified.images...)
	type selectionSlot struct {
		existing Attachment
		found    bool
		imageIdx int
		newIdx   int
	}
	slots := make([]selectionSlot, len(verified.selection))
	for index, attachment := range verified.selection {
		slot := selectionSlot{imageIdx: -1, newIdx: -1}
		if existing, found := known(attachment); found {
			slot.existing, slot.found = existing, true
		} else {
			for imageIndex, candidate := range verified.images {
				if SameObject(candidate, attachment) {
					slot.imageIdx = imageIndex
				}
			}
			if slot.imageIdx < 0 {
				slot.newIdx = len(pending)
				pending = append(pending, attachment)
			}
		}
		slots[index] = slot
	}
	mentionSlots := make([]int, len(verified.mentions))
	for index, mention := range verified.mentions {
		mentionSlots[index] = -1
		if mention.imageIndex >= 0 {
			continue
		}
		if _, found := known(mention.attachment); found {
			continue
		}
		duplicate := false
		for pendingIndex, other := range pending {
			if SameObject(other, mention.attachment) {
				mentionSlots[index], duplicate = pendingIndex, true
				break
			}
		}
		if !duplicate {
			mentionSlots[index] = len(pending)
			pending = append(pending, mention.attachment)
		}
	}
	assigned := policy.Assign(history, pending)
	user.Attachments = assigned
	if len(command.AttachmentPurposes) > 0 {
		options.AttachmentPurposes = make(map[string]string, len(command.AttachmentPurposes))
		for _, purpose := range command.AttachmentPurposes {
			options.AttachmentPurposes[assigned[purpose.ImageSlot-1].Handle] = purpose.Purpose
		}
	}
	options.Selection = nil
	options.SelectionPicked = verified.picked
	for index, slot := range slots {
		switch {
		case slot.found:
			existing := slot.existing
			if verified.selection[index].Role == AttachmentRoleCanvas {
				// The same picture sent again as the artboard (an unchanged
				// board uploads the same asset) keeps its handle; this turn
				// reads it as the layout measured now.
				existing.Role, existing.Canvas = AttachmentRoleCanvas, verified.selection[index].Canvas
			}
			options.Selection = append(options.Selection, existing)
		case slot.imageIdx >= 0:
			picked := assigned[slot.imageIdx]
			picked.URL = command.ImageURLs[picked.ImageSlot-1]
			picked.ImageSlot = 0
			picked.Role = verified.selection[index].Role
			picked.Canvas = verified.selection[index].Canvas
			options.Selection = append(options.Selection, picked)
		default:
			options.Selection = append(options.Selection, assigned[slot.newIdx])
		}
	}
	handles := map[string]string{}
	for index, mention := range verified.mentions {
		switch {
		case mention.imageIndex >= 0:
			handles[mention.token] = assigned[mention.imageIndex].Handle
		case mentionSlots[index] >= 0:
			handles[mention.token] = assigned[mentionSlots[index]].Handle
		default:
			if existing, found := known(mention.attachment); found {
				handles[mention.token] = existing.Handle
			}
		}
	}
	for token, handle := range handles {
		if handle == "" {
			delete(handles, token)
		}
	}
	if len(handles) > 0 {
		user.Content = rewriteMentions(user.Content, handles)
	}
	return nil
}

// AttachResults records the generated pictures of an assistant message as
// structured attachments with handles. modelTasks names the Tasks whose
// result is a 3D model: the pictures of such a Task are the model's preview
// (the render of the built model and any picture the provider drew before
// modelling), never 2D candidates. The first of them becomes the model
// attachment and shows in its ImageSlot; every further picture of the same
// Task, and a picture whose model does not verify, gets no attachment and so
// no image handle. Only a Task outside modelTasks yields image attachments.
// Anything that does not verify for the owner and session is left without an
// attachment; the picture itself is unaffected. Existing attachments keep
// their handles, so the call is repeatable.
func (service *Service) AttachResults(
	ctx context.Context,
	ownerID string,
	message *Message,
	modelTasks map[string]bool,
) {
	policy := service.handles
	if !policy.Enabled() || service.attachments == nil {
		return
	}
	var pending []Attachment
	covered := map[string]bool{}
	for _, existing := range message.Attachments {
		if existing.Kind == AttachmentKindModel {
			covered[existing.TaskID] = true
		}
	}
	for index, imageURL := range message.ImageURLs {
		slot := index + 1
		if _, done := AttachmentForSlot(*message, slot); done || imageURL == "" {
			continue
		}
		picture, err := service.attachments.VerifyAttachment(ctx, ownerID, message.SessionID,
			AttachmentRef{Kind: AttachmentKindImage, URL: imageURL, ImageSlot: slot})
		if err != nil {
			continue
		}
		if picture.TaskID != "" && modelTasks[picture.TaskID] {
			// A picture of a model Task previews the model; it must not look
			// like a 2D candidate that can be picked or edited.
			if covered[picture.TaskID] {
				continue
			}
			model, err := service.attachments.VerifyAttachment(ctx, ownerID, message.SessionID,
				AttachmentRef{Kind: AttachmentKindModel, TaskID: picture.TaskID, URL: imageURL, ImageSlot: slot})
			if err != nil {
				continue
			}
			model.URL = ""
			covered[model.TaskID] = true
			pending = append(pending, model)
			continue
		}
		picture.URL = ""
		pending = append(pending, picture)
	}
	taskIDs := make([]string, 0, len(modelTasks))
	for taskID, isModel := range modelTasks {
		if isModel {
			taskIDs = append(taskIDs, taskID)
		}
	}
	sort.Strings(taskIDs)
	for _, taskID := range taskIDs {
		if covered[taskID] {
			continue
		}
		model, err := service.attachments.VerifyAttachment(ctx, ownerID, message.SessionID,
			AttachmentRef{Kind: AttachmentKindModel, TaskID: taskID})
		if err == nil {
			covered[taskID] = true
			pending = append(pending, model)
		}
	}
	if len(pending) == 0 {
		return
	}
	history, err := service.repository.ListMessages(ctx, ownerID, message.SessionID)
	if err != nil {
		return
	}
	// The message's own attachments count for numbering even when the stored
	// copy of the message does not carry them yet.
	history = append(history, Message{Attachments: message.Attachments})
	message.Attachments = append(append([]Attachment(nil), message.Attachments...), policy.Assign(history, pending)...)
}

// MentionRef is one `@` reference of a message: the token written in the text
// and the client's claim about the picture it names.
type MentionRef struct {
	Token string
	Ref   AttachmentRef
}

// verifiedMention is a mention whose claim holds. imageIndex is the message
// image it names (ImageSlot) or -1.
type verifiedMention struct {
	token      string
	attachment Attachment
	imageIndex int
}

// maximumMentionTokenRunes bounds a token; a handle or a picture's name is far shorter.
const maximumMentionTokenRunes = 64

// verifyMentions checks every mention against the owner and session. A token
// that is not written in the text as a whole word, is repeated, or whose claim
// does not hold is dropped, never an error: the text stays as the person wrote it.
func (service *Service) verifyMentions(ctx context.Context, command StartTurn, result *verifiedAttachments) {
	policy := service.handles
	seen := map[string]bool{}
	for _, mention := range command.Mentions {
		token := strings.TrimSpace(mention.Token)
		if token == "" || utf8.RuneCountInString(token) > maximumMentionTokenRunes {
			continue
		}
		if seen[token] {
			continue
		}
		seen[token] = true
		if !policy.Enabled() || service.attachments == nil || !mentionsToken(command.Content, token) {
			result.droppedMentions = append(result.droppedMentions, token)
			continue
		}
		if _, _, isHandle := policy.Parse(token); isHandle && mention.Ref.empty() {
			// A handle of the session needs no claim: it is resolved from the history when used.
			continue
		}
		ref := mention.Ref
		if ref.Kind == "" {
			ref.Kind = AttachmentKindImage
		}
		if ref.ImageSlot >= 1 && ref.ImageSlot <= len(result.images) {
			result.mentions = append(result.mentions, verifiedMention{token: token, imageIndex: ref.ImageSlot - 1})
			continue
		}
		ref.ImageSlot = 0
		attachment, err := service.verifyTurnClaim(ctx, command, ref)
		if err != nil || (attachment.AssetID == "" && attachment.TaskID == "" && attachment.CaptureID == "" && attachment.URL == "") {
			result.droppedMentions = append(result.droppedMentions, token)
			if ref.Kind == AttachmentKindModel {
				result.unavailableModels = append(result.unavailableModels, token)
			}
			continue
		}
		result.mentions = append(result.mentions, verifiedMention{token: token, attachment: attachment, imageIndex: -1})
	}
	// A model's version name that came without a claim that holds (typed by
	// hand, or a message sent again after the model was gone) names nothing.
	for _, token := range policy.modelNamesIn(command.Content) {
		if !slices.ContainsFunc(result.mentions, func(mention verifiedMention) bool { return mention.token == token }) &&
			!slices.Contains(result.unavailableModels, token) {
			result.unavailableModels = append(result.unavailableModels, token)
		}
	}
}

// modelNamesIn lists the version names of 3D models a text writes as mentions.
func (policy HandlePolicy) modelNamesIn(text string) []string {
	before, after, found := strings.Cut(policy.ModelNameToken, "{version}")
	if !policy.Enabled() || !found {
		return nil
	}
	var names []string
	for _, token := range regexp.MustCompile(regexp.QuoteMeta(before)+`[0-9]+`+regexp.QuoteMeta(after)).FindAllString(text, -1) {
		if mentionsToken(text, token) && !slices.Contains(names, token) {
			names = append(names, token)
		}
	}
	return names
}

// isMentionBoundary reports whether a mention may start right after r. Chinese is written without a space
// before "@" ("改成@版本1"), so anything but an ASCII letter, digit or underscore will do (#149); those keep
// an e-mail address or "a@b" plain text. Keep in step with activeMention and mentionsToken in
// src/lib/chat/mentions.ts.
func isMentionBoundary(r rune) bool {
	return !isMentionWordRune(r)
}

// isMentionWordRune reports whether r continues a token. Only ASCII letters, digits and underscore do, so
// a CJK character or punctuation may follow a mention ("@图层2改成红色"). Keep in step with mentionsToken in
// src/lib/chat/mentions.ts.
func isMentionWordRune(r rune) bool {
	return r == '_' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

// mentionSpans finds the whole-word occurrences of token in text: it starts at
// the beginning or after anything but an ASCII word character, and is not followed by an
// ASCII letter, digit or underscore.
func mentionSpans(text, token string) [][2]int {
	var spans [][2]int
	for offset := 0; offset <= len(text)-len(token); {
		at := strings.Index(text[offset:], token)
		if at < 0 {
			break
		}
		start := offset + at
		end := start + len(token)
		offset = end
		if start > 0 {
			previous, _ := utf8.DecodeLastRuneInString(text[:start])
			if !isMentionBoundary(previous) {
				continue
			}
		}
		if end < len(text) {
			next, _ := utf8.DecodeRuneInString(text[end:])
			if isMentionWordRune(next) {
				continue
			}
		}
		spans = append(spans, [2]int{start, end})
	}
	return spans
}

func mentionsToken(text, token string) bool {
	return len(mentionSpans(text, token)) > 0
}

// rewriteMentions replaces each whole-word occurrence of a token with its handle.
func rewriteMentions(text string, handles map[string]string) string {
	type edit struct {
		start, end int
		handle     string
	}
	var edits []edit
	for token, handle := range handles {
		for _, span := range mentionSpans(text, token) {
			edits = append(edits, edit{span[0], span[1], handle})
		}
	}
	sort.Slice(edits, func(left, right int) bool { return edits[left].start < edits[right].start })
	var builder strings.Builder
	last := 0
	for _, item := range edits {
		if item.start < last {
			continue
		}
		builder.WriteString(text[last:item.start])
		builder.WriteString(item.handle)
		last = item.end
	}
	builder.WriteString(text[last:])
	return builder.String()
}
