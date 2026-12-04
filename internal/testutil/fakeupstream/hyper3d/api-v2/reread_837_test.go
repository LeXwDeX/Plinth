package hyper3dapiv2

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
)

// #837: the 2026-12-04 re-read of the Rodin pages (rodin-gen2-5, bang,
// generate-texture, check-status, download-results, quick-start). Every rule
// tested here is constructed from those pages: no real request backs it, and
// the register says so (hyper3d-api-v2/gen25-enum-rules and the entries it sits
// beside).

// repeatedForm builds a multipart body whose text parts may repeat a name, in the
// order given, plus empty files under the names listed in files.
func repeatedForm(parts [][2]string, files ...string) testkit.Body {
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	for _, part := range parts {
		_ = writer.WriteField(part[0], part[1])
	}
	for _, name := range files {
		file, _ := writer.CreateFormFile(name, name+".bin")
		_, _ = file.Write(bytes.Repeat([]byte("m"), 2*tinyModelBytes))
	}
	_ = writer.Close()
	return testkit.Body{ContentType: writer.FormDataContentType(), Data: buffer.Bytes()}
}

func rodinFields(extra map[string]string) map[string]string {
	fields := map[string]string{"tier": "Gen-2.5-Medium", "prompt": "a robot"}
	for name, value := range extra {
		fields[name] = value
	}
	return fields
}

// invalidRequest runs a form against a route and fails unless it is refused with
// INVALID_REQUEST whose message mentions want (or accepted when want is empty).
func expectOutcome(t *testing.T, f *testkit.Fixture, route string, body testkit.Body, want string) {
	t.Helper()
	status, _, response := f.Do("POST", Prefix+route, key, body)
	if status != http.StatusCreated {
		t.Fatalf("POST %s = %d %v", route, status, response)
	}
	message, _ := response["message"].(string)
	if want == "" {
		if response["error"] != nil || response["uuid"] == nil {
			t.Fatalf("POST %s refused: %v", route, response)
		}
		return
	}
	if response["error"] != "INVALID_REQUEST" || !strings.Contains(message, want) {
		t.Fatalf("POST %s = %v, want INVALID_REQUEST mentioning %q", route, response, want)
	}
	if response["uuid"] != nil {
		t.Fatalf("a refused request must not create a task: %v", response)
	}
}

func TestGen25TierAndEnumRulesOfTheOfficialPages(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	for _, tier := range generationTiers {
		t.Run("tier "+tier, func(t *testing.T) {
			expectOutcome(t, f, "/rodin", form(rodinFields(map[string]string{"tier": tier})), "")
		})
	}
	for name, tc := range map[string]struct {
		extra map[string]string
		want  string
	}{
		"an unknown tier":                    {map[string]string{"tier": "Gen-3"}, "tier must be one of"},
		"a Gen-2.5 tier in the wrong case":   {map[string]string{"tier": "gen-2.5-medium"}, "tier must be one of"},
		"usd as an output format":            {map[string]string{"geometry_file_format": "usd"}, "geometry_file_format must be one of"},
		"gltf as an output format":           {map[string]string{"geometry_file_format": "gltf"}, "geometry_file_format must be one of"},
		"an unknown material":                {map[string]string{"material": "Plaster"}, "material must be one of"},
		"a material in the wrong case":       {map[string]string{"material": "pbr"}, "material must be one of"},
		"an unknown instruct mode":           {map[string]string{"geometry_instruct_mode": "strict"}, "geometry_instruct_mode must be one of"},
		"an unknown symmetry":                {map[string]string{"is_symmetric": "true"}, "is_symmetric must be one of"},
		"a detail level below the range":     {map[string]string{"detail_level": "0"}, "detail_level must be an integer between 1 and 3"},
		"a detail level above the range":     {map[string]string{"detail_level": "4"}, "detail_level must be an integer between 1 and 3"},
		"a detail level that is not a whole": {map[string]string{"detail_level": "1.5"}, "detail_level must be an integer between 1 and 3"},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			expectOutcome(t, f, "/rodin", form(rodinFields(tc.extra)), tc.want)
		})
	}
	for name, extra := range map[string]map[string]string{
		"every output format glb": {"geometry_file_format": "glb"},
		"usdz":                    {"geometry_file_format": "usdz"},
		"fbx":                     {"geometry_file_format": "fbx"},
		"obj":                     {"geometry_file_format": "obj"},
		"stl":                     {"geometry_file_format": "stl"},
		"material None":           {"material": "None"},
		"material Hybrid":         {"material": "Hybrid"},
		"faithful geometry":       {"geometry_instruct_mode": "faithful"},
		"creative geometry":       {"geometry_instruct_mode": "creative"},
		"balanced symmetry":       {"is_symmetric": "balanced"},
		"every detail level (1)":  {"detail_level": "1"},
		"every detail level (3)":  {"detail_level": "3"},
		"the Gen-2 tier":          {"tier": "Gen-2"},
		"the soft switch":         {"soft": "true"},
	} {
		t.Run("accepts "+name, func(t *testing.T) {
			expectOutcome(t, f, "/rodin", form(rodinFields(extra)), "")
		})
	}
}

