package meshy

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/generation"
)

const reportMIME = "application/vnd.art-ai.print-report+json"
const analysisWire = `{"_version":"v1","status":"error","issue_count":1,"error_count":1,"warning_count":0,"metrics":{"is_watertight":false,"volume":-2.5,"non_manifold_edges":0,"degenerate_faces":0,"holes":0},"evaluated_at":1700000001000}`

func reportOffering(kind string) generation.Offering {
	one := 1
	endpoint := "print/analyze"
	variant := "printability.v1.json"
	if kind == "repair" {
		endpoint = "print/repair"
		variant = "print-repair.v1.json"
	}
	options := map[string]any{"endpoint": endpoint, "api_version": "v1", "result_reports": []map[string]string{{"kind": kind, "role": "report", "variant": variant}}}
	outputs := []generation.AssetRequirement{{Role: "report", Variant: variant, Minimum: &one, MediaTypes: []string{reportMIME}, MaxBytes: 32 << 10}}
	if kind == "repair" {
		options["result_assets"] = []map[string]string{{"path": "model_urls", "role": "model", "mode": "map"}}
		outputs = append(outputs, generation.AssetRequirement{Role: "model", Variant: "glb", Minimum: &one, MediaTypes: []string{"model/gltf-binary"}, MaxBytes: 1 << 20})
	}
	raw, _ := json.Marshal(options)
	return generation.Offering{ProviderOptions: raw, Outputs: outputs}
}

func TestPrintNestedEndpointContract(t *testing.T) {
	for _, endpoint := range []string{"print/analyze", "print/repair", "print/multicolor", "text-to-3d"} {
		options, _ := json.Marshal(map[string]string{"endpoint": endpoint, "api_version": "v1"})
		got, version, err := wireRoute(generation.Offering{ProviderOptions: options})
		if err != nil || got != endpoint || version != "v1" {
			t.Errorf("safe endpoint %q: %q %q %v", endpoint, got, version, err)
		}
	}
	for _, endpoint := range []string{"/print/analyze", "print/analyze/", "print//analyze", "print/../analyze", "./print", "print/.", "print/%2fanalyze", "print/%252fanalyze", "https://evil/print", "print\\analyze", "print/analyze?q=1", "print/analyze#x"} {
		options, _ := json.Marshal(map[string]string{"endpoint": endpoint, "api_version": "v1"})
		if _, _, err := wireRoute(generation.Offering{ProviderOptions: options}); err == nil {
			t.Errorf("accepted unsafe endpoint %q", endpoint)
		}
	}
}
func TestPrintReportClaimIsNormalizedBoundedAndNotRaw(t *testing.T) {
	offering := reportOffering("analysis")
	if err := ValidateOffering(offering); err != nil {
		t.Fatalf("report-only Offering: %v", err)
	}
	var response taskResponse
	if err := json.Unmarshal([]byte(`{"status":"SUCCEEDED","id":"private-remote","signed_url":"https://private.example/SECRET","printability":`+analysisWire+`}`), &response); err != nil {
		t.Fatal(err)
	}
	claims, err := response.claims("attempt", offering)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claims=%#v err=%v", claims, err)
	}
	claim := claims[0]
	if claim.Role != "report" || claim.Variant != "printability.v1.json" || claim.MediaType != reportMIME || len(claim.Inline) == 0 || claim.Locator != "" || len(claim.Metadata) != 0 {
		t.Fatalf("claim=%#v", claim)
	}
	for _, secret := range []string{"SECRET", "private-remote", "private.example", "signed_url"} {
		if strings.Contains(string(claim.Inline), secret) {
			t.Fatalf("report leaked %q", secret)
		}
	}
	var doc map[string]any
	if err := json.Unmarshal(claim.Inline, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["format"] != "art-ai.print-report.v1" || doc["kind"] != "analysis" {
		t.Fatalf("envelope=%s", claim.Inline)
	}
}

