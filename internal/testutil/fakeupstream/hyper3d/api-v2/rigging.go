package hyper3dapiv2

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// riggingRoute is POST /api/v2/rigging (docsRoot+"rigging", read in full on
// riggingDocs, #838). No real request was made: the submit receipt, the sub-job
// count and the download list are constructed (see riggingSamples), and so is
// every rejection below.
const riggingRoute = "/rigging"

// riggingModelName is the file the constructed download list offers. The page
// gives no output file name ("The page does not specify output file names for
// rigging results"), so this name is a placeholder, not an observation: it is a
// gap in the register (#838), and the adapter must not depend on it beyond
// "one GLB" (see hyper3d.selectRiggingModel).
const riggingModelName = "rigged_model.glb"

var (
	riggingPresetTemplates = []string{"human", "quadruped", "bird", "dragon", "kaiju"}
	riggingBoneTemplates   = append([]string{"auto", "custom"}, riggingPresetTemplates...)
	riggingFormats         = []string{"glb", "fbx", "usdz"}
	riggingSkeletonTypes   = []string{"rodin", "ue5", "unity", "actorcore"}
	// riggingSkinningMethods are the two values the page's examples use; the page
	// does not define the field ("skinning_method ... appears in the examples
	// (core, shell), but the page does not define its values or behavior"), so
	// rejecting any other value is a construction.
	riggingSkinningMethods = []string{"shell", "core"}
)

// riggingNote is the /rigging endpoint note.
const riggingNote = "constructed from " + docsRoot + "rigging (read in full on " + riggingDocs + ", #838); no real request was made. " +
	"Input modes: exactly one of asset_id and model; the page lists \"conflicting input modes\" among the business failures that answer HTTP 201 with error and message (the Bang page says HTTP 400 for the same case; the pages disagree, and the fake follows the Rigging page: HTTP 201 INVALID_REQUEST, the code name is constructed). " +
	"asset_id must be the top-level uuid of a finished Rodin generation: an unknown id is NO_SUCH_TASK, an unfinished one, a Generate Texture, Bang or Rigging result (the page: \"A task created with an uploaded model returns a uuid that cannot be used as asset_id for any later task, including another Rigging task\") is ASSET_NOT_AVAILABLE. " +
	"Value rules: bone_template is case-sensitive (auto, human, quadruped, bird, dragon, kaiju, custom); a preset takes neither hierarchy nor skeleton_description, custom exactly one of them; geometry_file_format is glb, fbx or usdz; export_skeleton_type (case-insensitive rodin, ue5, unity, actorcore) other than rodin needs asset_id and fbx; animation_preset and animation_files are mutually exclusive and in_place is refused with animation_files; skinning_method is accepted as shell or core only (the page does not define it). A rejected value is HTTP 201 INVALID_REQUEST with a message (constructed: the page names no code). " +
	"Price: 0.5 credits per submission, reserved at submission (consumed in the receipt, and held in check_balance), charged when the jobs are Done (a check_balance usage record) and released when the task fails (constructed from the page). " +
	"Not modelled: the \"confirmed\" requirement of the source, unsupported upload formats, insufficient credits, the cancellation of an incompatible engine skeleton, the animation catalog and the stock animation ids, and the real sub-job count (the receipt copies Bang's 4). " +
	"The download list names one file, " + riggingModelName + " (placeholder: the page gives no file name, a gap in the register); a submission may ask for another list with the " + DownloadListHeader + " header (see its doc: names, addresses that cannot be delivered, addresses fixed after some reads; constructed, to exercise Plinth's selection, not an observation); the file served is the fixture GLB with a one-joint skin (what the Offering's fidelity skeleton check reads), not a skeleton Rodin made"