// bbox_condition is exactly three integers of 1 to 2048; addons only lists
// HighPack. The page does not document the multipart encoding, so a repeated
// part, name[] and one JSON array string are all read (formList).
func TestGen25ArrayFieldRulesOfTheOfficialPages(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	base := [][2]string{{"tier", "Gen-2.5-Medium"}, {"prompt", "a robot"}}
	with := func(extra ...[2]string) testkit.Body {
		return repeatedForm(append(append([][2]string{}, base...), extra...))
	}
	three := func(name string, a, b, c string) [][2]string {
		return [][2]string{{name, a}, {name, b}, {name, c}}
	}

	for name, parts := range map[string][][2]string{
		"repeated parts":  three("bbox_condition", "100", "200", "300"),
		"name[] parts":    three("bbox_condition[]", "100", "200", "300"),
		"a JSON array":    {{"bbox_condition", "[100, 200, 300]"}},
		"the lowest edge": three("bbox_condition", "1", "1", "1"),
		"the top edge":    three("bbox_condition", "2048", "2048", "2048"),
	} {
		t.Run("accepts bbox_condition as "+name, func(t *testing.T) {
			expectOutcome(t, f, "/rodin", with(parts...), "")
		})
	}
	for name, tc := range map[string]struct {
		parts [][2]string
		want  string
	}{
		"two edges":           {[][2]string{{"bbox_condition", "100"}, {"bbox_condition", "200"}}, "bbox_condition must contain exactly three integers"},
		"four edges":          {append(three("bbox_condition", "1", "2", "3"), [2]string{"bbox_condition", "4"}), "bbox_condition must contain exactly three integers"},
		"a JSON array of two": {[][2]string{{"bbox_condition", "[100, 200]"}}, "bbox_condition must contain exactly three integers"},
		"an edge of zero":     {three("bbox_condition", "0", "5", "5"), "bbox_condition values must be integers between 1 and 2048"},
		"an edge above 2048":  {three("bbox_condition", "5", "2049", "5"), "bbox_condition values must be integers between 1 and 2048"},
		"a fractional edge":   {three("bbox_condition", "5", "5.5", "5"), "bbox_condition values must be integers between 1 and 2048"},
		"an unknown add-on":   {[][2]string{{"addons", "UltraPack"}}, "addons may only contain HighPack"},
		"an add-on in a list": {[][2]string{{"addons", `["HighPack", "Other"]`}}, "addons may only contain HighPack"},
	} {
		t.Run("refuses "+name, func(t *testing.T) {
			expectOutcome(t, f, "/rodin", with(tc.parts...), tc.want)
		})
	}
	for name, parts := range map[string][][2]string{
		"HighPack":           {{"addons", "HighPack"}},
		"HighPack in a list": {{"addons", `["HighPack"]`}},
		"addons[] HighPack":  {{"addons[]", "HighPack"}},
	} {
		t.Run("accepts addons as "+name, func(t *testing.T) {
			expectOutcome(t, f, "/rodin", with(parts...), "")
		})
	}
}

