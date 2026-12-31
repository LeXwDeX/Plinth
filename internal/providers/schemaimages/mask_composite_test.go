package schemaimages_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/schemaimages"
	openaiimagesv1 "github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/openai/images-v1"
)

// #1107: the shipped GPT Image edits compose a masked answer back onto the
// picture as stored, so what the person did not select, transparency included,
// is unchanged.

const (
	compositeSide = 64
	// 816x816 is the smallest size GPT Image draws a 64x64 picture at; the
	// composition shrinks it back.
	maskedEdit = `{"prompt":"make it blue","reference_assets":["ref"],"mask":"mask","n":2,"size":"816x816"}`
)

func squarePicture(at func(x, y int) color.NRGBA) *image.NRGBA {
	picture := image.NewNRGBA(image.Rect(0, 0, compositeSide, compositeSide))
	for y := 0; y < compositeSide; y++ {
		for x := 0; x < compositeSide; x++ {
			picture.SetNRGBA(x, y, at(x, y))
		}
	}
	return picture
}

func encodedPNG(t *testing.T, picture image.Image) []byte {
	t.Helper()
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

// partOnTransparent is an extracted part: a red block with a soft rim on a
// fully transparent canvas.
func partOnTransparent() *image.NRGBA {
	return squarePicture(func(x, y int) color.NRGBA {
		switch {
		case x >= 20 && x < 30 && y >= 20 && y < 44:
			return color.NRGBA{R: 200, G: 40, B: 30, A: 255}
		case x >= 19 && x < 31 && y >= 19 && y < 45:
			return color.NRGBA{R: 201, G: 41, B: 33, A: 90}
		}
		return color.NRGBA{}
	})
}

func inSelection(x, y int) bool { return x >= 24 && x < 56 && y >= 16 && y < 48 }

func selectionMask() *image.NRGBA {
	return squarePicture(func(x, y int) color.NRGBA {
		if inSelection(x, y) {
			return color.NRGBA{}
		}
		return color.NRGBA{A: 255}
	})
}

func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logged bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logged
}

