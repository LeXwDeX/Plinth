package generationtool

import (
	"context"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

// #1463: paid calls the source check of processing steps (#1462) never sees.
// The Agent makes a new model although the person asked for a step on an
// existing one, sends a picture the person did not mean, or runs a model from
// another provider than the one they named (#1471). Like #753 the
// call goes back to the Agent once and the person sees nothing of it; the same
// call in a later round runs. Everything read here is stored with the turn, so
// a replay after a restart decides the same.
func (executor *Executor) objectCorrection(ctx context.Context, command chat.ToolCommand) (chat.ToolResult, bool) {
	latest := executor.latestUserIndex(command.History, len(command.History))
	options := command.Options
	if latest < 0 || command.History[latest].ServerGenerated || options.PlanContinuation != "" || options.InputSource != "" ||
		options.Multiview != nil {
		return chat.ToolResult{}, false
	}
	mismatch := executor.objectMismatch
	if executor.answersCard(ctx, command) {
		// A card's answer says nothing new about pictures or a new model, but it
		// goes on with the part the card was opened for (#1466).
		mismatch = func(ctx context.Context, command chat.ToolCommand, latest int) (correctionKind, string) {
			if text := executor.mergedWhole(ctx, command, latest); text != "" {
				return correctedPart, text
			}
			return correctedPart, executor.otherPart(ctx, command, latest, executor.chat.Processing.PartCorrection)
		}
	}
	kind, text := mismatch(ctx, command, latest)
	if text == "" {
		return chat.ToolResult{}, false
	}
	round := chat.ToolCallRound(command.Call.ID)
	if limit := executor.chat.Agent.MaxToolRoundsPerTurn; limit > 0 && round+1 >= limit {
		// Handed back this late, the step would not run in this reply at all.
		return chat.ToolResult{}, false
	}
	for _, call := range command.EarlierCalls {
		if chat.ToolCallRound(call.ID) >= round {
			continue
		}
		// A call insists only on what it was handed back for: a rebuild, part or
		// provider corrected before is no yes to a wrong picture, and the other
		// way round (#1466, #1471). Another part is a new mistake as well.
		if before, earlier := executor.earlierMismatch(ctx, command, call, latest, mismatch); earlier != "" && before == kind &&
			(kind != correctedPart || earlier == text) {
			return chat.ToolResult{}, false
		}
	}
	executor.logger.Info("agent tool call handed back: not the object or step the person asked for",
		"session_id", command.SessionID, "assistant_message_id", command.AssistantMessageID,
		"call_id", command.Call.ID, "tool", command.Tool.Name)
	return chat.ToolResult{Error: text, NoSubmission: true, NotFailure: true}, true
}

// earlierMismatch is the correction an earlier call of the reply got; "" for none.
func (executor *Executor) earlierMismatch(ctx context.Context, command chat.ToolCommand, call chat.ToolCall, latest int,
	mismatch func(context.Context, chat.ToolCommand, int) (correctionKind, string)) (correctionKind, string) {
	for _, tool := range executor.chat.Tools {
		if tool.Name == call.Name {
			command.Tool = tool
			command.Call.ID, command.Call.Name, command.Call.Arguments = call.ID, call.Name, call.Arguments
			return mismatch(ctx, command, latest)
		}
	}
	return 0, ""
}

// correctionKind is what a call was handed back for.
type correctionKind int

const (
	correctedRebuild correctionKind = iota + 1
	correctedPart
	correctedSeller
	correctedPicture
)

// objectMismatch is the correction a call needs; "" when it fits.
func (executor *Executor) objectMismatch(ctx context.Context, command chat.ToolCommand, latest int) (correctionKind, string) {
	if text := executor.rebuildInsteadOfStep(ctx, command, latest); text != "" {
		return correctedRebuild, text
	}
	if text := executor.mergedWhole(ctx, command, latest); text != "" {
		return correctedPart, text
	}
	if text := executor.otherPart(ctx, command, latest, executor.chat.Processing.PartCorrection); text != "" {
		return correctedPart, text
	}
	if text := executor.otherSeller(command, latest); text != "" {
		return correctedSeller, text
	}
	return correctedPicture, executor.otherPicture(command, latest)
}

// otherSeller: the message names a model by the provider that sells it, and the
// call would run the model of the same title from another one (#1471). The model
// IDs of the two look alike, so the Agent takes the wrong one. A model the
// person picked for the session is left alone, and one they declined ("not
// Meshy's") is not named.
func (executor *Executor) otherSeller(command chat.ToolCommand, latest int) string {
	template := executor.chat.Processing.SellerCorrection
	if template == "" || command.Tool.Processing != nil || command.Tool.ModelArgument == "" {
		return ""
	}
	var arguments map[string]json.RawMessage
	if json.Unmarshal(command.Call.Arguments, &arguments) != nil {
		return ""
	}
	// The step runs with or without pictures; either way the ids differ alike.
	for _, capability := range []generation.Capability{command.Tool.FallbackCapability, command.Tool.Capability} {
		if capability == "" {
			continue
		}
		choice, err := executor.chooseOffering(command, capability, arguments, modelInput{}, "")
		if err != nil || choice.Offering.ID == "" || choice.Source == "user" {
			continue
		}
		available := slices.DeleteFunc(slices.Clone(executor.gateway.Offerings(capability)), func(offering generation.Offering) bool {
			return !offering.Enabled || !executor.gateway.OfferingAvailable(offering.ID)
		})
		// The page shows names in the person's language: "Nano Banana 3 (Latest)".
		text := strings.ToLower(command.History[latest].Content)
		for _, offering := range append(slices.Clone(available), choice.Offering) {
			if shown := strings.ToLower(executor.localized(command, offering.ModelName)); shown != "" {
				text = strings.ReplaceAll(text, shown, strings.ToLower(offering.ModelName))
			}
		}
		if named, found := chat.NamedTwin(executor.sellerNamed(text, append(slices.Clone(available), choice.Offering)), choice.Offering, available, executor.negatedAt); found {
			return executor.fillText(command, template,
				"{named}", executor.localized(command, OfferingModelName(named))+" (model="+named.ModelID+")",
				"{requested}", executor.localized(command, OfferingModelName(choice.Offering)))
		}
	}
	return ""
}

// sellerLink joins a model to the provider written after it.
var sellerLink = regexp.MustCompile(`^[\s，,]*(?:via|on|from|through|走|经由|经过|经|通过)\s*`)

// sellerNamed writes a provider's own brand where a lower-case text names one of
// its models by an alias of the provider ("谷歌的 nano banana 3", #1475). One with
// another provider in the same clause ("Meshy 提供的谷歌 Nano Banana 3") means that one.
func (executor *Executor) sellerNamed(text string, offerings []generation.Offering) string {
	for _, offering := range offerings {
		title, _, _ := strings.Cut(strings.ReplaceAll(strings.ToLower(offering.ModelName), "（", "("), "(")
		// People write the title with hyphens or more spaces too, as NamedTwin reads it.
		words := strings.FieldsFunc(title, func(r rune) bool { return r == '-' || r == '_' || unicode.IsSpace(r) })
		title = strings.Join(words, " ")
		for index := range words {
			words[index] = regexp.QuoteMeta(words[index])
		}
		written := strings.Join(words, `[-_\s]+`)
		brands := chat.ServiceBrands(offering)
		for _, alias := range executor.chat.Processing.SellerAliases[offering.ProviderID] {
			if title == "" || len(brands) == 0 {
				break
			}
			alias = regexp.QuoteMeta(strings.ToLower(alias))
			brand := strings.ToLower(brands[0])
			// "Nano Banana 3（谷歌）" is written after the title.
			text = regexp.MustCompile(written+`\s*[(（]\s*`+alias).ReplaceAllLiteralString(text, title+"("+brand)
			pattern := regexp.MustCompile(alias + `\s*(?:的|家的|官方的|直连的|'s|’s)?\s*` + written)
			var named strings.Builder
			from := 0
			for _, at := range pattern.FindAllStringSubmatchIndex(text, -1) {
				if slices.ContainsFunc(offerings, func(other generation.Offering) bool {
					return other.ProviderID != offering.ProviderID && slices.ContainsFunc(chat.ServiceBrands(other), func(brand string) bool {
						// "Meshy 上的谷歌 …", "Google … via Meshy": anywhere before it in
						// the clause, or linked right after it; not "不要 Meshy 的谷歌 …".
						brand = strings.ToLower(brand)
						before := lastClause(text[:at[0]])
						if at := strings.LastIndex(before, brand); at >= 0 && !executor.negatedAt(before, at) {
							return true
						}
						after := sellerLink.FindString(text[at[1]:])
						return after != "" && strings.HasPrefix(text[at[1]+len(after):], brand)
					})
				}) {
					continue
				}
				named.WriteString(text[from:at[0]] + brand + "的" + title)
				from = at[1]
			}
			text = named.String() + text[from:]
		}
	}
	return text
}

// rebuildInsteadOfStep: a selected or named model, words that ask for a step
// on it, none that ask for a new one, and a call that builds from scratch.
func (executor *Executor) rebuildInsteadOfStep(ctx context.Context, command chat.ToolCommand, latest int) string {
	schema := executor.chat.Processing
	if schema.RebuildCorrection == "" || command.Tool.Processing != nil ||
		(command.Tool.Capability != generation.TextTo3D && command.Tool.Capability != generation.ImageTo3D) {
		return ""
	}
	text := strings.ToLower(command.History[latest].Content)
	model := ""
	if named, _ := executor.mentionedModels(ctx, command); len(named) > 0 {
		// Every model written, and a part as a part: which of them the step
		// works on is for the Agent to read, and its handle alone would make
		// the source check take the wrong model for the one the person meant.
		handles := make([]string, 0, len(named))
		for _, attachment := range named {
			handle := writtenHandle(text, attachment.Handle)
			if handle != attachment.Handle && !strings.Contains(text, strings.ToLower(handle)) && !executor.modelHasParts(ctx, command, attachment.TaskID) {
				handle = attachment.Handle // "@model2 #2 号配色" is no part (#1466).
			}
			handles = append(handles, handle)
		}
		model = strings.Join(handles, ", ")
	} else if len(command.Options.UnavailableModels) > 0 {
		return "" // The model they named is gone; the selected one is not it (#1461).
	} else if task, _ := selectedModelTask(command); task != "" {
		model = handleOf(command, generation.TaskID(task))
	}
	if model == "" || executor.asksForAnyObject(ctx, command) ||
		!executor.asksForModelStep(command.Tool.Capability, text) {
		return ""
	}
	return executor.fillText(command, schema.RebuildCorrection, "{model}", model)
}

// asksForModelStep reports a word for a step on a model in a lower-case text.
// One that names no part of a model and is written right before a service that
// makes models ("换成 Meshy") changes who makes it, unless the part is written
// beside them: "换贴图 Meshy", "换成 Meshy 的贴图" and "材质换成 Meshy 的" are steps.
func (executor *Executor) asksForModelStep(capability generation.Capability, text string) bool {
	schema := executor.chat.Processing
	var brands, parts []string
	for _, offering := range executor.gateway.Offerings(capability) {
		for _, brand := range chat.ServiceBrands(offering) {
			brands = append(brands, strings.ToLower(brand))
		}
	}
	// The parts are the objects the step words themselves name: a "version" is
	// no part, so "换成 Meshy 最新版本" still changes the service.
	for _, object := range schema.StepObjectWords {
		object = strings.ToLower(object)
		if slices.ContainsFunc(schema.ModelStepWords, func(word string) bool { return strings.Contains(strings.ToLower(word), object) }) {
			parts = append(parts, object)
		}
	}
	return slices.ContainsFunc(schema.ModelStepWords, func(word string) bool {
		word = strings.ToLower(word)
		if slices.ContainsFunc(parts, func(part string) bool { return strings.Contains(word, part) }) {
			return containsWord(text, word)
		}
		var kept strings.Builder
		rest := text
		for {
			before, after, found := strings.Cut(rest, word)
			if !found {
				break
			}
			kept.WriteString(before)
			service := strings.TrimPrefix(after, " ")
			named := slices.ContainsFunc(brands, func(brand string) bool { return strings.HasPrefix(service, brand) })
			if !named || slices.ContainsFunc(parts, func(part string) bool {
				return strings.HasSuffix(strings.TrimSpace(before), part) || containsWord(executor.objectOf(after), part)
			}) {
				kept.WriteString(word)
			}
			rest = after
		}
		kept.WriteString(rest)
		return containsWord(kept.String(), word)
	})
}

// writtenHandle is a model's handle as the lower-case text writes it: with the
// number of the part when only a part is named (@model2#3).
func writtenHandle(text, handle string) string {
	parts, _ := writtenParts(text, handle)
	if len(parts) == 0 {
		return handle
	}
	return partName(handle, parts[0])
}

// otherPicture: the person named pictures (else selected some, else attached
// them) and a paid 3D call sends none of those. A picture this reply made, such
// as a cleaned-up copy, and a three-view group are the Agent's own work on them.
// A new model made from text alone is one only when the message names a picture:
// a selected or attached one may have nothing to do with it.
func (executor *Executor) otherPicture(command chat.ToolCommand, latest int) string {
	template := executor.chat.Processing.PictureCorrection
	if template == "" || len(command.Options.ReferenceImageIndices) > 0 {
		return ""
	}
	var arguments map[string]json.RawMessage
	if json.Unmarshal(command.Call.Arguments, &arguments) != nil {
		return ""
	}
	var used []string
	var err error
	switch processing := command.Tool.Processing; {
	case processing != nil:
		if processing.ReferenceArgument == "" {
			return ""
		}
		// As the step does: a picture of the turn it was not given is not sent.
		// A step without one is left alone: "the model of @img1, in wood" names
		// the picture to say which model, not as a reference to pay for.
		_, asked := arguments[processing.ReferenceArgument]
		_, handles := arguments[executor.chat.Context.ReferenceHandlesArgument]
		if !asked && !handles {
			return ""
		}
		used, err = executor.selectReferencesBy(command, arguments, processing.ReferenceArgument)
	case command.Tool.Capability == generation.ImageTo3D || command.Tool.Capability == "image-to-splat":
		if executor.isMultiviewTool(command) && rawString(arguments[executor.chat.ThreeView.Multiview.GroupArgument]) != "" {
			return ""
		}
		used, err = executor.callReferences(command, arguments)
	case command.Tool.Capability == generation.TextTo3D:
	default:
		return ""
	}
	if err != nil {
		return "" // The ordinary path refuses pictures that do not resolve.
	}
	wanted, handles, named := executor.personPictures(command, latest)
	if len(wanted) == 0 || len(used) == 0 && !named {
		return ""
	}
	made := slices.Clone(command.Turn.ImageURLs)
	for _, attachment := range command.Turn.Attachments {
		made = append(made, attachment.URL)
	}
	if slices.ContainsFunc(used, func(url string) bool { return slices.Contains(wanted, url) || slices.Contains(made, url) }) {
		return ""
	}
	return executor.fillText(command, template, "{pictures}", strings.Join(handles, ", "))
}

// personPictures are the addresses of the pictures the person meant and how to
// name them; named reports that the message writes them. A handle that names no
// usable picture settles nothing.
func (executor *Executor) personPictures(command chat.ToolCommand, latest int) (urls, handles []string, named bool) {
	policy := executor.handlePolicy()
	message := command.History[latest]
	pictures := policy
	pictures.Prefixes = maps.Clone(policy.Prefixes)
	delete(pictures.Prefixes, chat.AttachmentKindModel)
	for _, prefix := range []string{executor.chat.CanvasLayers.HandlePrefix, executor.projectHandlePrefix()} {
		if prefix != "" && strings.Contains(strings.ToLower(message.Content), strings.ToLower(prefix)) {
			return nil, nil, false // A board or project picture was named, not one of these.
		}
	}
	add := func(token string) {
		resolved, err := policy.ResolveHandles(command.ReferenceHistory(), command.Options.Selection, []string{token}, chat.AttachmentKindImage)
		if err != nil {
			return
		}
		for _, item := range resolved {
			if item.URL != "" {
				urls, handles = append(urls, item.URL), append(handles, token)
			}
		}
	}
	if pictures.NamesHandle(message.Content) {
		for _, token := range handleTokenPattern.FindAllString(message.Content, -1) {
			if _, _, ok := pictures.Parse(token); ok {
				add(strings.ToLower(token))
			}
		}
		return urls, handles, true
	}
	for _, attachment := range command.Options.Selection {
		if attachment.Kind != chat.AttachmentKindImage {
			continue
		}
		if attachment.URL != "" {
			urls = append(urls, attachment.URL)
		}
		if attachment.Handle != "" {
			add(attachment.Handle)
		}
	}
	urls = append(urls, message.ImageURLs...)
	for _, attachment := range message.Attachments {
		if attachment.Kind == chat.AttachmentKindImage && attachment.Handle != "" {
			handles = append(handles, attachment.Handle)
		}
	}
	slices.Sort(handles)
	handles = slices.Compact(handles)
	if len(handles) == 0 {
		return nil, nil, false
	}
	return urls, handles, false
}
