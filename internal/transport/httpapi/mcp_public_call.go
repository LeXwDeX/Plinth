package httpapi

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/mcppublic"
	schemacontract "github.com/LeXwDeX/Plinth/internal/schema"
)

// call_service (#1496) runs one service with the input the caller wrote. It
// takes the road of the other start tools (a frozen input, an access-key grant,
// a Task of the generation kernel), and adds no judgement of its own: no default
// service, no style lock or purpose values, no reasons for advised parameters
// and no cut of a picture list. What the service would not run as written (an
// unknown parameter, one the platform sets, one another value overrides or
// switches off) is refused by name before anything is made, never dropped.

type mcpFrozen = func(*mcpOutcome, error) (mcppublic.NamedAsset, generation.PreparedInput, generation.Offering, *mcpOutcome, error)

// mcpFreezeDirect is mcpFreeze for call_service.
func (s *Server) mcpFreezeDirect(call *mcpCall, request mcpStartRequest) (
	mcppublic.NamedAsset, generation.PreparedInput, generation.Offering, *mcpOutcome, error,
) {
	var stop mcpFrozen = func(outcome *mcpOutcome, err error) (mcppublic.NamedAsset, generation.PreparedInput, generation.Offering, *mcpOutcome, error) {
		return mcppublic.NamedAsset{}, generation.PreparedInput{}, generation.Offering{}, outcome, err
	}
	offering, outcome := s.mcpCalledOffering(call, request)
	if outcome != nil {
		return stop(outcome, nil)
	}
	input, sources, outcome, err := s.mcpDirectInput(call, offering, request.parameters)
	if outcome != nil || err != nil {
		return stop(outcome, err)
	}
	// A service whose source must be of the same asset cannot start in a new one.
	asset, outcome, err := s.mcpResolveAsset(call, request, len(sources) > 0)
	if outcome != nil || err != nil {
		return stop(outcome, err)
	}
	subject := mcppublic.Subject{AssetID: asset.SessionID, AssetTitle: asset.Title}
	for _, source := range sources {
		inside, err := s.generation.TaskInSession(call.ctx, call.owner, asset.SessionID, source)
		if err != nil {
			return stop(nil, err)
		}
		if !inside {
			return stop(s.mcpMessageProblem(call, "source_not_found", s.application.MCPPublic.Messages.SourceNotFound, subject), nil)
		}
	}
	// The kernel freezes why an advised parameter was changed; here the reason is
	// always that the caller wrote it.
	reasons := map[string]string{}
	for name := range request.parameters {
		if offering.AdvisedParameter(name) {
			reasons[name] = s.mcpText(call.locale, s.application.MCPPublic.Messages.CallerSetReason)
		}
	}
	prepared, failure := s.prepareDirectInput(call.ctx, call.owner, directPrepare{
		SessionID: asset.SessionID, Capability: offering.Capability, OfferingID: offering.ID, Input: input,
		ParameterReasons: reasons, Verbatim: true,
	})
	if failure != nil {
		return stop(s.mcpDirectFailure(call, failure, subject))
	}
	return asset, prepared, offering, nil, nil
}

// mcpCalledOffering is the service a call names. A retired one is refused with
// the name of its replacement and never replaced.
func (s *Server) mcpCalledOffering(call *mcpCall, request mcpStartRequest) (generation.Offering, *mcpOutcome) {
	offering, found := s.generation.Offering(generation.OfferingID(request.service))
	if !found || !offering.Enabled {
		offering, found = s.mcpReplacement(request.service)
	}
	if !found || !slices.Contains(call.tool.declared.Capabilities, offering.Capability) {
		return generation.Offering{}, s.mcpMessageProblem(call, "service_not_found", s.application.MCPPublic.Messages.ServiceNotFound,
			mcppublic.Subject{}, "{service}", request.service)
	}
	request.capability = offering.Capability
	return s.mcpNamedOffering(call, request)
}