// DownloadListHeader, set on a POST /rigging submission, replaces the download
// list of that task with the JSON array it carries, so a test can ask for the
// list shapes the official page leaves open (a name that says rig beside a plain
// GLB, a duplicate name, several GLBs, an address that cannot be delivered, an
// address that is fixed after some reads) without a second server. Each entry
// is {"name": "x.glb", "url": "..."}: a missing url is the fake's own file
// route for that name; a given url, even "" or " ", is listed as it is;
// "fix_after_reads": n lists the given url for the first n reads of the
// finished list and the fake's own file route from the next one. [] is a
// finished task with an empty list. Without the header the list is the single
// riggingModelName, as before. A header that is not valid answers HTTP 400.
// Constructed: no real Rigging list has been seen (the page gives no file
// names, see riggingModelName), so these shapes test Plinth's selection rules,
// not Rodin.
const DownloadListHeader = "X-Fake-Download-List"

// listedFile is one entry of DownloadListHeader.
type listedFile struct {
	Name          string  `json:"name"`
	URL           *string `json:"url"`
	FixAfterReads int     `json:"fix_after_reads"`
}

// link is the address the entry lists on the given (1-based) read of the
// finished list; sign makes the fake's own file route for the name.
func (f listedFile) link(reads int, sign func(name string) string) string {
	if f.URL == nil || (f.FixAfterReads > 0 && reads > f.FixAfterReads) {
		return sign(f.Name)
	}
	return *f.URL
}

// downloadListOf reads DownloadListHeader: the list (nil when the header is
// absent) or the message of why it is refused.
func downloadListOf(r *http.Request) ([]listedFile, string) {
	raw := r.Header.Get(DownloadListHeader)
	if raw == "" {
		return nil, ""
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(raw)))
	decoder.DisallowUnknownFields()
	var list []listedFile
	if err := decoder.Decode(&list); err != nil || list == nil {
		return nil, DownloadListHeader + " must be a JSON array of {name, url, fix_after_reads}."
	}
	for _, file := range list {
		if strings.TrimSpace(file.Name) == "" || file.FixAfterReads < 0 || (file.FixAfterReads > 0 && file.URL == nil) {
			return nil, DownloadListHeader + " entries need a name, and fix_after_reads needs a url."
		}
	}
	return list, ""
}

// riggingSamples builds the constructed submit receipt and download list of
// /rigging from the Bang sample's shape: the submit body keeps the sampled jobs
// structure with the Rigging page's message, and the download list holds the
// single placeholder file.
func riggingSamples(bangSubmit map[string]any) (submit, download map[string]any) {
	submit = fakeupstream.Clone(bangSubmit)
	submit["message"] = "Submitted."
	download = map[string]any{"list": []any{map[string]any{"name": riggingModelName, "url": "https://example.test/fixture-rigging.glb"}}}
	return submit, download
}

// rejectRigging applies the request rules of the Rigging page and reports whether
// it answered. See riggingNote for the sources of each rule.
func (h *handler) rejectRigging(w http.ResponseWriter, form formData) bool {
	hasAsset, hasModel := form.fields["asset_id"] != "", form.files["model"] > 0
	switch {
	case hasAsset && hasModel:
		h.reject(w, "INVALID_REQUEST", "asset_id and model are mutually exclusive; provide exactly one.")
		return true
	case !hasAsset && !hasModel:
		h.reject(w, "INVALID_REQUEST", "Please upload a model or give an asset id.")
		return true
	}
	if message := validateRiggingForm(form, hasAsset); message != "" {
		h.reject(w, "INVALID_REQUEST", message)
		return true
	}
	if !hasAsset {
		return false
	}
	id := form.fields["asset_id"]
	h.mu.Lock()
	source := h.tasks[id]
	h.mu.Unlock()
	switch {
	case source == nil:
		h.reject(w, "NO_SUCH_TASK", "The referenced task does not exist or has expired.")
		return true
	case source.uploaded:
		h.reject(w, "ASSET_NOT_AVAILABLE", "The task was created from an uploaded model and cannot be used as asset_id.")
		return true
	case source.kind.Path != "/rodin" || !h.finished(source):
		h.reject(w, "ASSET_NOT_AVAILABLE", "")
		return true
	}
	return false
}