func TestPrintReportRepairUsesHonestOptionalDetails(t *testing.T) {
	for name, body := range map[string]string{"absent": `{}`, "null": `{"print_repair_report":null}`, "reported": `{"print_repair_report":{"route":"thin_wall","applied":false,"faces_before":12,"faces_after":12,"thin_area_ratio_before":0.08,"thin_area_ratio_after":0.08}}`} {
		t.Run(name, func(t *testing.T) {
			var response taskResponse
			if err := json.Unmarshal([]byte(body), &response); err != nil {
				t.Fatal(err)
			}
			claims, err := response.claims("attempt", reportOffering("repair"))
			if err != nil || len(claims) != 1 {
				t.Fatalf("claims=%#v err=%v", claims, err)
			}
			raw := string(claims[0].Inline)
			if name == "reported" {
				if !strings.Contains(raw, `"details_status":"reported"`) || !strings.Contains(raw, `"applied":false`) || !strings.Contains(raw, `"faces_before":12`) {
					t.Fatal(raw)
				}
			} else if !strings.Contains(raw, `"details_status":"not_reported"`) || strings.Contains(raw, "faces_before") || strings.Contains(raw, "applied") {
				t.Fatal(raw)
			}
		})
	}
}
func TestPrintReportRejectsMalformedWireAndUnsafeDeclaration(t *testing.T) {
	for name, body := range map[string]string{
		"missing": `{}`, "null": `{"printability":null}`, "wrong type": `{"printability":[]}`,
		"unknown field":    `{"printability":` + strings.TrimSuffix(analysisWire, "}") + `,"secret":"https://SECRET"}}`,
		"duplicate top":    `{"printability":` + analysisWire + `,"printability":` + analysisWire + `}`,
		"duplicate nested": `{"printability":` + strings.Replace(analysisWire, `"status":"error"`, `"status":"error","status":"error"`, 1) + `}`,
		"unknown version":  `{"printability":` + strings.Replace(analysisWire, `"v1"`, `"v2"`, 1) + `}`,
		"bad integer":      `{"printability":` + strings.Replace(analysisWire, `"issue_count":1`, `"issue_count":1.1`, 1) + `}`,
	} {
		t.Run(name, func(t *testing.T) {
			var response taskResponse
			if json.Unmarshal([]byte(body), &response) != nil {
				t.Fatal("fixture malformed")
			}
			claims, err := response.claims("attempt", reportOffering("analysis"))
			if err == nil || len(claims) != 0 || strings.Contains(err.Error(), "SECRET") {
				t.Fatalf("claims=%#v err=%v", claims, err)
			}
		})
	}
	for name, mutate := range map[string]func(*generation.Offering){"oversize": func(o *generation.Offering) { o.Outputs[0].MaxBytes = 65537 }, "no limit": func(o *generation.Offering) { o.Outputs[0].MaxBytes = 0 }, "wrong MIME": func(o *generation.Offering) { o.Outputs[0].MediaTypes = []string{"application/json"} }, "optional": func(o *generation.Offering) { o.Outputs[0].Delivery = "background" }, "wrong kind endpoint": func(o *generation.Offering) {
		o.ProviderOptions = json.RawMessage(`{"endpoint":"remesh","api_version":"v1","result_reports":[{"kind":"analysis","role":"report","variant":"printability.v1.json"}]}`)
	}} {
		t.Run(name, func(t *testing.T) {
			offering := reportOffering("analysis")
			mutate(&offering)
			if ValidateOffering(offering) == nil {
				t.Fatal("unsafe report declaration accepted")
			}
		})
	}
}