// mcpDirectInput checks the caller's input against the service's declaration
// and returns it encoded, with the Tasks that must belong to the asset the call
// works on. The kernel still validates every value when it freezes the input.
func (s *Server) mcpDirectInput(call *mcpCall, offering generation.Offering, given map[string]any) (json.RawMessage, []generation.TaskID, *mcpOutcome, error) {
	details := s.application.MCPPublic.Messages.InvalidDetails
	refuse := func(name, text string, holders ...string) (json.RawMessage, []generation.TaskID, *mcpOutcome, error) {
		outcome := s.mcpInvalidArguments(call.locale, s.mcpInvalidDetail(call.locale, "$.input."+name, text, holders...))
		return nil, nil, &outcome, nil
	}
	declared := make(map[string]generation.Parameter, len(offering.Parameters))
	for _, parameter := range offering.Parameters {
		declared[parameter.Name] = parameter
	}
	names := slices.Sorted(maps.Keys(given))
	for _, name := range names {
		parameter, known := declared[name]
		switch {
		case !known:
			return refuse(name, details.InputUnknown)
		case name == offering.ExtraConsentParameter():
			return refuse(name, details.InputConsent)
		case parameter.Fixed:
			return refuse(name, details.InputFixed, "{value}", string(parameter.Default))
		case !mcpCallerParameter(offering, parameter):
			return refuse(name, details.InputClosed)
		}
	}
	applied := mcpAppliedValues(offering, given)
	for _, name := range names {
		if !sameJSONValue(applied[name], given[name]) {
			value, _ := json.Marshal(applied[name])
			return refuse(name, details.InputOverridden, "{value}", string(value))
		}
		if mcpSwitchedOff(declared[name], applied) {
			return refuse(name, details.InputNotApplied)
		}
	}
	input := maps.Clone(given)
	if input == nil {
		input = map[string]any{}
	}
	var sources []generation.TaskID
	for _, name := range names {
		parameter := declared[name]
		id, isText := given[name].(string)
		role, isSource := schemacontract.SourceParameterRole(parameter)
		if !isText || !isSource {
			continue
		}
		source, value, detail, err := s.mcpDirectSource(call, offering, parameter, role, id)
		if err != nil {
			return nil, nil, nil, err
		}
		if detail != "" {
			return refuse(name, detail, "{parts}", strings.Join(mcpSplitParts(source), ", "))
		}
		input[name] = value
		if parameter.SameSession && source.ID != "" {
			sources = append(sources, source.ID)
		}
	}
	if outcome := s.mcpDirectMask(call, offering, given); outcome != nil {
		return nil, nil, outcome, nil
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return nil, nil, nil, err
	}
	// As for every start tool: the server gives the extra-credit consent, and the
	// access-key policy decides the exact input it is given for.
	consented, err := generationtool.ConsentInput(offering, encoded)
	return consented, sources, nil, err
}

// mcpDirectSource resolves the value of a model source. A task parameter keeps
// the Task ID; a file parameter takes a Task ID, whose main model file is used,
// or the ID of one saved model file. detail says why it cannot be used.
func (s *Server) mcpDirectSource(call *mcpCall, offering generation.Offering, parameter generation.Parameter,
	role generation.ParameterSemantic, id string) (source generation.Task, value, detail string, err error) {
	details := s.application.MCPPublic.Messages.InvalidDetails
	source, err = s.generation.Get(call.ctx, call.owner, generation.TaskID(id))
	switch {
	case generation.IsCode(err, generation.ErrNotFound) || generation.IsCode(err, generation.ErrForbidden):
		if role != generation.SemanticSourceAsset || s.pictureAssets == nil {
			return generation.Task{}, "", details.InputSourceMissing, nil
		}
		files, loadErr := s.pictureAssets.LoadInputAssets(call.ctx, call.owner, []generation.AssetID{generation.AssetID(id)})
		if loadErr != nil {
			return generation.Task{}, "", "", loadErr
		}
		file, found := files[generation.AssetID(id)]
		if !found {
			return generation.Task{}, "", details.InputSourceMissing, nil
		}
		return generation.Task{ID: file.TaskID}, id, "", nil
	case err != nil:
		return generation.Task{}, "", "", err
	case source.State != generation.TaskSucceeded:
		return source, "", details.InputSourceMissing, nil
	case role != generation.SemanticSourceAsset:
		return source, id, "", nil
	case len(mcpSplitParts(source)) > 1:
		// Each part is a file of its own: which one is the caller's to say (#1476).
		return source, "", details.InputSourceParts, nil
	}
	only := offering
	only.Parameters = []generation.Parameter{parameter}
	binding, bindErr := generation.BindModelSource(only, source, "", s.application.MCPPublic.Generation.SourceVariantPreference)
	if bindErr != nil {
		return source, "", details.InputSourceIncompatible, nil
	}
	return source, binding.Value, "", nil
}

