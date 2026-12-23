package chat

import (
	"context"
	"sort"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/agents"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// Purpose-based vision budget (#247).
//
// A turn's pictures are classified by the role they play in the conversation:
// the artboard snapshot (canvas), the current user message's references (turn),
// the session style lock (style), the model-review tools' renders (render),
// earlier generated results (generated) and older user pictures (history). The
// Product Schema declares each role's place quota and detail in priority order.
// Picture places, estimated vision tokens and inline bytes are bounded for the
// whole request; once a bound is reached, the remaining pictures of lower
// priority roles are dropped and their handles are named in the overflow note.
//
// A Catalog without context.vision keeps the historical behavior: one combined
// user-picture pool at image_detail, and the newest generated pictures at the
// same detail. The role names below are internal to that fallback.

const (
	visionRoleCanvas      = "canvas"
	visionRoleTurn        = "turn"
	visionRoleStyle       = "style"
	visionRoleRender      = "render"
	visionRoleGenerated   = "generated"
	visionRoleHistory     = "history"
	visionRoleLegacyUsers = "legacy-users"
	visionRoleLegacyAI    = "legacy-ai"
)

type visionBudget struct {
	// Vision is nil for a Catalog that predates the purpose-based budget.
	Vision *catalog.ChatVisionSchema
	// Enabled says whether this turn may send any picture at all.
	Enabled bool
	// Legacy selects the historical image_detail / recent limits behavior.
	Legacy        bool
	MaximumImages int
	MaximumTokens int
	MaximumBytes  int64
	DefaultDetail string
	CanvasDetail  string
	Roles         []catalog.ChatVisionRoleSchema
	// StyleIntro, StyleLabel, Overflow and VisionOff are declared texts; they
	// are empty in the legacy fallback.
	StyleIntro string
	StyleLabel string
	Overflow   string
	VisionOff  string
	Contact    catalog.ChatVisionContactSheetSchema
	Crop       catalog.ChatVisionCropSchema
}

// effectiveVisionBudget resolves the Schema's vision block for a model. Role
// quotas are capped by the legacy keys, which stay hard limits: a generated
// role by recent_generated_image_limit and a history role by
// recent_image_limit. A model profile may narrow the image and token bounds or
// turn vision off.
func effectiveVisionBudget(schema catalog.ChatSchema, model string) visionBudget {
	context := schema.Context
	vision := context.Vision
	if vision == nil {
		maximum := minPositive(context.MaximumVisionImages, context.RecentImageLimit)
		budget := visionBudget{
			Legacy:        true,
			Enabled:       schema.Agent.Vision,
			MaximumImages: maximum,
			DefaultDetail: context.ImageDetail,
			CanvasDetail:  context.CanvasImageDetail,
		}
		budget.Roles = []catalog.ChatVisionRoleSchema{
			{ID: visionRoleCanvas, Sources: []string{catalog.ChatVisionSourceCanvas},
				MaximumImages: maximum, Detail: context.CanvasImageDetail},
			{ID: visionRoleLegacyUsers, Sources: []string{catalog.ChatVisionSourceTurn, catalog.ChatVisionSourceHistory},
				MaximumImages: maximum, Detail: context.ImageDetail},
			{ID: visionRoleLegacyAI, Sources: []string{catalog.ChatVisionSourceGenerated, catalog.ChatVisionSourceRender},
				MaximumImages: context.RecentGeneratedImageLimit, Detail: context.ImageDetail},
		}
		return budget
	}
	budget := visionBudget{
		Vision:        vision,
		Enabled:       schema.Agent.Vision,
		MaximumImages: minPositive(vision.MaximumImages, context.MaximumVisionImages),
		MaximumTokens: vision.MaximumTokens,
		MaximumBytes:  vision.MaximumBytes,
		DefaultDetail: context.ImageDetail,
		CanvasDetail:  context.CanvasImageDetail,
		StyleIntro:    vision.StyleAnchorIntro,
		StyleLabel:    vision.StyleAnchorLabelTemplate,
		Overflow:      vision.OverflowTemplate,
		VisionOff:     vision.VisionOffNote,
		Contact:       vision.ContactSheet,
		Crop:          vision.Crop,
	}
	if profile, matched := visionProfileFor(vision.ModelProfiles, model); matched {
		if profile.SupportsVision != nil {
			budget.Enabled = budget.Enabled && *profile.SupportsVision
		}
		if profile.MaximumImages > 0 {
			budget.MaximumImages = min(budget.MaximumImages, profile.MaximumImages)
		}
		if profile.MaximumTokens > 0 {
			budget.MaximumTokens = min(budget.MaximumTokens, profile.MaximumTokens)
		}
	}
	for _, role := range vision.Roles {
		for _, source := range role.Sources {
			switch source {
			case catalog.ChatVisionSourceGenerated:
				// The legacy key is a hard cap even at zero (no generated
				// picture at all), not an "unset" value.
				role.MaximumImages = legacyImageCap(role.MaximumImages, context.RecentGeneratedImageLimit)
			case catalog.ChatVisionSourceHistory:
				role.MaximumImages = legacyImageCap(role.MaximumImages, context.RecentImageLimit)
			}
		}
		if role.MaximumImages <= 0 {
			continue
		}
		budget.Roles = append(budget.Roles, role)
	}
	return budget
}

// visionProfileFor matches a model family by case-insensitive prefix; the
// first profile wins, like the thinking profiles.
func visionProfileFor(profiles []catalog.ChatVisionModelProfileSchema, model string) (catalog.ChatVisionModelProfileSchema, bool) {
	lower := strings.ToLower(model)
	for _, profile := range profiles {
		for _, prefix := range profile.ModelPrefixes {
			if prefix = strings.ToLower(strings.TrimSpace(prefix)); prefix != "" &&
				strings.HasPrefix(lower, prefix) {
				return profile, true
			}
		}
	}
	return catalog.ChatVisionModelProfileSchema{}, false
}

// legacyImageCap applies a legacy image key as a hard cap: zero means none.
func legacyImageCap(roleMaximum, legacy int) int {
	if legacy < 0 {
		legacy = 0
	}
	if roleMaximum <= 0 {
		return legacy
	}
	return min(roleMaximum, legacy)
}

func minPositive(first, second int) int {
	if first <= 0 {
		return second
	}
	if second <= 0 {
		return first
	}
	return min(first, second)
}

// roleFor returns the role declared for a source, if any.
func (budget visionBudget) roleFor(source string) (catalog.ChatVisionRoleSchema, bool) {
	for _, role := range budget.Roles {
		for _, declared := range role.Sources {
			if declared == source {
				return role, true
			}
		}
	}
	return catalog.ChatVisionRoleSchema{}, false
}

// roleQuota is how many pictures of a source the turn may show.
func (budget visionBudget) roleQuota(source string) int {
	role, found := budget.roleFor(source)
	if !found {
		return 0
	}
	return role.MaximumImages
}

func (budget visionBudget) detailFor(source string) string {
	if source == catalog.ChatVisionSourceCanvas {
		return budget.CanvasDetail
	}
	role, found := budget.roleFor(source)
	if !found || role.Detail == "" {
		return budget.DefaultDetail
	}
	return role.Detail
}

// tokenCostFor is the declared estimate of one picture of a source.
func (budget visionBudget) tokenCostFor(source string) int {
	role, found := budget.roleFor(source)
	if !found {
		return 0
	}
	return role.TokenCost
}

// visionSpend is what a request has already used of its budget.
type visionSpend struct {
	Images int
	Tokens int
	Bytes  int64
}

type visionPick struct {
	URL       string
	Detail    string
	Label     string
	RoleID    string
	TokenCost int
	// Handle names a picture of the current selection (#679), so its own
	// text label is not emitted a second time.
	Handle string
	// index is the history image number, used to show assistant pictures
	// oldest first whichever roles picked them.
	index int
}

type visionPlan struct {
	// Picks are the user pictures shown in place, by message index and the
	// 0-based position in message.ImageURLs.
	Picks map[int]map[int]visionPick
	// Generated are assistant pictures (renders and results) shown after the
	// newest user message, oldest first. Style are the style lock references.
	Generated []visionPick
	Style     []visionPick
	// Selected are the current selection's pictures that no message carries
	// (#679), shown after the newest user message before the generated ones.
	Selected []visionPick
	// Dropped names the pictures the budget refused or could not read, in
	// priority order. A visual anchor's unreadable picture is named here too
	// (#250); the style lock keeps its historical silence.
	Dropped []string
	// Skipped names the pictures that were not sent because the upstream
	// refuses them (#522): the session remembers a refusal of the same
	// picture, or its size is outside the Schema's invalid_picture bounds.
	Skipped []string
	Spend   visionSpend
	// Off says no picture at all is sent because vision is off.
	Off bool
}

func (plan visionPlan) pickFor(messageIndex, slotIndex int) (visionPick, bool) {
	picks, found := plan.Picks[messageIndex]
	if !found {
		return visionPick{}, false
	}
	pick, found := picks[slotIndex]
	return pick, found
}

// overflowText is the declared note naming the dropped pictures.
func (budget visionBudget) overflowText(dropped []string) string {
	if len(dropped) == 0 || strings.TrimSpace(budget.Overflow) == "" {
		return ""
	}
	return strings.ReplaceAll(budget.Overflow, "{handles}", strings.Join(dropped, " "))
}

// skippedText is the declared note naming the pictures skipped because the
// upstream refuses them (#522).
func (budget visionBudget) skippedText(skipped []string) string {
	if budget.Vision == nil || len(skipped) == 0 ||
		strings.TrimSpace(budget.Vision.InvalidPicture.SkippedTemplate) == "" {
		return ""
	}
	return strings.ReplaceAll(budget.Vision.InvalidPicture.SkippedTemplate, "{handles}", strings.Join(skipped, " "))
}

// visionCandidate is one picture the budget may show.
type visionCandidate struct {
	source       string
	messageIndex int
	slotIndex    int
	index        int
	url          string
	label        string
	dropped      string
	style        bool
	// anchor marks a session visual anchor's picture (#250). Unlike a style
	// lock picture it may be stored as an input asset ID or as the canonical
	// Task asset URL of a generated result; a picture that cannot be read is
	// named in the overflow note instead of disappearing silently.
	anchor bool
	// assistant marks a picture of an assistant message, whether the role is
	// the declared generated/render one or the legacy combined pool.
	assistant bool
	// selected marks a picture of the current selection without a picture
	// slot (#679). object is the attachment a picture shows, when known: a
	// selected picture that is already shown by another role is not shown
	// twice, and the other role skips the object a selected picture showed.
	selected bool
	object   *Attachment
}

// planVision selects the pictures of a request under the effective budget.
// initial is what earlier parts of the same request (the canvas snapshot)
// already used. Pictures are considered role by role in declaration order;
// within a role the newest comes first. A picture that cannot be inlined is
// skipped without using a place, like before.
// visionBudget resolves the Schema's vision block for the turn's model.
func (orchestrator *Orchestrator) visionBudget(options TurnOptions) visionBudget {
	return effectiveVisionBudget(orchestrator.schema, orchestrator.turnModel(options))
}

func (orchestrator *Orchestrator) planVision(
	ctx context.Context,
	ownerID string,
	sessionID string,
	history []Message,
	indexed [][]indexedChatImage,
	summarized, lastUser int,
	options TurnOptions,
	initial visionSpend,
) visionPlan {
	budget := orchestrator.visionBudget(options)
	plan := visionPlan{Picks: map[int]map[int]visionPick{}, Spend: initial}
	if !budget.Enabled {
		plan.Off = true
		return plan
	}
	candidates := orchestrator.visionCandidates(history, indexed, summarized, lastUser, options, budget)
	invalid := orchestrator.visionInvalidPolicy()
	var refused map[string]bool
	if invalid.MaximumExcluded > 0 {
		refused = orchestrator.visionExclusions(ctx, ownerID, sessionID)
	}
	// shownObjects and shownSelection deduplicate the current selection's
	// pictures against every other role (#679), in both directions.
	var shownObjects, shownSelection []Attachment
	for _, role := range budget.Roles {
		// The legacy fallback keeps the historical split (#247): generated and
		// render pictures have their own recent_generated_image_limit and do
		// not spend the user pictures' maximum_vision_images pool.
		legacyAssistants := budget.Legacy && role.ID == visionRoleLegacyAI
		picked := 0
		for _, candidate := range visionRoleCandidates(candidates, role) {
			if candidate.object != nil {
				if candidate.selected && shownAmong(shownObjects, *candidate.object) {
					continue
				}
				if !candidate.selected && shownAmong(shownSelection, *candidate.object) {
					continue
				}
			}
			if picked >= role.MaximumImages ||
				(!legacyAssistants && plan.Spend.Images >= budget.MaximumImages) {
				plan.Dropped = append(plan.Dropped, candidate.dropped)
				continue
			}
			tokenCost := role.TokenCost
			if budget.MaximumTokens > 0 && tokenCost > 0 &&
				plan.Spend.Tokens+tokenCost > budget.MaximumTokens {
				plan.Dropped = append(plan.Dropped, candidate.dropped)
				continue
			}
			url, ok := orchestrator.inlineVisionURL(ctx, ownerID, sessionID, options.ProjectID, candidate)
			if !ok {
				// A visual anchor's picture that cannot be read is named in the
				// overflow note (#250). A style lock picture keeps the historical
				// silent skip: the lock is a hint, not a picture the turn asked for.
				if candidate.anchor {
					plan.Dropped = append(plan.Dropped, candidate.dropped)
				}
				continue
			}
			// A picture the upstream refuses is not sent (#522): the session
			// remembers its refusal, or its size is one no upstream reads. It
			// spends no place and is named, so the Agent can say so.
			if (len(refused) > 0 && refused[pictureKey(url)]) || pictureTooSmall(invalid, url) {
				if candidate.dropped != "" {
					plan.Skipped = append(plan.Skipped, candidate.dropped)
				}
				continue
			}
			if budget.MaximumBytes > 0 && plan.Spend.Bytes+int64(len(url)) > budget.MaximumBytes {
				plan.Dropped = append(plan.Dropped, candidate.dropped)
				continue
			}
			pick := visionPick{
				URL: url, Detail: role.Detail, Label: candidate.label,
				RoleID: role.ID, TokenCost: tokenCost, index: candidate.index,
			}
			if candidate.object != nil {
				if candidate.selected {
					shownSelection = append(shownSelection, *candidate.object)
				} else {
					shownObjects = append(shownObjects, *candidate.object)
				}
			}
			switch {
			case candidate.selected:
				pick.Handle = candidate.object.Handle
				plan.Selected = append(plan.Selected, pick)
			case candidate.style:
				plan.Style = append(plan.Style, pick)
			case candidate.assistant:
				plan.Generated = append(plan.Generated, pick)
			default:
				if plan.Picks[candidate.messageIndex] == nil {
					plan.Picks[candidate.messageIndex] = map[int]visionPick{}
				}
				plan.Picks[candidate.messageIndex][candidate.slotIndex] = pick
			}
			plan.Spend.Images++
			plan.Spend.Tokens += tokenCost
			plan.Spend.Bytes += int64(len(url))
			picked++
		}
	}
	// Candidates were collected newest first; the model reads them oldest
	// first, like the messages themselves.
	sort.SliceStable(plan.Generated, func(left, right int) bool {
		return plan.Generated[left].index < plan.Generated[right].index
	})
	return plan
}

// shownAmong reports whether an object is one of the shown ones: the same
// handle, or the same platform object under another handle.
func shownAmong(shown []Attachment, object Attachment) bool {
	for _, other := range shown {
		if (object.Handle != "" && strings.EqualFold(other.Handle, object.Handle)) || SameObject(other, object) {
			return true
		}
	}
	return false
}

// plannedSelectionParts renders the current selection's pictures the plan
// kept (#679), behind the Schema's intro, each followed by its handle label.
func (orchestrator *Orchestrator) plannedSelectionParts(plan visionPlan) []agents.ContentPart {
	if len(plan.Selected) == 0 {
		return nil
	}
	parts := []agents.ContentPart{}
	if intro := orchestrator.schema.Context.Vision.SelectionIntro; intro != "" {
		parts = append(parts, agents.ContentPart{
			Kind: orchestrator.schema.Context.TextPartKind, Text: intro,
		})
	}
	return append(parts, orchestrator.pictureParts(plan.Selected)...)
}

// plannedGeneratedParts renders the assistant pictures the plan kept after the
// newest user message, each followed by its label.
func (orchestrator *Orchestrator) plannedGeneratedParts(plan visionPlan) []agents.ContentPart {
	if len(plan.Generated) == 0 {
		return nil
	}
	parts := []agents.ContentPart{}
	if intro := orchestrator.schema.Context.GeneratedVisionIntro; intro != "" {
		parts = append(parts, agents.ContentPart{
			Kind: orchestrator.schema.Context.TextPartKind, Text: intro,
		})
	}
	return append(parts, orchestrator.pictureParts(plan.Generated)...)
}

// plannedStyleParts renders the session style lock's reference pictures.
func (orchestrator *Orchestrator) plannedStyleParts(plan visionPlan) []agents.ContentPart {
	if len(plan.Style) == 0 {
		return nil
	}
	parts := []agents.ContentPart{}
	if intro := orchestrator.schema.Context.Vision.StyleAnchorIntro; intro != "" {
		parts = append(parts, agents.ContentPart{
			Kind: orchestrator.schema.Context.TextPartKind, Text: intro,
		})
	}
	return append(parts, orchestrator.pictureParts(plan.Style)...)
}

func (orchestrator *Orchestrator) pictureParts(picks []visionPick) []agents.ContentPart {
	parts := make([]agents.ContentPart, 0, len(picks)*2)
	for _, pick := range picks {
		parts = append(parts, agents.ContentPart{
			Kind: orchestrator.schema.Context.ImagePartKind,
			URL:  pick.URL, Detail: pick.Detail,
		})
		if pick.Label != "" {
			parts = append(parts, agents.ContentPart{
				Kind: orchestrator.schema.Context.TextPartKind, Text: pick.Label,
			})
		}
	}
	return parts
}

// visionRoleCandidates returns the pictures declared for one role. The legacy
// fallback keys candidates by role ID; declared roles key them by source.
func visionRoleCandidates(candidates map[string][]visionCandidate, role catalog.ChatVisionRoleSchema) []visionCandidate {
	if list, found := candidates[role.ID]; found {
		return list
	}
	var list []visionCandidate
	for _, source := range role.Sources {
		list = append(list, candidates[source]...)
	}
	return list
}

// inlineVisionURL turns a candidate into a data URI the model can read. A
// visual anchor is resolved through VisionAnchorInline, which accepts an input
// asset ID or a canonical Task asset URL and proves owner and session or the
// turn's frozen project (#250, #1283); the style lock only ever stores input
// asset IDs.
//
// Every picture comes back in the declared request format (#555), so the
// plan's byte budget counts the bytes that will be sent, not the original's.
func (orchestrator *Orchestrator) inlineVisionURL(ctx context.Context, ownerID, sessionID, projectID string, candidate visionCandidate) (string, bool) {
	url, ok := orchestrator.inlineVisionSource(ctx, ownerID, sessionID, projectID, candidate)
	if !ok {
		return "", false
	}
	return orchestrator.pictures.URL(url), true
}

func (orchestrator *Orchestrator) inlineVisionSource(ctx context.Context, ownerID, sessionID, projectID string, candidate visionCandidate) (string, bool) {
	if candidate.anchor {
		if orchestrator.visionAnchorInline == nil {
			return "", false
		}
		return orchestrator.visionAnchorInline(
			ctx, generation.OwnerID(ownerID), sessionID, projectID, candidate.url)
	}
	if candidate.style {
		if orchestrator.visionAssetInline == nil {
			return "", false
		}
		return orchestrator.visionAssetInline(ctx, generation.OwnerID(ownerID), candidate.url)
	}
	if visionSafeImage(candidate.url) {
		return candidate.url, true
	}
	if orchestrator.visionInline == nil {
		return "", false
	}
	return orchestrator.visionInline(ctx, generation.OwnerID(ownerID), candidate.url)
}

// visionCandidates classifies the request's pictures by role. The order inside
// each role is newest first.
func (orchestrator *Orchestrator) visionCandidates(
	history []Message,
	indexed [][]indexedChatImage,
	summarized, lastUser int,
	options TurnOptions,
	budget visionBudget,
) map[string][]visionCandidate {
	result := map[string][]visionCandidate{}
	add := func(roleID string, candidate visionCandidate) {
		result[roleID] = append(result[roleID], candidate)
	}
	if budget.Legacy {
		orchestrator.legacyVisionCandidates(history, indexed, summarized, lastUser, options, add)
	} else {
		orchestrator.roleVisionCandidates(history, indexed, summarized, lastUser, options, add)
	}
	return result
}

func (orchestrator *Orchestrator) legacyVisionCandidates(
	history []Message,
	indexed [][]indexedChatImage,
	summarized, lastUser int,
	options TurnOptions,
	add func(string, visionCandidate),
) {
	if len(options.ReferenceImageIndices) > 0 {
		selected := selectedVisionImages(history, indexed)
		for _, index := range options.ReferenceImageIndices {
			entry, found := selected[index]
			if !found || entry.image.role != orchestrator.schema.Roles.User ||
				!orchestrator.visionCandidate(entry.image.url) {
				continue
			}
			add(visionRoleLegacyUsers, orchestrator.userCandidate(
				history[entry.messageIndex], entry.image, entry.messageIndex, visionRoleLegacyUsers))
		}
	} else {
		for messageIndex := len(history) - 1; messageIndex > summarized; messageIndex-- {
			message := history[messageIndex]
			if !orchestrator.contextMessage(message) ||
				message.Role != orchestrator.schema.Roles.User {
				continue
			}
			images := indexed[messageIndex]
			for imageIndex := len(images) - 1; imageIndex >= 0; imageIndex-- {
				image := images[imageIndex]
				if !orchestrator.visionCandidate(image.url) {
					continue
				}
				add(visionRoleLegacyUsers, orchestrator.userCandidate(
					history[messageIndex], image, messageIndex, visionRoleLegacyUsers))
			}
		}
	}
	// Generated pictures keep the historical scan over the whole history, even
	// when the turn names selected reference indices (#247 legacy behavior).
	for messageIndex := len(history) - 1; messageIndex >= 0; messageIndex-- {
		message := history[messageIndex]
		if message.Role != orchestrator.schema.Roles.Assistant {
			continue
		}
		images := indexed[messageIndex]
		for imageIndex := len(images) - 1; imageIndex >= 0; imageIndex-- {
			image := images[imageIndex]
			if !orchestrator.visionCandidate(image.url) {
				continue
			}
			add(visionRoleLegacyAI, orchestrator.assistantCandidate(
				message, image, visionRoleLegacyAI))
		}
	}
}

func (orchestrator *Orchestrator) roleVisionCandidates(
	history []Message,
	indexed [][]indexedChatImage,
	summarized, lastUser int,
	options TurnOptions,
	add func(string, visionCandidate),
) {
	if len(options.ReferenceImageIndices) > 0 {
		selected := selectedVisionImages(history, indexed)
		for _, index := range options.ReferenceImageIndices {
			entry, found := selected[index]
			if !found || entry.image.role != orchestrator.schema.Roles.User ||
				!orchestrator.visionCandidate(entry.image.url) {
				continue
			}
			add(catalog.ChatVisionSourceTurn, orchestrator.userCandidate(
				history[entry.messageIndex], entry.image, entry.messageIndex, catalog.ChatVisionSourceTurn))
		}
	} else {
		for messageIndex := len(history) - 1; messageIndex > summarized; messageIndex-- {
			message := history[messageIndex]
			if !orchestrator.contextMessage(message) ||
				message.Role != orchestrator.schema.Roles.User {
				continue
			}
			source := catalog.ChatVisionSourceHistory
			if messageIndex == lastUser {
				source = catalog.ChatVisionSourceTurn
			}
			images := indexed[messageIndex]
			for imageIndex := len(images) - 1; imageIndex >= 0; imageIndex-- {
				image := images[imageIndex]
				if !orchestrator.visionCandidate(image.url) {
					continue
				}
				add(source, orchestrator.userCandidate(message, image, messageIndex, source))
			}
		}
	}
	orchestrator.selectionVisionCandidates(history, lastUser, options, add)
	for messageIndex := len(history) - 1; messageIndex >= 0; messageIndex-- {
		message := history[messageIndex]
		if message.Role != orchestrator.schema.Roles.Assistant {
			continue
		}
		images := indexed[messageIndex]
		for imageIndex := len(images) - 1; imageIndex >= 0; imageIndex-- {
			image := images[imageIndex]
			if !orchestrator.visionCandidate(image.url) {
				continue
			}
			source := catalog.ChatVisionSourceGenerated
			if attachment, found := AttachmentForSlot(message, image.slot); found &&
				attachment.Role == AttachmentRoleRender {
				source = catalog.ChatVisionSourceRender
			}
			add(source, orchestrator.assistantCandidate(message, image, source))
		}
	}
	// The session's visual anchors are reference pictures too (#250). They
	// spend the style role's places before the style lock's own pictures, so an
	// identity anchor is seen before any style hint, and both are seen before
	// history pictures. The label names the anchor; an unreadable picture is
	// named by the same Schema text as a refused style reference.
	anchors := orchestrator.schema.VisualAnchors
	for _, anchor := range options.VisualAnchors {
		kindLabel := anchor.Kind
		for _, kind := range anchors.Kinds {
			if kind.ID == anchor.Kind {
				kindLabel = kind.Label
				break
			}
		}
		for index, assetID := range anchor.References {
			if strings.TrimSpace(assetID) == "" {
				continue
			}
			values := []string{"{name}", anchor.Name, "{index}", strconv.Itoa(index + 1), "{kind}", kindLabel}
			add(catalog.ChatVisionSourceStyle, visionCandidate{
				source:  catalog.ChatVisionSourceStyle,
				url:     assetID,
				label:   strings.NewReplacer(values...).Replace(anchors.ReferenceLabelTemplate),
				dropped: strings.NewReplacer(values...).Replace(anchors.DroppedLabelTemplate),
				style:   true,
				anchor:  true,
			})
		}
	}
	lock := options.StyleLock
	if lock.Enabled {
		vision := orchestrator.schema.Context.Vision
		for index, assetID := range lock.References {
			if strings.TrimSpace(assetID) == "" {
				continue
			}
			add(catalog.ChatVisionSourceStyle, visionCandidate{
				source:  catalog.ChatVisionSourceStyle,
				url:     assetID,
				label:   strings.ReplaceAll(vision.StyleAnchorLabelTemplate, "{index}", strconv.Itoa(index+1)),
				dropped: strings.ReplaceAll(vision.StyleAnchorDroppedTemplate, "{index}", strconv.Itoa(index+1)),
				style:   true,
			})
		}
	}
}

// selectionVisionCandidates adds the current selection's pictures that have no
// picture slot and are not the artboard snapshot (#679): a board raster the
// stage sends as the selection of an ordinary turn, or any other selected
// picture the message does not carry. Without them the model only read a
// handle and guessed the picture from older ones. The label names the handle
// only: no canvas size or layout, and the picture is never a reference input
// (the canvas note stays on canvas turns).
func (orchestrator *Orchestrator) selectionVisionCandidates(
	history []Message,
	lastUser int,
	options TurnOptions,
	add func(string, visionCandidate),
) {
	vision := orchestrator.schema.Context.Vision
	if vision == nil || !orchestrator.handlePolicy().Enabled() {
		return
	}
	for _, attachment := range options.Selection {
		if attachment.Kind != AttachmentKindImage || attachment.Role == AttachmentRoleCanvas ||
			attachment.ImageSlot != 0 || attachment.Handle == "" {
			continue
		}
		url := attachment.URL
		if url == "" && lastUser >= 0 && lastUser < len(history) {
			for _, stored := range history[lastUser].Attachments {
				if strings.EqualFold(stored.Handle, attachment.Handle) {
					url = AttachmentURL(history[lastUser], stored)
					break
				}
			}
		}
		if url == "" || !orchestrator.visionCandidate(url) {
			continue
		}
		object := attachment
		add(catalog.ChatVisionSourceSelection, visionCandidate{
			source:   catalog.ChatVisionSourceSelection,
			url:      url,
			label:    strings.ReplaceAll(vision.SelectionLabelTemplate, "{handle}", attachment.Handle),
			dropped:  attachment.Handle,
			selected: true,
			object:   &object,
		})
	}
}

func (orchestrator *Orchestrator) userCandidate(
	message Message,
	image indexedChatImage,
	messageIndex int,
	source string,
) visionCandidate {
	return visionCandidate{
		source:       source,
		messageIndex: messageIndex,
		slotIndex:    image.slot - 1,
		index:        image.index,
		url:          image.url,
		label:        orchestrator.visionUserLabel(message, image),
		dropped:      orchestrator.visionDroppedLabel(message, image),
		object:       slotObject(message, image),
	}
}

// slotObject is the attachment of a message picture, if it has one.
func slotObject(message Message, image indexedChatImage) *Attachment {
	attachment, found := AttachmentForSlot(message, image.slot)
	if !found {
		return nil
	}
	return &attachment
}

// selectedVisionImages indexes the history pictures by their global index,
// remembering the message each belongs to (ReferenceImageIndices names them).
type selectedVisionImage struct {
	messageIndex int
	image        indexedChatImage
}

func selectedVisionImages(history []Message, indexed [][]indexedChatImage) map[int]selectedVisionImage {
	result := map[int]selectedVisionImage{}
	for messageIndex, images := range indexed {
		if messageIndex >= len(history) {
			continue
		}
		for _, image := range images {
			result[image.index] = selectedVisionImage{messageIndex: messageIndex, image: image}
		}
	}
	return result
}

func (orchestrator *Orchestrator) assistantCandidate(
	message Message,
	image indexedChatImage,
	source string,
) visionCandidate {
	return visionCandidate{
		source:    source,
		assistant: true,
		slotIndex: image.slot - 1,
		index:     image.index,
		url:       image.url,
		label:     orchestrator.visionAssistantLabel(message, image),
		dropped:   orchestrator.visionDroppedLabel(message, image),
		object:    slotObject(message, image),
	}
}

// visionUserLabel names a user picture by its handle, or by the legacy index
// template when it has no structured attachment.
func (orchestrator *Orchestrator) visionUserLabel(message Message, image indexedChatImage) string {
	if label, structured := orchestrator.attachmentLabel(message, image.slot, image.index); structured {
		return label
	}
	if orchestrator.schema.Context.Vision == nil {
		// The legacy request showed a user picture without a label beside it.
		return ""
	}
	return strings.ReplaceAll(orchestrator.schema.Context.UserImageLabelTemplate, "{index}", strconv.Itoa(image.index))
}

func (orchestrator *Orchestrator) visionAssistantLabel(message Message, image indexedChatImage) string {
	if label, structured := orchestrator.attachmentLabel(message, image.slot, image.index); structured {
		return label
	}
	return strings.ReplaceAll(orchestrator.schema.Context.AIImageLabelTemplate, "{index}", strconv.Itoa(image.index))
}

// visionDroppedLabel is what the overflow note names: the picture's handle
// when it has one, else its history index.
func (orchestrator *Orchestrator) visionDroppedLabel(message Message, image indexedChatImage) string {
	if attachment, found := AttachmentForSlot(message, image.slot); found && attachment.Handle != "" {
		return attachment.Handle
	}
	return "#" + strconv.Itoa(image.index)
}

// requestVisionTokens estimates the vision tokens of one request from the
// Schema's declared per-detail costs (#247). It counts every image part,
// including tool pictures and the contact sheet, and never the upstream's own
// reported prompt tokens.
func (orchestrator *Orchestrator) requestVisionTokens(request agents.Request, model string) int {
	return orchestrator.requestVisionSpendFor(request, model).Tokens
}

// requestVisionSpend counts the picture parts a request already carries.
func (orchestrator *Orchestrator) requestVisionSpend(request agents.Request) visionSpend {
	return orchestrator.requestVisionSpendFor(request, request.Model)
}

func (orchestrator *Orchestrator) requestVisionSpendFor(request agents.Request, model string) visionSpend {
	costs := visionDetailCosts(effectiveVisionBudget(orchestrator.schema, model))
	var spend visionSpend
	for _, message := range request.Messages {
		for _, part := range message.Parts {
			if part.Kind != orchestrator.schema.Context.ImagePartKind {
				continue
			}
			spend.Images++
			spend.Tokens += costs[part.Detail]
			spend.Bytes += int64(len(part.URL))
		}
	}
	return spend
}

// visionDetailCosts maps a declared detail to its per-picture token estimate.
func visionDetailCosts(budget visionBudget) map[string]int {
	costs := map[string]int{}
	for _, role := range budget.Roles {
		if role.Detail != "" && costs[role.Detail] == 0 {
			costs[role.Detail] = role.TokenCost
		}
	}
	if sheet := budget.Contact; sheet.TokenCost > 0 && costs[sheet.Detail] == 0 {
		costs[sheet.Detail] = sheet.TokenCost
	}
	if crop := budget.Crop; crop.TokenCost > 0 && costs[crop.Detail] == 0 {
		costs[crop.Detail] = crop.TokenCost
	}
	return costs
}

// EffectiveVisionImages is the effective per-request image budget of a model
// under the Schema's purpose-based vision block (#247); the context view
// shows it beside the estimated vision tokens. Vision that is off (the
// Agent's switch or a matching supports_vision=false profile) reports no
// budget at all: zero means "not applicable".
func EffectiveVisionImages(schema catalog.ChatSchema, model string) int {
	budget := effectiveVisionBudget(schema, model)
	if !budget.Enabled {
		return 0
	}
	return budget.MaximumImages
}

// EffectiveVisionTokens is the effective per-request vision token bound of a
// model under the Schema's purpose-based vision block (#247), narrowed by a
// matching model profile. Zero means the Catalog declares none (legacy) or
// vision is off.
func EffectiveVisionTokens(schema catalog.ChatSchema, model string) int {
	budget := effectiveVisionBudget(schema, model)
	if !budget.Enabled {
		return 0
	}
	return budget.MaximumTokens
}

// canSpend reports whether one more picture fits the request's budget. A zero
// or negative bound is unlimited (the legacy fallback and an undeclared cap).
func (budget visionBudget) canSpend(spend visionSpend, tokenCost int, bytes int64) bool {
	if !budget.Enabled {
		return false
	}
	if budget.MaximumImages > 0 && spend.Images >= budget.MaximumImages {
		return false
	}
	if budget.MaximumTokens > 0 && spend.Tokens+tokenCost > budget.MaximumTokens {
		return false
	}
	if budget.MaximumBytes > 0 && spend.Bytes+bytes > budget.MaximumBytes {
		return false
	}
	return true
}