func TestPrintReportDeclarationAndWireBudgetsFailClosed(t *testing.T) {
	for _, projection := range []string{`{"kind":"analysis","role":"report","variant":"printability.v1.json","path":"secret"}`, `{"kind":"repair","kind":"analysis","role":"report","variant":"printability.v1.json"}`} {
		offering := reportOffering("analysis")
		offering.ProviderOptions = json.RawMessage(`{"endpoint":"print/analyze","api_version":"v1","result_reports":[` + projection + `]}`)
		if err := ValidateOffering(offering); err == nil {
			t.Fatal("ambiguous report declaration accepted")
		}
	}
	for _, version := range []string{"v1/print", "v1%2fprint", "..", "https://evil"} {
		options, _ := json.Marshal(map[string]string{"endpoint": "print/analyze", "api_version": version})
		if _, _, err := wireRoute(generation.Offering{ProviderOptions: options}); err == nil {
			t.Fatalf("api version %q accepted", version)
		}
	}
	var response taskResponse
	raw := `{"printability":` + analysisWire + `,"ignored":"` + strings.Repeat("x", 65536) + `"}`
	if err := json.Unmarshal([]byte(raw), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.RawJSON) != 0 {
		t.Fatal("large legacy response unnecessarily retained raw copy")
	}
	if claims, err := response.claims("attempt", reportOffering("analysis")); err == nil || len(claims) != 0 {
		t.Fatal("oversized report response accepted")
	}
	offering := reportOffering("analysis")
	offering.Outputs[0].MaxBytes = 8
	if claims, err := func() ([]generation.ArtifactClaim, error) {
		var r taskResponse
		_ = json.Unmarshal([]byte(`{"printability":`+analysisWire+`}`), &r)
		return r.claims("attempt", offering)
	}(); err == nil || len(claims) != 0 {
		t.Fatal("Schema report byte limit ignored")
	}
	repair := reportOffering("repair")
	repair.Outputs = repair.Outputs[:1]
	if ValidateOffering(repair) == nil {
		t.Fatal("repair without required model accepted")
	}
}

// #946: the v2 task object follows the official TaskBase rule "New fields can
// appear at any time, so ignore fields you don't know", so unknown fields
// (including a _version the v2 page does not list) are ignored. Known fields of
// the wrong type and missing required fields still fail closed. The frozen v1
// route keeps its strict decoding.
func reportOfferingV2(kind string) generation.Offering {
	offering := reportOffering(kind)
	var options map[string]any
	_ = json.Unmarshal(offering.ProviderOptions, &options)
	options["api_version"] = "v2"
	options["task_endpoint"] = "tasks"
	if kind == "repair" {
		options["result_assets"] = []map[string]string{{"path": "output.model_urls", "role": "model", "mode": "map"}}
	}
	offering.ProviderOptions, _ = json.Marshal(options)
	return offering
}

func v2ReportClaims(t *testing.T, kind, body string) ([]generation.ArtifactClaim, error) {
	t.Helper()
	offering := reportOfferingV2(kind)
	var options wireOptions
	if err := json.Unmarshal(offering.ProviderOptions, &options); err != nil {
		t.Fatal(err)
	}
	if kind == "analysis" {
		body = strings.Replace(body, `"type":"print-repair"`, `"type":"print-analyze"`, 1)
	}
	var response taskResponse
	if err := json.Unmarshal([]byte(body), &response); err != nil {
		t.Fatal("fixture malformed")
	}
	return response.reportClaims("attempt", offering, options)
}

const analysisWireV2 = `{"status":"error","issue_count":1,"error_count":1,"warning_count":0,"metrics":{"is_watertight":false,"volume":-2.5,"non_manifold_edges":0,"degenerate_faces":0,"holes":0},"intended_print":{"printer_type":"sla","height_mm":90,"wall_thickness_mm":0.8},"evaluated_at":1700000001000}`
const repairWireV2 = `{"route":"thin_wall","applied":false,"faces_before":12,"faces_after":12,"thin_area_ratio_before":0.08,"thin_area_ratio_after":0.08}`

func v2Body(output, intended string) string {
	body := `{"id":"t","type":"print-repair","status":"SUCCEEDED","new_task_field":{"x":1},"output":` + output
	if intended != "" {
		body += `,"intended_print":` + intended
	}
	return body + `}`
}

