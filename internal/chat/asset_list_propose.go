package chat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/assetlist"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/project"
)

// Production lists (#327): the Agent proposes one draft list of assets for the
// person's current project, the person confirms or rejects it, and later steps
// run each item. This file owns the proposal tool's validation and reference
// resolution; the list workflow, its bounds and its persistence stay in
// assetlist. Proposing creates no Task and no session, counts no step and
// charges nothing.

// AssetListPolicy wires the proposal tool: the workflow service every
// proposal goes through and the Schema section that declares its items and
// words its replies. The tool only proposes a draft; confirmation stays with
// the person.
type AssetListPolicy struct {
	Service *assetlist.Service
	Schema  catalog.AssetListSchema
	// Delivery is application.model_delivery: the one Schema rule that maps a
	// post-success resource slot to the format it delivers (#459). The
	// completion tool uses it to wait only for format slots, never for a
	// background slot such as a thumbnail.
	Delivery catalog.ModelDeliverySchema
	// StepsEnabled is application.step_policy != nil (#330). An item
	// sub-session derives the internal steps mode only when the deployment
	// declares the step policy; otherwise it keeps its stored mode, the
	// stricter result.
	StepsEnabled bool
	// Tasks reads the terminal Tasks of one item sub-session for the
	// completion tool (#328). nil leaves the completion tool unavailable.
	Tasks AssetListTaskSource
	// TurnCanceled tells whether the person answered the Task they stopped
	// (#1444).
	TurnCanceled TurnCanceledReader
}

// SetAssetLists installs the production-list proposal writer. Application
// assembly calls it after the asset-list service exists (the service reuses
// this service's offering snapshot, so it is built after it), like
// SetProductionPlans.
func (service *Service) SetAssetLists(policy AssetListPolicy) {
	if policy.Service == nil {
		service.assetLists = nil
		return
	}
	service.assetLists = &policy
}

// proposedAssetListArguments is the tool's declared object. The project,
// owner and session never come from the arguments: the proposal tool has no
// project_id parameter, and the server holds the command's scope.
type proposedAssetListArguments struct {
	Title string                  `json:"title"`
	Items []proposedAssetListItem `json:"items"`
}

// proposedAssetListItem is one declared asset. ReferenceHandles are the
// @imgN/@projectN tokens the turn's frozen history and project snapshot
// resolve; ReferenceInputAssetIDs are directly named input assets, which is how
// the Agent passes crops cut by crop_image_regions (#331). The Schema's kind
// and route ids are validated by assetlist.
type proposedAssetListItem struct {
	Kind                   string   `json:"kind"`
	Name                   string   `json:"name"`
	Description            string   `json:"description"`
	RouteID                string   `json:"route_id"`
	ReferenceHandles       []string `json:"reference_handles"`
	ReferenceInputAssetIDs []string `json:"reference_input_asset_ids"`
}