// The output formats of Bang and Texture are glb, usdz, fbx, obj and stl on both
// pages; usd, usda and usdc are model input formats of Bang (the fake took them for
// outputs until #837).
func TestBangAndTextureOutputFormatsAreTheFiveOfTheOfficialPages(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	for _, format := range []string{"glb", "usdz", "fbx", "obj", "stl"} {
		expectOutcome(t, f, "/bang", form(map[string]string{"material": "None", "geometry_file_format": format}, "model"), "")
		expectOutcome(t, f, "/rodin_texture_only", form(map[string]string{"material": "PBR", "geometry_file_format": format}, "model", "images"), "")
	}
	for _, format := range []string{"usd", "usda", "usdc", "gltf"} {
		expectOutcome(t, f, "/bang", form(map[string]string{"material": "None", "geometry_file_format": format}, "model"), "geometry_file_format must be one of glb, usdz, fbx, obj, stl")
		expectOutcome(t, f, "/rodin_texture_only", form(map[string]string{"material": "PBR", "geometry_file_format": format}, "model", "images"), "geometry_file_format must be one of glb, usdz, fbx, obj, stl")
	}
}

// The Bang page lists the image as "required ... using model when using
// instruction", also when material is None, and the changelog's instruction
// parameter is for the model mode.
func TestBangInstructionWithAModelNeedsAnImage(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	instruction := map[string]string{"material": "None", "instruction": "Separate the main structural parts"}
	expectOutcome(t, f, "/bang", form(instruction, "model"), "A reference image is required when instruction is used")
	expectOutcome(t, f, "/bang", form(instruction, "model", "image"), "")
	// An empty or blank instruction does not enable the mode ("Non-empty value will
	// enable the instruction mode").
	expectOutcome(t, f, "/bang", form(map[string]string{"material": "None", "instruction": "  "}, "model"), "")
	// Without an instruction a model with material None still needs no image.
	expectOutcome(t, f, "/bang", form(map[string]string{"material": "None"}, "model"), "")
}

// The Generate Texture page's matrix: the base color edge follows texture_mode,
// resolution and uhd_texture; hd_texture is independent of the pack resolution.
func TestTextureResolutionMatrixOfTheOfficialPage(t *testing.T) {
	for name, tc := range map[string]struct {
		fields map[string]string
		want   [3]int
	}{
		"high Basic":                           {map[string]string{"texture_mode": "high", "resolution": "Basic"}, [3]int{2048, 2048, 2048}},
		"high Basic with uhd_texture":          {map[string]string{"texture_mode": "high", "resolution": "Basic", "uhd_texture": "true"}, [3]int{4096, 4096, 4096}},
		"high High":                            {map[string]string{"texture_mode": "high", "resolution": "High"}, [3]int{4096, 4096, 4096}},
		"low High with uhd_texture":            {map[string]string{"texture_mode": "low", "resolution": "High", "uhd_texture": "true"}, [3]int{8192, 4096, 4096}},
		"extreme-high Basic":                   {map[string]string{"texture_mode": "extreme-high", "resolution": "Basic"}, [3]int{6144, 2048, 2048}},
		"extreme-high Basic with uhd_texture":  {map[string]string{"texture_mode": "extreme-high", "resolution": "Basic", "uhd_texture": "true"}, [3]int{6144, 2048, 2048}},
		"extreme-high High":                    {map[string]string{"texture_mode": "extreme-high", "resolution": "High"}, [3]int{12288, 4096, 4096}},
		"extreme-high High with uhd_texture":   {map[string]string{"texture_mode": "extreme-high", "resolution": "High", "uhd_texture": "true"}, [3]int{12288, 4096, 4096}},
		"hd_texture does not change the pack":  {map[string]string{"texture_mode": "high", "resolution": "Basic", "hd_texture": "true"}, [3]int{2048, 2048, 2048}},
		"hd_texture does not lift High to 8K":  {map[string]string{"texture_mode": "high", "resolution": "High", "hd_texture": "true"}, [3]int{4096, 4096, 4096}},
		"an omitted texture_mode is high (2K)": {map[string]string{"resolution": "Basic"}, [3]int{2048, 2048, 2048}},
	} {
		t.Run(name, func(t *testing.T) {
			file, err := TextureModel(tc.fields)
			if err != nil {
				t.Fatal(err)
			}
			if edges := slotEdgesOf(readModel(t, file.Data)); edges != tc.want {
				t.Fatalf("slot edges = %v, want %v", edges, tc.want)
			}
		})
	}
}

