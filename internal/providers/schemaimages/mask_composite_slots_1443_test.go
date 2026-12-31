package schemaimages_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/providers/schemaimages"
)

type editResult struct {
	observation generation.Observation
	err         error
}

// editInBackground starts one edit of the shipped GPT Image Offering.
func editInBackground(t *testing.T, ctx context.Context, server *httptest.Server, raw string, assets officialAssetStore) <-chan editResult {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	offering, input := normalizedInput(t, product, "openai/gpt-image-2/image-to-image", raw)
	adapter, err := schemaimages.New(schemaimages.Config{BaseURL: server.URL, APIKey: "test-key", HTTPClient: server.Client(), InputAssets: assets})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan editResult, 1)
	go func() {
		observation, err := adapter.Start(ctx, generation.StartRequest{
			TaskID: "task-1", AttemptID: "attempt-1", OwnerID: "owner", SubmissionKey: "submission", Offering: offering, Input: input,
			InputAssets: map[string][]generation.InputAsset{
				"reference_assets": {{ID: "ref", MediaType: "image/png", OriginalFilename: "part.png"}},
				"mask":             {{ID: "mask", MediaType: "image/png", OriginalFilename: "mask.png"}},
			},
		})
		done <- editResult{observation, err}
	}()
	return done
}

func finished(t *testing.T, done <-chan editResult) []byte {
	t.Helper()
	select {
	case result := <-done:
		if result.err != nil || len(result.observation.Artifacts) != 1 {
			t.Fatalf("edit = %+v, %v", result.observation, result.err)
		}
		return result.observation.Artifacts[0].Inline
	case <-time.After(30 * time.Second):
		t.Fatal("the edit did not finish")
		return nil
	}
}

// #1443: compositions take turns. While every slot is taken a masked edit
// waits, an edit without a mask does not, and cancelling the waiting one gives
// the upstream's own picture back at once.
func TestMaskedCompositionsTakeTurns1443(t *testing.T) {
	assets := officialAssetStore{"ref": encodedPNG(t, partOnTransparent()), "mask": encodedPNG(t, selectionMask())}
	answer := encodedPNG(t, squarePicture(func(int, int) color.NRGBA { return color.NRGBA{B: 200, A: 255} }))
	server := cannedUpstream(t, inlineItem(answer))
	logged := captureLog(t)
	slots := schemaimages.ComposeSlots()
	if size := cap(slots); size < 1 || size > 2 {
		t.Fatalf("%d compositions may run at once, want 1 or 2", size)
	}
	for range cap(slots) {
		slots <- struct{}{}
	}
	taken := cap(slots)
	release := func() {
		for ; taken > 0; taken-- {
			<-slots
		}
	}
	t.Cleanup(release)

	if got := finished(t, editInBackground(t, t.Context(), server, `{"prompt":"make it blue","reference_assets":["ref"]}`, assets)); !bytes.Equal(got, answer) {
		t.Error("an edit without a mask was changed")
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cancelled := editInBackground(t, ctx, server, maskedEdit, assets)
	waiting := editInBackground(t, t.Context(), server, maskedEdit, assets)
	select {
	case <-cancelled:
		t.Fatal("a masked edit was delivered while every slot was taken")
	case <-waiting:
		t.Fatal("a masked edit was delivered while every slot was taken")
	case <-time.After(300 * time.Millisecond):
	}
	cancel()
	if got := finished(t, cancelled); !bytes.Equal(got, answer) {
		t.Error("the cancelled edit lost the upstream's picture")
	}
	if !strings.Contains(logged.String(), "reason=canceled") {
		t.Errorf("log = %s", logged)
	}

	release()
	composed, _, err := image.Decode(bytes.NewReader(finished(t, waiting)))
	if err != nil {
		t.Fatal(err)
	}
	if got := color.NRGBAModel.Convert(composed.At(0, 0)).(color.NRGBA); got.A != 0 {
		t.Errorf("the edit that waited was not composed: corner %v", got)
	}
	if len(slots) != 0 {
		t.Errorf("%d slots still taken", len(slots))
	}
}