func TestPrintReportV2IgnoresUnknownFields946(t *testing.T) {
	analysis := map[string]string{
		"plain":               `{"printability":` + analysisWireV2 + `}`,
		"unknown top field":   `{"printability":` + strings.TrimSuffix(analysisWireV2, "}") + `,"new_metric":{"a":[1,2]}},"new_output_field":true}`,
		"unknown nested":      `{"printability":` + strings.Replace(strings.Replace(analysisWireV2, `"holes":0`, `"holes":0,"shells":3`, 1), `"wall_thickness_mm":0.8`, `"wall_thickness_mm":0.8,"unit":"mm"`, 1) + `}`,
		"_version string":     `{"printability":{"_version":"v1",` + strings.TrimPrefix(analysisWireV2, "{") + `}`,
		"_version non-string": `{"printability":{"_version":2,` + strings.TrimPrefix(analysisWireV2, "{") + `}`,
	}
	for name, output := range analysis {
		t.Run("analysis "+name, func(t *testing.T) {
			claims, err := v2ReportClaims(t, "analysis", v2Body(output, ""))
			if err != nil || len(claims) != 1 {
				t.Fatalf("claims=%#v err=%v", claims, err)
			}
			raw := string(claims[0].Inline)
			for _, leaked := range []string{"new_metric", "shells", "unit", "_version", "new_output_field", "new_task_field"} {
				if strings.Contains(raw, leaked) {
					t.Fatalf("unknown field %q reached the normalized report: %s", leaked, raw)
				}
			}
			if !strings.Contains(raw, `"status":"error"`) || !strings.Contains(raw, `"printer_type":"sla"`) {
				t.Fatal(raw)
			}
		})
	}
	for name, body := range map[string]string{
		"unknown report field": v2Body(`{"print_repair_report":`+strings.TrimSuffix(repairWireV2, "}")+`,"new_detail":"x"}}`, `{"printer_type":"fdm","height_mm":50,"wall_thickness_mm":1.2,"new_hint":1}`),
		"unknown output field": v2Body(`{"print_repair_report":`+repairWireV2+`,"model_urls":{"glb":"https://assets.meshy.ai/a.glb"},"new_output":[]}`, ""),
	} {
		t.Run("repair "+name, func(t *testing.T) {
			claims, err := v2ReportClaims(t, "repair", body)
			if err != nil || len(claims) != 1 {
				t.Fatalf("claims=%#v err=%v", claims, err)
			}
			raw := string(claims[0].Inline)
			if !strings.Contains(raw, `"details_status":"reported"`) || strings.Contains(raw, "new_") {
				t.Fatal(raw)
			}
		})
	}
}

func TestPrintReportV2StillRejectsWrongTypesAndMissingFields946(t *testing.T) {
	for name, output := range map[string]string{
		"no output":             `null`,
		"no printability":       `{}`,
		"printability null":     `{"printability":null}`,
		"output wrong type":     `[]`,
		"status wrong type":     `{"printability":` + strings.Replace(analysisWireV2, `"status":"error"`, `"status":3`, 1) + `}`,
		"count wrong type":      `{"printability":` + strings.Replace(analysisWireV2, `"issue_count":1`, `"issue_count":"1"`, 1) + `}`,
		"metric wrong type":     `{"printability":` + strings.Replace(analysisWireV2, `"is_watertight":false`, `"is_watertight":"no"`, 1) + `}`,
		"printer wrong type":    `{"printability":` + strings.Replace(analysisWireV2, `"printer_type":"sla"`, `"printer_type":["sla"]`, 1) + `}`,
		"status missing":        `{"printability":` + strings.Replace(analysisWireV2, `"status":"error",`, ``, 1) + `}`,
		"status unknown value":  `{"printability":` + strings.Replace(analysisWireV2, `"status":"error"`, `"status":"broken"`, 1) + `}`,
		"metrics missing":       `{"printability":` + strings.Replace(analysisWireV2, `"metrics":{"is_watertight":false,"volume":-2.5,"non_manifold_edges":0,"degenerate_faces":0,"holes":0},`, ``, 1) + `}`,
		"metric missing":        `{"printability":` + strings.Replace(analysisWireV2, `"holes":0`, `"shells":0`, 1) + `}`,
		"counts partly missing": `{"printability":` + strings.Replace(analysisWireV2, `"warning_count":0,`, ``, 1) + `}`,
	} {
		t.Run("analysis "+name, func(t *testing.T) {
			if claims, err := v2ReportClaims(t, "analysis", v2Body(output, "")); err == nil || len(claims) != 0 {
				t.Fatalf("claims=%#v err=%v", claims, err)
			}
		})
	}
	for name, body := range map[string]string{
		"faces wrong type":    v2Body(`{"print_repair_report":`+strings.Replace(repairWireV2, `"faces_before":12`, `"faces_before":"12"`, 1)+`}`, ""),
		"applied missing":     v2Body(`{"print_repair_report":`+strings.Replace(repairWireV2, `"applied":false,`, ``, 1)+`}`, ""),
		"route unknown value": v2Body(`{"print_repair_report":`+strings.Replace(repairWireV2, `"thin_wall"`, `"other"`, 1)+`}`, ""),
		"intended wrong type": v2Body(`{"print_repair_report":`+repairWireV2+`}`, `{"printer_type":"fdm","height_mm":"50"}`),
		"intended no printer": v2Body(`{"print_repair_report":`+repairWireV2+`}`, `{"height_mm":50,"new_hint":1}`),
	} {
		t.Run("repair "+name, func(t *testing.T) {
			if claims, err := v2ReportClaims(t, "repair", body); err == nil || len(claims) != 0 {
				t.Fatalf("claims=%#v err=%v", claims, err)
			}
		})
	}
}

