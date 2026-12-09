package core

import (
	"encoding/json"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// The v2 Print creates: Analyze Printability, Repair Printability and Multi-Color
// Print (OpenAPI v2 document https://docs.meshy.ai/api/v2/openapi.yaml, schemas
// PrintAnalyzeRequest, PrintRepairRequest, PrintMultiColorRequest,
// PrintAnalyzeOutput, PrintRepairOutput, ModelOnlyOutput, PrintIntendedPrint, and
// the pages https://docs.meshy.ai/api/v2/{analyze-printability,
// repair-printability,multi-color-print}, read 2026-12-09, #946). Nothing here was
// observed from the real service (constructed): no real v2 request of the three was
// run, so every rule is the document's text and every refusal text is ours; the
// refusals carry the v2 error body {type, code, message, doc_url} with documented
// codes.
//
// What changed from the v1 pages the v1 fake serves (and whose real samples the
// v2 poll bodies are templated from):
//
//   - one task route: the task is read on /tasks/{id}; the analysis is under
//     output.printability and has no _version key (the v1 body carried it at the
//     top level), the repair report is output.print_repair_report, the 3MF of the
//     multi-color print is output.model_urls.3mf;
//   - Repair Printability answers intended_print on the task object itself (not in
//     output), from the create response on and in every status;
//   - the printer (printer_type fdm, sla or full_color; wall 1.0, 0.8 or 2.0 mm)
//     and the print size (intended_print_height_mm or
//     intended_print_longest_side_mm, 1 to 1000, not both) are always judged, by
//     default for an FDM print 150 mm tall, and echoed as intended_print.
//
// Not modelled: the size limits of the files (400 MB from a URL, 100 MB as a data
// URI, 10,000,000 faces over 100 MB, binary FBX, Draco), the colour check of
// Multi-Color Print (the model file is not read, so a model without a base color
// is never a 400 or a model_missing_texture failure), the bas-relief 403, the
// cached analysis (a create answering SUCCEEDED at once), the "Remesh of an
// uploaded file" refusal of Analyze, whether a v1 task is an accepted
// input_task_id, the thin_wall route of a repair (the fake always answers the
// topology route), and the model_urls key of a repair of a non-GLB model_url
// (always glb).

var printV2Fields = map[string][]string{
	"print-analyze": {
		"input_task_id", "model_url", "printer_type", "intended_print_height_mm", "intended_print_longest_side_mm",
	},
	"print-repair": {
		"input_task_id", "model_url", "printer_type", "intended_print_height_mm", "intended_print_longest_side_mm",
		"thumbnail_resolution",
	},
	"print-multi-color": {
		"input_task_id", "model_url", "max_colors", "style", "max_depth", "printer_brand",
	},
}

func init() {
	for endpoint, name := range map[string]string{
		"print-analyze": "Analyze Printability", "print-repair": "Repair Printability", "print-multi-color": "Multi-Color Print",
	} {
		processingV2Fields[endpoint] = printV2Fields[endpoint]
		processingV2Names[endpoint] = name
	}
}

var (
	printV2Printers = []string{"fdm", "sla", "full_color"}
	// printV2Walls is the thinnest wall that prints on each printer type, in mm.
	printV2Walls  = map[string]float64{"fdm": 1.0, "sla": 0.8, "full_color": 2.0}
	printV2Styles = []string{"realistic", "cartoon"}
	printV2Brands = []string{"bambu", "anycubic", "creality", "flashforge", "snapmaker", "elegoo", "prusa", "qidi", "ankermake"}
	// PrintAnalyzeV2Sources are the task types an Analyze Printability input_task_id
	// may name: Text to 3D (all three of its types: text-to-3d-preview,
	// text-to-3d-refine and the one-call text-to-3d), Image to 3D, Multi-Image to
	// 3D, Retexture and the Remesh of those, and a Repair Printability task. A task
	// with no Meshy model behind it (Convert, Resize, Multi-Color Print) answers 404
	// "Printability not available for this model"; the page lists no other type, so
	// UV Unwrap and the rest are refused the same way (constructed).
	PrintAnalyzeV2Sources = []string{"text-to-3d-preview", "text-to-3d-refine", "text-to-3d", "image-to-3d", "multi-image-to-3d", "retexture", "remesh", "print-repair"}
)

// PrintAnalyzeV2CodedError, PrintRepairV2CodedError and
// PrintMultiColorV2CodedError are the create validations of the three v2 print
// routes: the code and text of a refusal, or "" for a valid request.
func PrintAnalyzeV2CodedError(request map[string]any) (string, string) {
	if code, message := processingV2Common(request, "print-analyze"); code != "" {
		return code, message
	}
	// "any other data URI returns 400": only the GLB and glTF media types.
	if uri, _ := request["model_url"].(string); strings.HasPrefix(uri, "data:") {
		header, _, _ := strings.Cut(uri, ",")
		switch strings.TrimPrefix(strings.TrimSuffix(header, ";base64"), "data:") {
		case "model/gltf-binary", "model/gltf+json":
		default:
			return "parameter_invalid_value", "a model_url data URI must be data:model/gltf-binary;base64,... or data:model/gltf+json;base64,..."
		}
	}
	return printV2Target(request, []string{".glb", ".stl", ".obj", ".fbx", ".gltf"})
}

func PrintRepairV2CodedError(request map[string]any) (string, string) {
	if code, message := processingV2Common(request, "print-repair"); code != "" {
		return code, message
	}
	if message := processingV2PreviewError(request); message != "" {
		return "parameter_invalid_value", message
	}
	return printV2Target(request, []string{".glb", ".stl", ".obj", ".fbx", ".gltf"})
}

func PrintMultiColorV2CodedError(request map[string]any) (string, string) {
	if code, message := processingV2Common(request, "print-multi-color"); code != "" {
		return code, message
	}
	if code, message := printV2ModelURLExtension(request, []string{".glb", ".fbx"}); code != "" {
		return code, message
	}
	// PrintMultiColorRequest.model_url: "a base64 data URI of a GLB file
	// (data:model/gltf-binary;base64,...)"; a glTF data URI is not a GLB. The
	// octet-stream form stays accepted with the other processing routes (gap
	// meshy-openapi-v2/processing-model-data-uri).
	if uri, _ := request["model_url"].(string); strings.HasPrefix(uri, "data:") {
		header, _, _ := strings.Cut(uri, ",")
		if strings.TrimPrefix(strings.TrimSuffix(header, ";base64"), "data:") == "model/gltf+json" {
			return "parameter_invalid_value", "a model_url data URI must hold a GLB file (data:model/gltf-binary;base64,...)"
		}
	}
	// max_colors 1 to 16 (omit it for the default 4); max_depth 3 to 6, where 0
	// is the same as leaving it out.
	if value, present := request["max_colors"]; present {
		count, ok := integerOf(value)
		if !ok {
			return "parameter_invalid_type", "max_colors must be an integer"
		}
		if count < 1 || count > 16 {
			return "parameter_out_of_range", "max_colors must be between 1 and 16"
		}
	}
	if value, present := request["max_depth"]; present {
		depth, ok := integerOf(value)
		if !ok {
			return "parameter_invalid_type", "max_depth must be an integer"
		}
		if depth != 0 && (depth < 3 || depth > 6) {
			return "parameter_out_of_range", "max_depth must be between 3 and 6"
		}
	}
	if message := enumError(request, "style", printV2Styles); message != "" {
		return "parameter_invalid_value", message
	}
	if message := enumError(request, "printer_brand", printV2Brands); message != "" {
		return "parameter_invalid_value", message
	}
	return "", ""
}

// PrintRepairV2SourceError judges the input_task_id of a Repair Printability
// create (PrintRepairRequest.input_task_id and the repair-printability page,
// read 2026-12-09): the task must have a GLB model, and an Analyze Printability
// task counts only when it analyzed a task or a .glb or .obj file. A task without
// a GLB answers 400; the fake knows two such kinds, a Multi-Color Print (a 3MF
// only) and an analysis of another file format. The code is constructed (the
// page gives the 400 and no code).
func PrintRepairV2SourceError(_ map[string]any, field string, source SourceTask) (string, string) {
	if field != "input_task_id" {
		return "", ""
	}
	switch source.Type {
	case "print-multi-color":
		return "input_task_unsupported", "the input task has no GLB model to repair"
	case "print-analyze":
		modelURL, _ := source.Request["model_url"].(string)
		if strings.TrimSpace(modelURL) == "" || printV2IsGLB(source.Request) {
			return "", ""
		}
		if !strings.HasPrefix(modelURL, "data:") {
			if parsed, err := url.Parse(modelURL); err == nil && strings.EqualFold(pathExt(parsed.Path), ".obj") {
				return "", ""
			}
		}
		return "input_task_unsupported", "an Analyze Printability task can be repaired only when it analyzed a task or a .glb or .obj file"
	}
	return "", ""
}

// printV2Target checks what Analyze and Repair share: the model_url extension,
// printer_type, and the print size.
func printV2Target(request map[string]any, extensions []string) (string, string) {
	if code, message := printV2ModelURLExtension(request, extensions); code != "" {
		return code, message
	}
	if value, present := request["printer_type"]; present {
		if text, ok := value.(string); !ok || !slices.Contains(printV2Printers, text) {
			return "parameter_invalid_value", "unknown printer type " + strconv.Quote(strings.TrimSpace(stringOf(request, "printer_type")))
		}
	}
	sizes := 0
	for _, field := range []string{"intended_print_height_mm", "intended_print_longest_side_mm"} {
		value, present := request[field]
		if !present || value == nil {
			continue
		}
		number, isNumber := value.(json.Number)
		size, err := number.Float64()
		if !isNumber || err != nil {
			return "parameter_invalid_type", field + " must be a number or null"
		}
		if size < 1 || size > 1000 {
			return "parameter_out_of_range", field + " must be between 1 and 1000"
		}
		sizes++
	}
	if sizes > 1 {
		return "parameters_conflict", "send intended_print_height_mm or intended_print_longest_side_mm, not both"
	}
	// Only a GLB has a known up direction.
	if height, _ := printV2Number(request, "intended_print_height_mm"); height != nil && !printV2IsGLB(request) {
		return "parameter_invalid_value", "intended_print_height_mm needs a GLB model; use intended_print_longest_side_mm for another format"
	}
	return "", ""
}

// printV2ModelURLExtension judges the path of a model_url URL ("a public URL whose
// path ends in ..."); a data URI is judged by its media type elsewhere.
func printV2ModelURLExtension(request map[string]any, extensions []string) (string, string) {
	modelURL, _ := request["model_url"].(string)
	if strings.TrimSpace(modelURL) == "" || strings.HasPrefix(modelURL, "data:") {
		return "", ""
	}
	parsed, err := url.Parse(modelURL)
	if err != nil || !slices.Contains(extensions, strings.ToLower(pathExt(parsed.Path))) {
		return "parameter_invalid_value", "model_url must be a file whose path ends in " + strings.Join(extensions, ", ")
	}
	return "", ""
}

func pathExt(path string) string {
	if index := strings.LastIndex(path, "."); index >= 0 && !strings.Contains(path[index:], "/") {
		return path[index:]
	}
	return ""
}

// printV2IsGLB reports whether the model is known to be a GLB: any input_task_id,
// a .glb URL, or a GLB data URI.
func printV2IsGLB(request map[string]any) bool {
	modelURL, _ := request["model_url"].(string)
	switch {
	case strings.TrimSpace(modelURL) == "":
		return true
	case strings.HasPrefix(modelURL, "data:"):
		header, _, _ := strings.Cut(modelURL, ",")
		return !strings.HasPrefix(header, "data:model/gltf+json")
	}
	parsed, err := url.Parse(modelURL)
	return err == nil && strings.EqualFold(pathExt(parsed.Path), ".glb")
}

func printV2Number(request map[string]any, field string) (*float64, bool) {
	number, ok := request[field].(json.Number)
	if !ok {
		return nil, false
	}
	value, err := number.Float64()
	if err != nil {
		return nil, false
	}
	return &value, true
}

// printSampleDimensions is the [width, depth, height] of the model of the
// committed v1 print-analyze sample at the default 150 mm height; a measured
// model of the fake keeps these proportions at any print size.
var printSampleDimensions = []float64{145.5844494233655, 31.269502044812548, 150}

// PrintIntendedPrintV2 is the intended_print object of a print task: the printer
// the request named (fdm by default) with its wall, and the print size (150 mm
// tall by default for a task or a GLB, 150 mm on the longest side for another
// format). Every key is always present, null where the value is not known yet:
// until the model has been measured (measured false) a print sized by height has
// no longest side, and only a GLB has dimensions_mm.
func PrintIntendedPrintV2(request map[string]any, measured bool) map[string]any {
	printer := stringOf(request, "printer_type")
	if printer == "" {
		printer = "fdm"
	}
	out := map[string]any{
		"printer_type": printer, "height_mm": nil, "longest_side_mm": nil,
		"wall_thickness_mm": printV2Walls[printer], "dimensions_mm": nil,
	}
	height, _ := printV2Number(request, "intended_print_height_mm")
	longest, _ := printV2Number(request, "intended_print_longest_side_mm")
	glb := printV2IsGLB(request)
	if height == nil && longest == nil {
		if glb {
			size := 150.0
			height = &size
		} else {
			size := 150.0
			longest = &size
		}
	}
	if height != nil {
		out["height_mm"] = math.Round(*height)
	}
	if !glb {
		// No up direction, so no dimensions; the longest side is the request's.
		if longest == nil {
			size := 150.0
			longest = &size
		}
		out["longest_side_mm"] = math.Round(*longest)
		return out
	}
	var scale float64
	if height != nil {
		scale = math.Round(*height) / printSampleDimensions[2]
	} else {
		scale = math.Round(*longest) / slices.Max(printSampleDimensions)
	}
	if longest != nil {
		out["longest_side_mm"] = math.Round(*longest)
	}
	if measured {
		dimensions := make([]any, len(printSampleDimensions))
		largest := 0.0
		for index, value := range printSampleDimensions {
			dimensions[index] = value * scale
			largest = math.Max(largest, value*scale)
		}
		out["dimensions_mm"] = dimensions
		if longest == nil {
			out["longest_side_mm"] = largest
		}
	}
	return out
}

// PatchPrintAnalyzeV2 follows the request in the analysis of a succeeded task: the
// verdict and metrics are the real v1 sample's (templated), intended_print follows
// the printer and the size the request named. The v1 body's _version key does not
// exist in v2.
func PatchPrintAnalyzeV2(body, request map[string]any) {
	if report, ok := body["printability"].(map[string]any); ok {
		delete(report, "_version")
		report["intended_print"] = PrintIntendedPrintV2(request, true)
	}
}

// PatchPrintRepairV2 adds the report of a succeeded repair: the topology route
// (only the geometry was repaired, the thin-wall share measured before and after,
// taken from the real v1 analysis sample's 0.1 %, below the 5 % that triggers the
// wall rebuild).
func PatchPrintRepairV2(body, _ map[string]any) {
	body["print_repair_report"] = map[string]any{
		"route": "topology", "thin_area_ratio_before": 0.0010094000734177117, "thin_area_ratio_after": 0.0010094000734177117,
	}
}

// PrintRepairV2TaskFields is the top-level intended_print of a repair task, present
// from the create response on and in every status; the model is measured once the
// task has finished.
func PrintRepairV2TaskFields(request map[string]any, status string) map[string]any {
	return map[string]any{"intended_print": PrintIntendedPrintV2(request, status == StatusSucceeded)}
}