// mcpDirectMask checks a mask with the rules of generate_image: the provider
// would refuse a mask that does not fit its first picture after it was sent.
func (s *Server) mcpDirectMask(call *mcpCall, offering generation.Offering, given map[string]any) *mcpOutcome {
	parameter, declared := mcpSemanticParameter(offering, generation.SemanticMask)
	mask, _ := given[parameter.Name].(string)
	if !declared || mask == "" {
		return nil
	}
	pictures, _ := mcpSemanticParameter(offering, generation.SemanticReferenceImage)
	first, _ := given[pictures.Name].(string)
	if list, ok := given[pictures.Name].([]any); ok && len(list) > 0 {
		first, _ = list[0].(string)
	}
	if first == "" {
		outcome := s.mcpInvalidArguments(call.locale, s.mcpInvalidDetail(call.locale, "$.input."+parameter.Name,
			s.application.MCPPublic.Messages.InvalidDetails.MaskWithoutImage))
		return &outcome
	}
	_, _, outcome := s.mcpMaskProblem(call, mcpStartRequest{mask: mask, images: []string{first}}, parameter)
	return outcome
}

// mcpCallerParameter says whether call_service lets a caller write a parameter:
// what the Agent may set, the pictures, the mask and the model sources. A source
// address stays closed: the server fetches no address a caller names.
func mcpCallerParameter(offering generation.Offering, parameter generation.Parameter) bool {
	if parameter.Fixed || parameter.Name == offering.ExtraConsentParameter() ||
		parameter.Presentation != nil && parameter.Presentation.Surface == schemacontract.SurfaceHidden {
		return false
	}
	switch parameter.Type {
	case "task", "asset", "asset-array":
		return true
	}
	return offering.AgentParameterAllowed(parameter)
}

// mcpAcceptedIDs names the IDs a picture or source input takes, for list_services.
func mcpAcceptedIDs(parameter generation.Parameter) []string {
	switch role, _ := schemacontract.SourceParameterRole(parameter); {
	case parameter.Type == "task":
		return []string{"task_id"}
	case role == generation.SemanticSourceAsset:
		return []string{"task_id", "model_asset_id"}
	}
	return []string{"image_id"}
}

// mcpAppliedValues is the caller's input as the service's declaration leaves
// it: defaults filled in, then the declared overrides applied.
func mcpAppliedValues(offering generation.Offering, given map[string]any) map[string]any {
	values := maps.Clone(given)
	if values == nil {
		values = map[string]any{}
	}
	for _, parameter := range offering.Parameters {
		if _, present := values[parameter.Name]; present || len(parameter.Default) == 0 {
			continue
		}
		var fallback any
		if json.Unmarshal(parameter.Default, &fallback) == nil {
			values[parameter.Name] = fallback
		}
	}
	schemacontract.ApplyForcedValues(offering.Parameters, values)
	return values
}

// mcpSwitchedOff says whether another value keeps the parameter from being
// sent. A condition on the parameter's own value is not one: there the value
// itself (an "auto", a false) asks for nothing to be sent.
func mcpSwitchedOff(parameter generation.Parameter, values map[string]any) bool {
	others := parameter
	others.OmitWhen = slices.DeleteFunc(slices.Clone(parameter.OmitWhen), func(condition schemacontract.ParameterCondition) bool {
		return condition.Parameter == parameter.Name
	})
	return schemacontract.ParameterOmitted(others, values)
}

func sameJSONValue(left, right any) bool {
	plain := func(value any) (decoded any) {
		encoded, err := json.Marshal(value)
		if err != nil || json.Unmarshal(encoded, &decoded) != nil {
			return value
		}
		return decoded
	}
	return reflect.DeepEqual(plain(left), plain(right))
}