// The two identifiers (Quick Start, Check Status, Download Results and Errors
// pages): /status takes jobs.subscription_key and /download the top-level uuid;
// swapping them is NO_SUCH_TASK, and neither the first entry of jobs.uuids is
// accepted by either.
func TestStatusAndDownloadTakeTheirOwnIdentifiersOnly(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	s := submit(t, f, "/rodin", textForm())
	_, _, receipt := f.Do("POST", Prefix+"/rodin", key, textForm())
	jobUUIDs, _ := testkit.Field(t, receipt, "jobs", "uuids").([]any)
	if len(jobUUIDs) == 0 {
		t.Fatalf("the receipt lists no job uuid: %v", receipt)
	}
	jobUUID := jobUUIDs[0].(string)
	poll(t, f, s)

	noSuchTask := func(path, field, value string) {
		t.Helper()
		status, _, body := f.Do("POST", Prefix+path, key, map[string]any{field: value})
		if status != http.StatusCreated || body["error"] != "NO_SUCH_TASK" || len(body) != 1 {
			t.Errorf("%s with %s=%q = %d %v, want only NO_SUCH_TASK", path, field, value, status, body)
		}
	}
	noSuchTask("/status", "subscription_key", s.uuid)
	noSuchTask("/status", "subscription_key", jobUUID)
	noSuchTask("/download", "task_uuid", s.key)
	noSuchTask("/download", "task_uuid", jobUUID)

	if list := download(t, f, s); len(list) == 0 {
		t.Fatalf("the uuid of a finished task lists no file")
	}
	status, _, body := f.Do("POST", Prefix+"/status", key, map[string]any{"subscription_key": s.key})
	if status != http.StatusCreated || body["error"] != nil || body["jobs"] == nil {
		t.Fatalf("the subscription key is not accepted by /status: %d %v", status, body)
	}
}

// Drift: the new refusals have the shape of the committed rejection of the same
// route (error and message; no uuid, jobs or consumed), the only rejection body
// the samples hold, so a new rule cannot invent a field.
func TestDriftNewRefusalsKeepTheCommittedRejectionShape(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	_, _, reference := f.Raw("POST", Prefix+"/rodin", key, form(map[string]string{"tier": "Gen-2.5-Medium"}))
	want, err := fakeupstream.ShapeOf(reference)
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]testkit.Body{
		"tier":     form(rodinFields(map[string]string{"tier": "Gen-3"})),
		"format":   form(rodinFields(map[string]string{"geometry_file_format": "usd"})),
		"material": form(rodinFields(map[string]string{"material": "Plaster"})),
		"bbox":     repeatedForm([][2]string{{"prompt", "p"}, {"tier", "Gen-2.5-Low"}, {"bbox_condition", "1"}}),
		"detail":   form(rodinFields(map[string]string{"detail_level": "9"})),
		"instruct": form(rodinFields(map[string]string{"geometry_instruct_mode": "x"})),
		"symmetry": form(rodinFields(map[string]string{"is_symmetric": "x"})),
		"addons":   repeatedForm([][2]string{{"prompt", "p"}, {"tier", "Gen-2.5-Low"}, {"addons", "Other"}}),
	} {
		t.Run(name, func(t *testing.T) {
			status, _, raw := f.Raw("POST", Prefix+"/rodin", key, body)
			if status != http.StatusCreated {
				t.Fatalf("status = %d", status)
			}
			got, err := fakeupstream.ShapeOf(raw)
			if err != nil {
				t.Fatal(err)
			}
			if diff := fakeupstream.DiffShape(want, got); !diff.Empty() {
				t.Fatalf("refusal drifted from the committed rejection: %s", diff)
			}
		})
	}
}