// validateRiggingForm returns the message of the first field outside the page's
// value domain, or "". assetMode is whether asset_id (not model) is the input.
func validateRiggingForm(form formData, assetMode bool) string {
	fields := form.fields
	template, hasTemplate := fields["bone_template"]
	if hasTemplate && !slices.Contains(riggingBoneTemplates, template) {
		return "bone_template must be one of " + strings.Join(riggingBoneTemplates, ", ") + "."
	}
	hierarchy, hasHierarchy := fields["hierarchy"]
	description, hasDescription := fields["skeleton_description"]
	switch {
	case template == "custom":
		if hasHierarchy == hasDescription {
			return "bone_template custom requires exactly one of hierarchy and skeleton_description."
		}
		if hasDescription && strings.TrimSpace(description) == "" {
			return "skeleton_description must not be blank."
		}
		if hasHierarchy && !validRiggingHierarchy(hierarchy) {
			return "hierarchy must be a JSON array of 1 to 256 nodes with a unique name and a valid parent."
		}
	case hasHierarchy || hasDescription:
		return "hierarchy and skeleton_description are only valid with bone_template custom."
	}
	if value := fields["geometry_file_format"]; value != "" && !slices.Contains(riggingFormats, value) {
		return "geometry_file_format must be one of " + strings.Join(riggingFormats, ", ") + "."
	}
	if value := fields["skinning_method"]; value != "" && !slices.Contains(riggingSkinningMethods, value) {
		return "skinning_method must be one of " + strings.Join(riggingSkinningMethods, ", ") + "."
	}
	if value := fields["export_skeleton_type"]; value != "" {
		kind := strings.ToLower(value)
		if !slices.Contains(riggingSkeletonTypes, kind) {
			return "export_skeleton_type must be one of " + strings.Join(riggingSkeletonTypes, ", ") + "."
		}
		if kind != "rodin" && (!assetMode || fields["geometry_file_format"] != "fbx") {
			return "export_skeleton_type " + kind + " requires asset_id and geometry_file_format fbx."
		}
	}
	if fields["animation_preset"] != "" && form.files["animation_files"] > 0 {
		return "animation_preset and animation_files are mutually exclusive."
	}
	if value := strings.ToLower(fields["in_place"]); value != "" && value != "true" && value != "false" {
		return "in_place must be a boolean."
	}
	if strings.ToLower(fields["in_place"]) == "true" && form.files["animation_files"] > 0 {
		return "in_place cannot be used with animation_files."
	}
	return ""
}

// validRiggingHierarchy checks the page's hierarchy rules: a JSON array of 1 to
// 256 nodes, each with a non-blank unique name and a parent (a zero-based index,
// or -1 for a root) that is not the node itself and does not close a cycle.
func validRiggingHierarchy(raw string) bool {
	var nodes []struct {
		Name   *string `json:"name"`
		Parent *int    `json:"parent"`
	}
	if json.Unmarshal([]byte(raw), &nodes) != nil || len(nodes) == 0 || len(nodes) > 256 {
		return false
	}
	names := map[string]bool{}
	for index, node := range nodes {
		if node.Name == nil || strings.TrimSpace(*node.Name) == "" || names[*node.Name] ||
			node.Parent == nil || *node.Parent < -1 || *node.Parent >= len(nodes) || *node.Parent == index {
			return false
		}
		names[*node.Name] = true
	}
	for index := range nodes {
		current := index
		for steps := 0; *nodes[current].Parent != -1; steps++ {
			if steps > len(nodes) {
				return false
			}
			current = *nodes[current].Parent
		}
	}
	return true
}

// riggingHeld reports whether a rigging task's 0.5 credits are reserved or
// charged against the wallet; a task that failed has released them. The caller
// holds h.mu.
func (h *handler) riggingHeld(t *task) (held, charged bool) {
	if t.kind.Path != riggingRoute {
		return false, false
	}
	done := t.polls > h.pollsBeforeDone(t)
	switch {
	case t.scenario == fakeupstream.ScenarioTaskFailed && done:
		return false, false
	default:
		return true, done
	}
}

// walletBalance is the fixed balance less the credits Rigging tasks hold
// (reserved at submission, charged when done; a failed task released them). The
// caller holds h.mu.
func (h *handler) walletBalance() float64 {
	balance := fixedBalance
	for _, t := range h.order {
		if held, _ := h.riggingHeld(t); held {
			balance -= t.charge
		}
	}
	return balance
}