func TestPrintReportV1StaysStrict946(t *testing.T) {
	for name, body := range map[string]string{
		"no _version":     `{"printability":` + strings.Replace(analysisWire, `"_version":"v1",`, ``, 1) + `}`,
		"_version number": `{"printability":` + strings.Replace(analysisWire, `"v1"`, `1`, 1) + `}`,
		"_version null":   `{"printability":` + strings.Replace(analysisWire, `"v1"`, `null`, 1) + `}`,
		"unknown nested":  `{"printability":` + strings.Replace(analysisWire, `"holes":0`, `"holes":0,"shells":3`, 1) + `}`,
	} {
		t.Run("analysis "+name, func(t *testing.T) {
			var response taskResponse
			if json.Unmarshal([]byte(body), &response) != nil {
				t.Fatal("fixture malformed")
			}
			if claims, err := response.claims("attempt", reportOffering("analysis")); err == nil || len(claims) != 0 {
				t.Fatalf("claims=%#v err=%v", claims, err)
			}
		})
	}
	for name, body := range map[string]string{
		"unknown report field":   `{"print_repair_report":` + strings.TrimSuffix(repairWireV2, "}") + `,"new_detail":"x"}}`,
		"unknown intended field": `{"intended_print":{"printer_type":"fdm","new_hint":1}}`,
	} {
		t.Run("repair "+name, func(t *testing.T) {
			var response taskResponse
			if json.Unmarshal([]byte(body), &response) != nil {
				t.Fatal("fixture malformed")
			}
			if claims, err := response.claims("attempt", reportOffering("repair")); err == nil || len(claims) != 0 {
				t.Fatalf("claims=%#v err=%v", claims, err)
			}
		})
	}
}

