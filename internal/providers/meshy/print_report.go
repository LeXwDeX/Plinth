package meshy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/assets/printreport"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

type resultReportProjection struct {
	Kind    string `json:"kind"`
	Role    string `json:"role"`
	Variant string `json:"variant"`
}

// Report decoding is an explicit protocol projection, never a generic JSON
// path copier. Only the normalized domain envelope enters a durable claim.
// Version stays raw so the v2 path can ignore _version like any other unknown
// field; the v1 path still requires the string "v1".
type wirePrintability struct {
	Version       json.RawMessage            `json:"_version"`
	Status        string                     `json:"status"`
	IssueCount    *int64                     `json:"issue_count"`
	ErrorCount    *int64                     `json:"error_count"`
	WarningCount  *int64                     `json:"warning_count"`
	Metrics       *wirePrintMetrics          `json:"metrics"`
	IntendedPrint *printreport.IntendedPrint `json:"intended_print"`
	ThinWalls     *printreport.ThinWalls     `json:"thin_walls"`
	EvaluatedAt   *int64                     `json:"evaluated_at"`
}
type wirePrintMetrics struct {
	IsWatertight     *bool    `json:"is_watertight"`
	Volume           *float64 `json:"volume"`
	NonManifoldEdges *int64   `json:"non_manifold_edges"`
	DegenerateFaces  *int64   `json:"degenerate_faces"`
	Holes            *int64   `json:"holes"`
}
type wirePrintRepair struct {
	Route               string   `json:"route"`
	Applied             *bool    `json:"applied"`
	FacesBefore         *int64   `json:"faces_before"`
	FacesAfter          *int64   `json:"faces_after"`
	ThinAreaRatioBefore *float64 `json:"thin_area_ratio_before"`
	ThinAreaRatioAfter  *float64 `json:"thin_area_ratio_after"`
}

// v2TaskBodyLimits is the structural budget of a whole v2 task body (#1078). It
// only guards the recursive scan against hostile nesting; the report subtrees
// keep the printreport budget, and the 64 KiB byte budget is unchanged. Array
// elements count as fields, so the field count is left to the byte budget (a
// body within MaxBytes holds fewer than MaxBytes values): an unread array of
// a few thousand entries must not fail a paid task.
var v2TaskBodyLimits = printreport.Limits{MaxDepth: 32, MaxFields: printreport.MaxBytes}

// Legacy model responses do not need another unbounded copy. Oversized report
// responses retain no raw body and fail the report decoder's explicit budget.
func boundedReportWire(raw []byte) json.RawMessage {
	if len(raw) > printreport.MaxBytes {
		return nil
	}
	return append(json.RawMessage(nil), raw...)
}

