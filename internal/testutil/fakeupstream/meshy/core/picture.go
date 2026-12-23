package core

import (
	"encoding/json"
	"path"
	"strconv"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// imageShortEdge is the short edge of the pictures Text to Image and Image to
// Image deliver. The pages do not state an output size and no real picture was
// measured, so this is constructed (#970): 1024 is the smallest short edge any
// 2D purpose of the Catalog asks for, so the picture can be judged against the
// default purpose without a resolution failure, and aspect_ratio sets the long
// edge.
const imageShortEdge = 1024

// isImageTask is true for the kinds that deliver a picture (rather than a model
// or a model's texture).
func isImageTask(t *task) bool {
	return t.kind.Type == "text-to-image" || t.kind.Type == "image-to-image"
}

// imagePicture is the picture of one image_urls entry of an image task: the
// fake 2D picture of the request's prompt and first reference
// (fakeupstream.Picture) at the requested aspect ratio, a
// different picture for every entry (image_urls_<n> is variant n) and for every
// request content, the same bytes for the same request. The name is the
// artifact name artifactName derived from the URL field. An input_task_id wins
// over the references: the picture is made from that task's first one, at most
// hops tasks back.
func imagePicture(name string, t *task, store *Store, hops int) (fakeupstream.File, error) {
	request := t.request
	if isV2Image(t) && request["pose_mode"] != nil && isNanoBanana(stringOf(request, "ai_model")) {
		// The v2 Text to Image page: with a nano-banana model a posed image is
		// always 3:4, whatever aspect_ratio says (constructed from the page).
		request = map[string]any{"aspect_ratio": "3:4"}
	}
	width, height := imageSize(request)
	variant := 0
	stem := strings.TrimSuffix(name, path.Ext(name))
	if index, err := strconv.Atoi(stem[strings.LastIndex(stem, "_")+1:]); err == nil {
		variant = index
	}
	view := ""
	if isV2Image(t) && t.request["generate_multi_view"] == true && variant < multiViewImages {
		view = [multiViewImages]string{fakeupstream.ViewFront, fakeupstream.ViewLeft, fakeupstream.ViewBack}[max(0, variant)]
	}
	references, _ := json.Marshal(t.request["reference_image_urls"])
	reference := fakeupstream.FirstReference(references)
	if source := store.lookup(stringOf(t.request, "input_task_id")); source != nil && isImageTask(source) && hops > 0 {
		file, err := imagePicture("image_urls_0.png", source, store, hops-1)
		if err != nil {
			return fakeupstream.File{}, err
		}
		reference = string(file.Data)
	}
	raw, _ := json.Marshal(t.request) // map keys marshal sorted: the same request, the same bytes
	return fakeupstream.Picture(fakeupstream.PictureSpec{
		Format: "png", Width: width, Height: height, Variant: variant,
		Transparent: isV2Image(t) && transparentBackground(t.request),
		Mark:        fakeupstream.RequestMark(raw),
		Prompt:      stringOf(t.request, "prompt"), Reference: reference, View: view,
	})
}

// imageSize is the pixel size of the picture for a request's aspect_ratio
// ("w:h", one of the seven the create accepts; absent means 1:1): the short
// edge is imageShortEdge.
func imageSize(request map[string]any) (width, height int) {
	ratio, _ := request["aspect_ratio"].(string)
	left, right, found := strings.Cut(ratio, ":")
	w, errW := strconv.Atoi(left)
	h, errH := strconv.Atoi(right)
	if !found || errW != nil || errH != nil || w <= 0 || h <= 0 {
		return imageShortEdge, imageShortEdge
	}
	if w >= h {
		return imageShortEdge * w / h, imageShortEdge
	}
	return imageShortEdge, imageShortEdge * h / w
}

// isV2Image is true for a picture task made on the v2 routes, which serve only
// the unified task route.
func isV2Image(t *task) bool {
	return isImageTask(t) && t.kind.TasksRouteOnly
}

// transparentBackground is whether a v2 picture has its background removed:
// background defaults to transparent, and a multi-view picture is always
// transparent (the v2 Text to Image and Image to Image pages, read 2026-12-09;
// the pages say the background is removed, so the fake draws the subject on a
// transparent background).
func transparentBackground(request map[string]any) bool {
	return stringOf(request, "background") != "opaque" || request["generate_multi_view"] == true
}

// multiViewImages is how many views a multi-view task delivers: the pages say
// "usually three", fewer when the views cannot all be separated; the fake
// always separates them.
const multiViewImages = 3

// shapeImageViews makes the image_urls of a v2 multi-view task hold one entry per
// view (front, side and back).
func shapeImageViews(t *task, body map[string]any) {
	if !isV2Image(t) || t.request["generate_multi_view"] != true {
		return
	}
	entries, _ := body["image_urls"].([]any)
	if len(entries) == 0 {
		return
	}
	for len(entries) < multiViewImages {
		entries = append(entries, entries[0])
	}
	body["image_urls"] = entries
}
