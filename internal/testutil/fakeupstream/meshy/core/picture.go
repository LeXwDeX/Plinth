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
// fake 2D subject (fakeupstream.Picture) at the requested aspect ratio, a
// different picture for every entry (image_urls_<n> is variant n) and for every
// request content, the same bytes for the same request. The name is the
// artifact name artifactName derived from the URL field.
func imagePicture(name string, t *task) (fakeupstream.File, error) {
	width, height := imageSize(t.request)
	variant := 0
	stem := strings.TrimSuffix(name, path.Ext(name))
	if index, err := strconv.Atoi(stem[strings.LastIndex(stem, "_")+1:]); err == nil {
		variant = index
	}
	raw, _ := json.Marshal(t.request) // map keys marshal sorted: the same request, the same bytes
	return fakeupstream.Picture(fakeupstream.PictureSpec{
		Format: "png", Width: width, Height: height, Variant: variant,
		Mark: fakeupstream.RequestMark(raw),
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