func reportRequirement(offering generation.Offering, projection resultReportProjection) (generation.AssetRequirement, error) {
	if projection.Role == "" || projection.Variant == "" || !validReportLabel(projection.Role) || !validReportLabel(projection.Variant) {
		return generation.AssetRequirement{}, printreport.ErrInvalid
	}
	found := []generation.AssetRequirement{}
	for _, output := range offering.Outputs {
		if output.Role == projection.Role && output.Variant == projection.Variant && output.VariantPrefix == "" {
			found = append(found, output)
		}
	}
	if len(found) != 1 {
		return generation.AssetRequirement{}, printreport.ErrInvalid
	}
	output := found[0]
	if output.Role == "model" || output.Role == "image" || output.Minimum == nil || *output.Minimum != 1 || (output.Delivery != "" && output.Delivery != "required") || len(output.MediaTypes) != 1 || output.MediaTypes[0] != printreport.MediaType || output.MaxBytes <= 0 || output.MaxBytes > printreport.MaxBytes {
		return generation.AssetRequirement{}, printreport.ErrInvalid
	}
	return output, nil
}
func validReportLabel(label string) bool {
	if len(label) > 96 || strings.TrimSpace(label) != label {
		return false
	}
	for _, part := range strings.Split(label, ".") {
		if !validResultKey(part) {
			return false
		}
	}
	return true
}
func validateResultReports(offering generation.Offering, options wireOptions) error {
	if len(options.ResultReports) == 0 {
		return nil
	}
	if len(options.ResultReports) != 1 {
		return fmt.Errorf("result_reports requires one normalized report")
	}
	projection := options.ResultReports[0]
	switch projection.Kind {
	case "analysis":
		if options.Endpoint != "print/analyze" {
			return fmt.Errorf("analysis report requires print/analyze")
		}
	case "repair":
		if options.Endpoint != "print/repair" {
			return fmt.Errorf("repair report requires print/repair")
		}
	default:
		return fmt.Errorf("unknown normalized report kind")
	}
	if projection.Kind == "repair" {
		modelRequired, modelProjected := false, false
		for _, output := range offering.Outputs {
			if output.Role == "model" && output.Minimum != nil && *output.Minimum >= 1 && (output.Delivery == "" || output.Delivery == "required") && output.MaxBytes > 0 {
				modelRequired = true
			}
		}
		for _, asset := range options.ResultAssets {
			if asset.Role == "model" {
				modelProjected = true
			}
		}
		if !modelRequired || !modelProjected {
			return fmt.Errorf("repair report requires a required repaired model projection")
		}
	}
	if _, err := reportRequirement(offering, projection); err != nil {
		return fmt.Errorf("result_reports requires one bounded required report output")
	}
	for _, asset := range options.ResultAssets {
		if asset.Role == projection.Role {
			return fmt.Errorf("report role cannot also project upstream URLs")
		}
	}
	return nil
}

// decodeReportField decodes one report field. strict rejects unknown fields (the
// frozen v1 route); the v2 task object ignores them, because the official
// TaskBase says new fields can appear at any time and must be ignored
// (docs.meshy.ai/api/v2, read 2026-12-09). Known fields of the wrong type fail
// either way, and printreport.Marshal still enforces the required fields and
// values, so a v2 report the product cannot use still fails closed.
func decodeReportField(raw json.RawMessage, target any, strict bool) error {
	// A report subtree is held to the report budget wherever it sits (#1078).
	if printreport.CheckJSONBounds(raw) != nil {
		return printreport.ErrInvalid
	}
	return decodeWireValue(raw, target, strict)
}