// ProposeAssetList validates and stores one draft list for the Agent's own
// session. The command's owner, session, message and call come from the
// server-held tool call; the arguments only describe the list. References are
// resolved against this turn's frozen history and project snapshot, never
// against another session's or project's objects. The service response maps
// to the Schema's refusal copy, so an internal error text never reaches the
// Agent.
func (service *Service) ProposeAssetList(ctx context.Context, command ToolCommand) (ToolResult, error) {
	policy := service.assetLists
	if policy == nil {
		return assetListRefusal("asset lists are unavailable"), nil
	}
	messages := policy.Schema.Messages
	invalid := assetListMessage(messages.ProposeInvalidItems,
		"the asset list arguments are invalid")
	var arguments proposedAssetListArguments
	decoder := json.NewDecoder(strings.NewReader(string(command.Call.Arguments)))
	decoder.DisallowUnknownFields()
	if len(command.Call.Arguments) == 0 || decoder.Decode(&arguments) != nil ||
		decoder.Decode(new(any)) != io.EOF {
		return assetListRefusal(invalid), nil
	}
	if strings.TrimSpace(arguments.Title) == "" || len(arguments.Items) == 0 {
		return assetListRefusal(invalid), nil
	}
	projectID := strings.TrimSpace(command.Options.ProjectID)
	if projectID == "" {
		return assetListRefusal(assetListMessage(messages.ProposeSessionNotInProject,
			"the session is not in a project")), nil
	}
	items := make([]assetlist.ItemInput, 0, len(arguments.Items))
	for _, item := range arguments.Items {
		// Kind values and routes are checked by assetlist against the Schema;
		// only the tool's required fields are checked here.
		if strings.TrimSpace(item.Kind) == "" || strings.TrimSpace(item.Name) == "" ||
			strings.TrimSpace(item.Description) == "" {
			return assetListRefusal(invalid), nil
		}
		references, resolved := service.resolveAssetListReferences(command,
			item.ReferenceHandles, policy.Schema.Limits.MaxReferencesPerItem)
		if !resolved {
			return assetListRefusal(assetListMessage(messages.ProposeReferenceUnresolved,
				"a reference handle could not be resolved")), nil
		}
		// Directly named input assets (crops, #331) merge into the same set and
		// share its per-item bound. The assetlist service validates what they
		// name; here only the shape is checked.
		for _, raw := range item.ReferenceInputAssetIDs {
			reference := project.Reference{InputAssetID: strings.TrimSpace(raw)}
			if !reference.Valid() {
				return assetListRefusal(invalid), nil
			}
			if slices.Contains(references, reference) {
				continue
			}
			references = append(references, reference)
			if limit := policy.Schema.Limits.MaxReferencesPerItem; limit > 0 && len(references) > limit {
				return assetListRefusal(invalid), nil
			}
		}
		items = append(items, assetlist.ItemInput{
			Kind:        item.Kind,
			Name:        item.Name,
			Description: item.Description,
			RouteID:     item.RouteID,
			References:  references,
		})
	}
	stored, err := policy.Service.Propose(ctx, assetlist.ProposeInput{
		Owner:           command.OwnerID,
		ProjectID:       projectID,
		SessionID:       command.SessionID,
		OriginMessageID: command.AssistantMessageID,
		RequestKey:      assetListRequestKey(command),
		Title:           arguments.Title,
		Items:           items,
	})
	if err != nil {
		switch {
		case errors.Is(err, assetlist.ErrSessionNotInProject):
			return assetListRefusal(assetListMessage(messages.ProposeSessionNotInProject,
				"the session is not in the project")), nil
		case errors.Is(err, assetlist.ErrImageItemLimit):
			// #331: the proposal counts the items cut from one source too; the
			// Agent gets the decompose limit copy with its maximum.
			return assetListRefusal(assetListImageItemLimitRefusal(policy.Schema, invalid)), nil
		case errors.Is(err, assetlist.ErrReferenceInvalid):
			// #331: the decompose section owns the reference refusal copy; a
			// Catalog without it keeps the generic invalid-items copy.
			return assetListRefusal(assetListReferenceRefusal(policy.Schema, invalid)), nil
		case errors.Is(err, assetlist.ErrInvalid), errors.Is(err, assetlist.ErrLimit):
			return assetListRefusal(invalid), nil
		default:
			// The store's own text is never shown to the Agent.
			return assetListRefusal(assetListMessage(messages.ProposeFailed,
				"the asset list could not be proposed")), nil
		}
	}
	proposed := buildAssetListContent(stored, messages, assetListProductionAutomatic(policy.Schema))
	service.addAssetListEstimate(&proposed, stored, messages)
	content, err := json.Marshal(proposed)
	if err != nil {
		return ToolResult{NoSubmission: true}, err
	}
	summary, _ := json.Marshal(map[string]string{"asset_list_id": stored.ID})
	return ToolResult{AgentContent: string(content), Summary: summary, NoSubmission: true}, nil
}

// assetListRequestKey is the proposal's stable identity. It includes the turn
// so a repeated model call ID in a later turn cannot replay an old list; a
// replay inside the same turn returns the stored list untouched.
func assetListRequestKey(command ToolCommand) string {
	identity, _ := json.Marshal([]string{
		command.SessionID, command.AssistantMessageID, command.Call.ID, command.IdempotencyKey(),
	})
	digest := sha256.Sum256(identity)
	return "asset-list:" + hex.EncodeToString(digest[:])
}