// #1078: on v2 the structural budget (128 fields, depth 8) bounds only the
// report subtrees, not the whole task body; new top-level or output fields and
// nesting the product does not read must not fail a paid task.
func TestPrintReportV2BudgetBoundsOnlyTheReportSubtree1078(t *testing.T) {
	extra := make([]string, 0, 200)
	for i := 0; i < 200; i++ {
		extra = append(extra, fmt.Sprintf(`"future_%d":%d`, i, i))
	}
	wide := strings.Join(extra, ",")
	deep := strings.Repeat(`{"n":`, 20) + `1` + strings.Repeat(`}`, 20)
	body := `{"id":"t","type":"print-repair","status":"SUCCEEDED","future_tree":` + deep + `,` + wide + `,"output":{"printability":` + analysisWireV2 + `,"future_output":` + deep + `}}`
	claims, err := v2ReportClaims(t, "analysis", body)
	if err != nil || len(claims) != 1 {
		t.Fatalf("claims=%#v err=%v", claims, err)
	}
	// Repair: intended_print and print_repair_report are the bounded subtrees.
	repair := `{"id":"t","type":"print-repair","status":"SUCCEEDED","future_tree":` + deep + `,` + wide + `,"output":{"print_repair_report":` + repairWireV2 + `,"future_output":` + deep + `}}`
	if claims, err := v2ReportClaims(t, "repair", repair); err != nil || len(claims) != 1 {
		t.Fatalf("repair claims=%#v err=%v", claims, err)
	}
	// An unread array of thousands of entries counts its elements as fields;
	// within the byte budget it must not fail the paid task either.
	long := strings.TrimSuffix(strings.Repeat("0,", 5000), ",")
	if claims, err := v2ReportClaims(t, "analysis", `{"id":"t","status":"SUCCEEDED","future_list":[`+long+`],"output":{"printability":`+analysisWireV2+`}}`); err != nil || len(claims) != 1 {
		t.Fatalf("long unread array: claims=%#v err=%v", claims, err)
	}

	// The report subtree itself stays bounded.
	overDeep := strings.Replace(analysisWireV2, `"holes":0`, `"holes":0,"future":`+deep, 1)
	if claims, err := v2ReportClaims(t, "analysis", `{"id":"t","status":"SUCCEEDED","output":{"printability":`+overDeep+`}}`); err == nil || len(claims) != 0 {
		t.Fatalf("over-deep report subtree accepted: %#v", claims)
	}
	overWide := strings.Replace(analysisWireV2, `"holes":0`, `"holes":0,`+wide, 1)
	if claims, err := v2ReportClaims(t, "analysis", `{"id":"t","status":"SUCCEEDED","output":{"printability":`+overWide+`}}`); err == nil || len(claims) != 0 {
		t.Fatalf("over-wide report subtree accepted: %#v", claims)
	}
	overIntended := `{"id":"t","status":"SUCCEEDED","intended_print":{"printer_type":"fdm","future":` + deep + `},"output":{"print_repair_report":` + repairWireV2 + `}}`
	if claims, err := v2ReportClaims(t, "repair", overIntended); err == nil || len(claims) != 0 {
		t.Fatalf("over-deep intended_print accepted: %#v", claims)
	}

	// Ambiguity and the byte budget are not relaxed.
	dup := `{"id":"t","status":"SUCCEEDED","output":{"printability":` + analysisWireV2 + `},"output":{"printability":` + analysisWireV2 + `}}`
	if claims, err := v2ReportClaims(t, "analysis", dup); err == nil || len(claims) != 0 {
		t.Fatalf("duplicate output accepted: %#v", claims)
	}
	huge := `{"id":"t","status":"SUCCEEDED","future":"` + strings.Repeat("x", 70000) + `","output":{"printability":` + analysisWireV2 + `}}`
	if claims, err := v2ReportClaims(t, "analysis", huge); err == nil || len(claims) != 0 {
		t.Fatalf("oversized task body accepted: %#v", claims)
	}
}

// #1078: dimensions_mm [1,null,3] used to decode as [1,0,3] and pass. A null
// element is a missing required value and fails closed on v1 and v2.
func TestPrintReportRejectsNullDimensionElement1078(t *testing.T) {
	v2 := v2Body(`{"print_repair_report":`+repairWireV2+`}`, `{"printer_type":"fdm","dimensions_mm":[1,null,3]}`)
	if claims, err := v2ReportClaims(t, "repair", v2); err == nil || len(claims) != 0 {
		t.Fatalf("v2 claims=%#v err=%v", claims, err)
	}
	ok := v2Body(`{"print_repair_report":`+repairWireV2+`}`, `{"printer_type":"fdm","dimensions_mm":[1,2,3]}`)
	if claims, err := v2ReportClaims(t, "repair", ok); err != nil || len(claims) != 1 || !strings.Contains(string(claims[0].Inline), `"dimensions_mm":[1,2,3]`) {
		t.Fatalf("v2 valid dimensions: claims=%#v err=%v", claims, err)
	}
	var response taskResponse
	if json.Unmarshal([]byte(`{"intended_print":{"printer_type":"fdm","dimensions_mm":[1,null,3]}}`), &response) != nil {
		t.Fatal("fixture malformed")
	}
	if claims, err := response.claims("attempt", reportOffering("repair")); err == nil || len(claims) != 0 {
		t.Fatalf("v1 claims=%#v err=%v", claims, err)
	}
}