func startEdit(t *testing.T, server *httptest.Server, baseURL string, id generation.OfferingID, raw string, assets officialAssetStore, adjust func(*generation.Offering)) generation.Observation {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, input := normalizedInput(t, product, id, raw)
	if adjust != nil {
		adjust(&offering)
	}
	adapter, err := schemaimages.New(schemaimages.Config{BaseURL: baseURL, APIKey: "test-key", HTTPClient: server.Client(),
		ErrorMapping: declaredImageMapping(t, "openai-images"), InputAssets: assets})
	if err != nil {
		t.Fatal(err)
	}
	observation, err := adapter.Start(t.Context(), generation.StartRequest{
		TaskID: "task-1", AttemptID: "attempt-1", OwnerID: "owner", SubmissionKey: "submission", Offering: offering, Input: input,
		InputAssets: map[string][]generation.InputAsset{
			"reference_assets": {{ID: "ref", MediaType: "image/png", OriginalFilename: "part.png"}},
			"mask":             {{ID: "mask", MediaType: "image/png", OriginalFilename: "mask.png"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return observation
}

func TestMaskedEditOfATransparentPartKeepsItsTransparency(t *testing.T) {
	server, requests := countingFake(t)
	base := partOnTransparent()
	assets := officialAssetStore{"ref": encodedPNG(t, base), "mask": encodedPNG(t, selectionMask())}
	logged := captureLog(t)
	var first [][]byte
	for run := 0; run < 2; run++ {
		observation := startEdit(t, server, server.URL+openaiimagesv1.Prefix, "openai/gpt-image-2/image-to-image", maskedEdit, assets, nil)
		if len(observation.Artifacts) != 2 {
			t.Fatalf("want 2 pictures, got %d", len(observation.Artifacts))
		}
		for index, claim := range observation.Artifacts {
			if run == 1 {
				if !bytes.Equal(claim.Inline, first[index]) {
					t.Errorf("picture %d differs when the same Task runs again", index)
				}
				continue
			}
			first = append(first, claim.Inline)
			decoded, err := png.Decode(bytes.NewReader(claim.Inline))
			if err != nil || claim.MediaType != "image/png" {
				t.Fatalf("picture %d: %s, %v", index, claim.MediaType, err)
			}
			picture, ok := decoded.(*image.NRGBA)
			if !ok {
				t.Fatalf("picture %d has no alpha channel (%T)", index, decoded)
			}
			restored, drawn := 0, 0
			for y := 0; y < compositeSide; y++ {
				for x := 0; x < compositeSide; x++ {
					got, stored := picture.NRGBAAt(x, y), base.NRGBAAt(x, y)
					switch {
					case !inSelection(x, y):
						if got != stored {
							t.Fatalf("picture %d pixel %d,%d outside the selection = %v, want %v", index, x, y, got, stored)
						}
					case stored.A != 0 && got.A == 255: // #1349: the drawing does not reach the block
						t.Fatalf("picture %d pixel %d,%d of the block the model removed stayed: %v", index, x, y, got)
					case got.A == 0:
						restored++
					default:
						drawn++
					}
				}
			}
			if restored == 0 || drawn == 0 {
				t.Errorf("picture %d: %d selected pixels transparent, %d drawn, want both", index, restored, drawn)
			}
			if centre := picture.NRGBAAt(40, 32); centre != (color.NRGBA{R: 255, G: 255, B: 255, A: 255}) {
				t.Errorf("picture %d: the white the drawing encloses = %v, want opaque white", index, centre)
			}
		}
	}
	if bytes.Equal(first[0], first[1]) {
		t.Error("the two pictures of one Task are the same")
	}
	if got := requests.Load(); got != 2 {
		t.Errorf("composing asked the upstream again: %d requests for 2 runs", got)
	}
	if logged.Len() != 0 {
		t.Errorf("a composed picture logs nothing, got %s", logged)
	}
}

// cannedUpstream answers every edit with these data items.
func cannedUpstream(t *testing.T, items ...map[string]any) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
	}))
	t.Cleanup(server.Close)
	return server
}

func inlineItem(data []byte) map[string]any {
	return map[string]any{"b64_json": base64.StdEncoding.EncodeToString(data)}
}

// The answer is paid for, so a picture that cannot be composed is delivered as
// it came, and the log names the Task and the reason but not the prompt.
func TestMaskedAnswerThatCannotBeComposedIsDeliveredAsItCame(t *testing.T) {
	assets := officialAssetStore{"ref": encodedPNG(t, partOnTransparent()), "mask": encodedPNG(t, selectionMask())}
	other := opaqueFixturePNG(9)
	same := encodedPNG(t, squarePicture(func(x, y int) color.NRGBA { return color.NRGBA{R: uint8(x), G: uint8(y), A: 255} }))
	broken := append([]byte("\x89PNG\r\n\x1a\n"), "broken"...)
	for name, c := range map[string]struct {
		answer []byte
		adjust func(*generation.Offering)
		reason string
	}{
		"another size":   {answer: other, reason: "size_mismatch"},
		"unreadable":     {answer: broken, reason: "decode_failed"},
		"over max_bytes": {answer: same, adjust: func(o *generation.Offering) { o.Outputs[0].MaxBytes = 60 }, reason: "size_limit"},
	} {
		t.Run(name, func(t *testing.T) {
			logged := captureLog(t)
			server := cannedUpstream(t, inlineItem(c.answer))
			observation := startEdit(t, server, server.URL, "openai/gpt-image-2/image-to-image", maskedEdit, assets, c.adjust)
			if len(observation.Artifacts) != 1 || !bytes.Equal(observation.Artifacts[0].Inline, c.answer) {
				t.Fatalf("want the upstream's own picture, got %d artifacts", len(observation.Artifacts))
			}
			for _, fact := range []string{"task_id=task-1", "attempt_id=attempt-1", "reason=" + c.reason} {
				if !strings.Contains(logged.String(), fact) {
					t.Errorf("log %q misses %s", logged, fact)
				}
			}
			if strings.Contains(logged.String(), "error=") { // #1443: the fixed reason only
				t.Errorf("the log carries the error's own words: %s", logged)
			}
			if strings.Contains(logged.String(), "make it blue") {
				t.Errorf("the log carries the prompt: %s", logged)
			}
		})
	}
}

// One picture that cannot be composed does not keep the others from it.
func TestMaskedAnswerComposesEachPictureOnItsOwn(t *testing.T) {
	base := partOnTransparent()
	assets := officialAssetStore{"ref": encodedPNG(t, base), "mask": encodedPNG(t, selectionMask())}
	captureLog(t)
	good := encodedPNG(t, squarePicture(func(int, int) color.NRGBA { return color.NRGBA{B: 200, A: 255} }))
	server := cannedUpstream(t, inlineItem(opaqueFixturePNG(9)), inlineItem(good))
	observation := startEdit(t, server, server.URL, "openai/gpt-image-2/image-to-image", maskedEdit, assets, nil)
	if len(observation.Artifacts) != 2 || !bytes.Equal(observation.Artifacts[0].Inline, opaqueFixturePNG(9)) {
		t.Fatalf("the picture of another size was changed")
	}
	decoded, err := png.Decode(bytes.NewReader(observation.Artifacts[1].Inline))
	if err != nil {
		t.Fatal(err)
	}
	if got := color.NRGBAModel.Convert(decoded.At(0, 0)).(color.NRGBA); got.A != 0 {
		t.Fatalf("the second picture was not composed: corner %v", got)
	}
}

// An edit without a mask, and a masked edit frozen before the declaration
// existed, deliver the upstream's bytes.
func TestEditsOutsideMaskedCompositionKeepTheAnswerBytes(t *testing.T) {
	assets := officialAssetStore{"ref": encodedPNG(t, partOnTransparent()), "mask": encodedPNG(t, selectionMask())}
	answer := encodedPNG(t, squarePicture(func(x, y int) color.NRGBA { return color.NRGBA{R: uint8(x), G: uint8(y), A: 255} }))
	for name, c := range map[string]struct {
		raw    string
		adjust func(*generation.Offering)
	}{
		"no mask": {raw: `{"prompt":"make it blue","reference_assets":["ref"]}`},
		"no declaration": {raw: maskedEdit, adjust: func(o *generation.Offering) {
			var options map[string]any
			if err := json.Unmarshal(o.ProviderOptions, &options); err != nil {
				t.Fatal(err)
			}
			delete(options, "mask_composite")
			o.ProviderOptions, _ = json.Marshal(options)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			logged := captureLog(t)
			server := cannedUpstream(t, inlineItem(answer))
			observation := startEdit(t, server, server.URL, "openai/gpt-image-2/image-to-image", c.raw, assets, c.adjust)
			if len(observation.Artifacts) != 1 || !bytes.Equal(observation.Artifacts[0].Inline, answer) || logged.Len() != 0 {
				t.Fatalf("the answer was changed or logged about: %s", logged)
			}
		})
	}
}

// An answer that names a URL is left to materialization, and says so.
func TestMaskedLocatorAnswerIsLeftToMaterialization(t *testing.T) {
	assets := officialAssetStore{"ref": encodedPNG(t, partOnTransparent()), "mask": encodedPNG(t, selectionMask())}
	logged := captureLog(t)
	server := cannedUpstream(t, map[string]any{"url": "https://example.test/picture.png"})
	observation := startEdit(t, server, server.URL, "openai/gpt-image-2/image-to-image", maskedEdit, assets, func(o *generation.Offering) {
		var options map[string]any
		if err := json.Unmarshal(o.ProviderOptions, &options); err != nil {
			t.Fatal(err)
		}
		options["response"].(map[string]any)["url_field"] = "url"
		o.ProviderOptions, _ = json.Marshal(options)
	})
	if len(observation.Artifacts) != 1 || observation.Artifacts[0].Locator != "https://example.test/picture.png" || len(observation.Artifacts[0].Inline) != 0 {
		t.Fatalf("claims = %+v", observation.Artifacts)
	}
	if !strings.Contains(logged.String(), "reason=not_inline") || strings.Contains(logged.String(), "example.test") {
		t.Fatalf("log = %s", logged)
	}
}