// resolveAssetListReferences turns one item's handles into stored project
// references. @imgN handles resolve through the session's frozen history and
// selection; @projectN handles through the turn's frozen project snapshot. A
// picture-only project asset cannot become a reference (it stores URLs, not an
// asset id), so it is refused rather than guessed. The per-item Schema bound
// is applied after duplicate handles collapse.
func (service *Service) resolveAssetListReferences(command ToolCommand, handles []string,
	maximum int) ([]project.Reference, bool) {
	references := make([]project.Reference, 0, len(handles))
	seen := make(map[project.Reference]bool, len(handles))
	add := func(reference project.Reference) bool {
		if !reference.Valid() {
			return false
		}
		if seen[reference] {
			return true
		}
		seen[reference] = true
		references = append(references, reference)
		return maximum <= 0 || len(references) <= maximum
	}
	for _, raw := range handles {
		handle := strings.TrimSpace(raw)
		if handle == "" {
			return nil, false
		}
		imageHandle := false
		if service.handles.Enabled() {
			if _, _, ok := service.handles.Parse(handle); ok || service.handles.IsSelectionAlias(handle) ||
				IsCanvasHandle(service.canvasLayers, handle) {
				imageHandle = true
			}
		}
		if imageHandle {
			// #709: an @canvasN board handle names a verified board picture.
			resolved, err := ResolveImageTokens(service.handles, service.canvasLayers, command, []string{handle})
			if err != nil || len(resolved) == 0 {
				return nil, false
			}
			for _, item := range resolved {
				reference, ok := assetListAttachmentReference(item.Attachment)
				if !ok || !add(reference) {
					return nil, false
				}
			}
			continue
		}
		resolved, ok := assetListProjectReferences(command.Options.ProjectContext, handle)
		if !ok {
			return nil, false
		}
		for _, reference := range resolved {
			if !add(reference) {
				return nil, false
			}
		}
	}
	return references, true
}

// assetListAttachmentReference stores one verified picture as a project
// reference. A generated picture names its Task asset; an upload, render or
// capture screenshot names its owned input asset. A picture without a stable
// id (a pasted data URI, a legacy generated file without an asset) cannot be
// referenced.
func assetListAttachmentReference(attachment Attachment) (project.Reference, bool) {
	if attachment.Kind != AttachmentKindImage {
		return project.Reference{}, false
	}
	switch {
	case attachment.AssetID == "":
		return project.Reference{}, false
	case attachment.CaptureID != "":
		return project.Reference{InputAssetID: attachment.AssetID}, true
	case attachment.TaskID != "":
		return project.Reference{TaskID: attachment.TaskID, AssetID: attachment.AssetID}, true
	default:
		return project.Reference{InputAssetID: attachment.AssetID}, true
	}
}

// assetListProjectReferences finds the frozen project asset a @projectN token
// names. Only its saved 3D models carry ids; pictures are URLs in the turn's
// snapshot, so a picture-only asset is unresolved. A handle absent from the
// frozen snapshot belongs to another project or none of this owner's.
func assetListProjectReferences(context *ProjectContext, handle string) ([]project.Reference, bool) {
	asset := context.ProjectAssetByHandle(handle)
	if asset == nil || len(asset.Models) == 0 {
		return nil, false
	}
	references := make([]project.Reference, 0, len(asset.Models))
	for _, model := range asset.Models {
		if model.TaskID == "" || model.AssetID == "" {
			return nil, false
		}
		references = append(references, project.Reference{TaskID: model.TaskID, AssetID: model.AssetID})
	}
	return references, true
}

// assetListUnavailableItem is one planned item whose route cannot run now.
type assetListUnavailableItem struct {
	Position int    `json:"position"`
	Name     string `json:"name"`
	Reason   string `json:"reason"`
}

// assetListProposedContent is the Agent-facing result of the proposal tool.
// The state copy is the Schema's proposed message with the server's counts, so
// the Agent repeats what the person will see on the card.
type assetListProposedContent struct {
	ListID                  string                     `json:"list_id"`
	Version                 int64                      `json:"version"`
	Status                  string                     `json:"status"`
	ItemCount               int                        `json:"item_count"`
	PlannedStepCount        int                        `json:"planned_step_count"`
	PlannedModel3DStepCount int                        `json:"planned_model3d_step_count"`
	UnavailableItems        []assetListUnavailableItem `json:"unavailable_items"`
	// PriceTotals is what the whole list would cost at the default parameters,
	// one total per unit (#1081); UnpricedStepCount steps have no usable quote.
	PriceTotals       []budget.Amount `json:"price_totals,omitempty"`
	UnpricedStepCount int             `json:"unpriced_step_count,omitempty"`
	Message           string          `json:"message"`
}