// decodeWireValue decodes a wire value without the report budget; the v2 output
// object holds fields the product never reads, so only its report children are
// budgeted.
func decodeWireValue(raw json.RawMessage, target any, strict bool) error {
	if len(raw) == 0 || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return printreport.ErrInvalid
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if strict {
		decoder.DisallowUnknownFields()
	}
	if err := decoder.Decode(target); err != nil {
		return printreport.ErrInvalid
	}
	return nil
}
func reportVersion(raw json.RawMessage) string {
	var version string
	if len(raw) == 0 || json.Unmarshal(raw, &version) != nil {
		return ""
	}
	return version
}
func (response taskResponse) reportClaims(attemptID generation.AttemptID, offering generation.Offering, options wireOptions) ([]generation.ArtifactClaim, error) {
	if len(options.ResultReports) == 0 {
		return nil, nil
	}
	if err := validateResultReports(offering, options); err != nil {
		return nil, providerFailure(generation.FailureInvalidInput, false, "Meshy 报告输出声明无效")
	}
	// The unmodified response exists in memory only. Check before map decoding can
	// erase duplicate top-level fields. The v1 routes bound the whole body with
	// the report budget. The v2 task object also carries fields the product never
	// reads, which the official TaskBase allows to grow, so its whole body keeps
	// the syntax, duplicate-key and byte checks under a wider structural budget
	// and the budget proper bounds the report subtrees (decodeReportField, #1078).
	v2 := strings.TrimSpace(options.TaskEndpoint) != ""
	limits := printreport.Limits{}
	if v2 {
		limits = v2TaskBodyLimits
	}
	if err := printreport.CheckJSONBoundsWith(response.RawJSON, limits); err != nil {
		return nil, invalidPrintReport()
	}
	projection := options.ResultReports[0]
	requirement, _ := reportRequirement(offering, projection)
	envelope := printreport.Report{Format: printreport.Format, Kind: projection.Kind}
	// The report sits in the top-level body on the v1 routes and under output on
	// the v2 task object (docs.meshy.ai/api/v2, PrintAnalyzeOutput and
	// PrintRepairOutput, read 2026-12-09). The v1 analysis carries a _version
	// key that the v2 one does not have; on v2 it is ignored like any other
	// unknown field. The repair's intended_print is on the v2 task object itself,
	// not in output. The frozen v1 route keeps its strict decoding.
	source := response.Raw
	strict := !v2
	if v2 {
		source = nil
		if raw := response.Raw["output"]; len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			if err := decodeWireValue(raw, &source, false); err != nil {
				return nil, invalidPrintReport()
			}
		}
	}
	switch projection.Kind {
	case "analysis":
		var wire wirePrintability
		if err := decodeReportField(source["printability"], &wire, strict); err != nil || (strict && reportVersion(wire.Version) != "v1") {
			return nil, invalidPrintReport()
		}
		value := &printreport.Analysis{Status: wire.Status, IssueCount: wire.IssueCount, ErrorCount: wire.ErrorCount, WarningCount: wire.WarningCount, IntendedPrint: wire.IntendedPrint, ThinWalls: wire.ThinWalls, EvaluatedAtMS: wire.EvaluatedAt}
		if m := wire.Metrics; m != nil {
			value.Metrics = &printreport.Metrics{IsWatertight: m.IsWatertight, VolumeM3: m.Volume, NonManifoldEdges: m.NonManifoldEdges, DegenerateFaces: m.DegenerateFaces, Holes: m.Holes}
		}
		envelope.Analysis = value
	case "repair":
		value := &printreport.Repair{DetailsStatus: "not_reported"}
		if raw := response.Raw["intended_print"]; len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			value.IntendedPrint = &printreport.IntendedPrint{}
			if err := decodeReportField(raw, value.IntendedPrint, strict); err != nil {
				return nil, invalidPrintReport()
			}
		}
		if raw := source["print_repair_report"]; len(raw) > 0 && !bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			var wire wirePrintRepair
			if err := decodeReportField(raw, &wire, strict); err != nil {
				return nil, invalidPrintReport()
			}
			value.DetailsStatus = "reported"
			value.Route = wire.Route
			value.Applied = wire.Applied
			value.FacesBefore = wire.FacesBefore
			value.FacesAfter = wire.FacesAfter
			value.ThinAreaRatioBefore = wire.ThinAreaRatioBefore
			value.ThinAreaRatioAfter = wire.ThinAreaRatioAfter
		}
		envelope.Repair = value
	}
	raw, err := printreport.Marshal(envelope)
	if err != nil || int64(len(raw)) > requirement.MaxBytes {
		return nil, invalidPrintReport()
	}
	return []generation.ArtifactClaim{{ID: fmt.Sprintf("%s:report:%s", attemptID, projection.Kind), Role: projection.Role, Variant: projection.Variant, MediaType: printreport.MediaType, Inline: raw}}, nil
}
func invalidPrintReport() error {
	return providerFailure(generation.FailureProtocol, false, "Meshy 返回的打印报告无效")
}

func (projection *resultReportProjection) UnmarshalJSON(raw []byte) error {
	if err := printreport.CheckJSONBounds(raw); err != nil {
		return printreport.ErrInvalid
	}
	type declaration resultReportProjection
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode((*declaration)(projection)); err != nil {
		return printreport.ErrInvalid
	}
	return nil
}