// mcpRepeatCapabilities are the capabilities whose earlier failed attempts
// count when a step is checked for a repeated charge: the tool's own. call_service
// offers every capability, so it counts as the tool made for this one.
func (s *Server) mcpRepeatCapabilities(call *mcpCall, capability generation.Capability) []generation.Capability {
	if call.tool.declared.Name != catalog.MCPToolCallService {
		return call.tool.declared.Capabilities
	}
	for _, tool := range s.application.MCPPublic.Tools {
		if tool.Name != catalog.MCPToolCallService && slices.Contains(tool.Capabilities, capability) {
			return tool.Capabilities
		}
	}
	return nil
}

// mcpCalledOutcome is call_service's answer: the Task and no more. A failure is
// only there when a retry finds a Task that already failed.
func (s *Server) mcpCalledOutcome(call *mcpCall, task generation.Task, subject mcppublic.Subject) mcpOutcome {
	view, _ := s.mcpTaskView(call.locale, task)
	data := map[string]any{
		"task_id": string(task.ID), "state": view.State, "terminal": view.Terminal,
		"service": string(task.Offering.ID), "poll_after_seconds": view.PollAfterSeconds,
	}
	if view.Failure != nil {
		data["failure"] = view.Failure
	}
	outcome := mcpOutcome{data: data, subject: subject}
	if s.application.MCPPublic.Tasks.Enabled {
		reference := mcpTaskReference(s.application.MCPPublic, task, view)
		outcome.task = &reference
	}
	return outcome
}

// mcpRuleView is one rule of a service about values that go together: its
// sentence, and for a rule that counts, how many of the parameters to give.
type mcpRuleView struct {
	Message    string   `json:"message,omitempty"`
	Parameters []string `json:"parameters,omitempty"`
	Minimum    *int     `json:"minimum,omitempty"`
	Maximum    *int     `json:"maximum,omitempty"`
}

func mcpRulesOf(offering generation.Offering) []mcpRuleView {
	var rules []mcpRuleView
	for _, rule := range offering.InputRules {
		view := mcpRuleView{Message: rule.Message}
		if len(rule.ForbiddenWhen) == 0 && rule.MaxTotalItems == 0 {
			for _, name := range rule.Parameters {
				if index := slices.IndexFunc(offering.Parameters, func(p generation.Parameter) bool { return p.Name == name }); index >= 0 &&
					mcpCallerParameter(offering, offering.Parameters[index]) {
					view.Parameters = append(view.Parameters, name)
				}
			}
			minimum, maximum := rule.Minimum, rule.Maximum
			view.Minimum, view.Maximum = &minimum, &maximum
		}
		if view.Message != "" || len(view.Parameters) > 0 {
			rules = append(rules, view)
		}
	}
	return rules
}

// mcpDownloadBase is what the download addresses of an answer start with: the
// public address's own origin and prefix when the request came to its host,
// else the address the request used.
func (s *Server) mcpDownloadBase(host string, secure bool) string {
	if s.mcpPublic.URL != "" {
		base := strings.TrimSuffix(s.mcpPublic.URL, s.application.MCPPublic.Path)
		scheme, public, _ := strings.Cut(base, "://")
		public, _, _ = strings.Cut(public, "/")
		// A client leaves the scheme's own port out of Host, so an address that
		// writes it (https://host:443/mcp) is still the same host.
		port := ":80"
		if strings.EqualFold(scheme, "https") {
			port = ":443"
		}
		if host != "" && strings.EqualFold(strings.TrimSuffix(public, port), strings.TrimSuffix(host, port)) {
			return base
		}
	}
	if host == "" {
		return ""
	}
	if secure {
		return "https://" + host
	}
	return "http://" + host
}

// MCPPublicRuntime is what the process tells the web server about the external
// listener: whether it opens it, and its public address ("" when none is set).
type MCPPublicRuntime struct {
	Listening bool
	URL       string
}

// mcpPublicServed says whether this server can serve the external MCP at all.
func (s *Server) mcpPublicServed() bool {
	service := s.application.MCPPublic
	return service != nil && service.Enabled && s.mcpIdentity != nil && s.mcpStatus != nil
}