// addAssetListEstimate tells the Agent, and through it the person, what the list
// would cost before any step runs. It is a note, never a condition (#700).
func (service *Service) addAssetListEstimate(content *assetListProposedContent, list assetlist.List,
	messages catalog.AssetListMessagesSchema) {
	policy := service.productionPlans
	if policy == nil || policy.Offerings == nil {
		return
	}
	offerings := map[string]generation.Offering{}
	for _, offering := range policy.Offerings() {
		offerings[string(offering.ID)] = offering
	}
	estimate := budget.EstimateSteps(list.OfferingIDs(), func(id string) (generation.Offering, bool) {
		offering, found := offerings[id]
		return offering, found
	})
	content.PriceTotals, content.UnpricedStepCount = estimate.Totals, estimate.Unpriced
	if note := strings.TrimSpace(messages.ProposedEstimate); note != "" && len(estimate.Totals) > 0 {
		format := budget.AmountFormat{LegacyLabel: policy.Budget.LegacyUnitLabel, Separator: policy.Budget.UnitSeparator}
		content.Message += " " + strings.ReplaceAll(note, "{totals}", format.List(estimate.Totals))
	}
	if note := strings.TrimSpace(messages.ProposedUnpriced); note != "" && estimate.Unpriced > 0 {
		content.Message += " " + strings.ReplaceAll(note, "{count}", strconv.Itoa(estimate.Unpriced))
	}
}

// automatic reports whether a confirmed list is produced by the runner. With
// automatic production off the message ends with the Schema's manual note
// (#508): the Agent makes the items itself once the person confirms.
func buildAssetListContent(list assetlist.List, messages catalog.AssetListMessagesSchema,
	automatic bool) assetListProposedContent {
	itemCount := list.ItemCount
	if itemCount == 0 && len(list.Items) > 0 {
		itemCount = len(list.Items)
	}
	unavailable := make([]assetListUnavailableItem, 0)
	for index, item := range list.Items {
		reasons := make([]string, 0)
		for _, step := range item.Route {
			if step.Available {
				continue
			}
			reason := strings.TrimSpace(step.Reason)
			if reason == "" {
				reason = step.Capability
			}
			if reason != "" {
				reasons = append(reasons, reason)
			}
		}
		if len(reasons) == 0 {
			continue
		}
		unavailable = append(unavailable, assetListUnavailableItem{
			Position: index + 1,
			Name:     item.Name,
			Reason:   strings.Join(reasons, "; "),
		})
	}
	status := list.Status
	if list.EffectiveStatus != "" {
		status = list.EffectiveStatus
	}
	message := strings.NewReplacer(
		"{count}", strconv.Itoa(itemCount),
		"{steps}", strconv.Itoa(list.PlannedStepCount),
	).Replace(assetListMessage(messages.Proposed,
		"Asset list proposed; wait for the person to confirm it."))
	if note := strings.TrimSpace(messages.ManualProduction); !automatic && note != "" {
		message += " " + note
	}
	return assetListProposedContent{
		ListID:                  list.ID,
		Version:                 list.Version,
		Status:                  status,
		ItemCount:               itemCount,
		PlannedStepCount:        list.PlannedStepCount,
		PlannedModel3DStepCount: list.PlannedModel3DStepCount,
		UnavailableItems:        unavailable,
		Message:                 message,
	}
}

// assetListReferenceRefusal words a refused crop reference with the decompose
// section's copy (#331), falling back to the generic invalid-items copy when
// the Catalog declares no decompose section.
func assetListReferenceRefusal(schema catalog.AssetListSchema, fallback string) string {
	if schema.Decompose != nil {
		if text := strings.TrimSpace(schema.Decompose.Messages.ReferenceInvalid); text != "" {
			return text
		}
	}
	return fallback
}

// assetListImageItemLimitRefusal words a list refused for taking more items
// from one source picture than maximum_items_per_image allows (#331).
func assetListImageItemLimitRefusal(schema catalog.AssetListSchema, fallback string) string {
	if schema.Decompose != nil {
		if text := strings.TrimSpace(schema.Decompose.Messages.ImageItemLimit); text != "" {
			return strings.ReplaceAll(text, "{maximum}",
				strconv.Itoa(schema.Decompose.MaximumItemsPerImage))
		}
	}
	return fallback
}

// assetListProductionAutomatic reports whether the Catalog declares automatic
// production: only then does a confirmed list get a run the runner advances
// (#328). The shipped default keeps it off (#494), and a confirmed list is a
// plan the Agent works through in the conversation.
func assetListProductionAutomatic(schema catalog.AssetListSchema) bool {
	return schema.Execution != nil && schema.Execution.Enabled
}

// assetListMessage keeps a historical Catalog's empty copy readable instead of
// handing the Agent an empty refusal.
func assetListMessage(declared, fallback string) string {
	if strings.TrimSpace(declared) == "" {
		return fallback
	}
	return declared
}

func assetListRefusal(reason string) ToolResult {
	content, _ := json.Marshal(map[string]any{"success": false, "error": reason})
	return ToolResult{AgentContent: string(content), Error: reason, NoSubmission: true}
}
