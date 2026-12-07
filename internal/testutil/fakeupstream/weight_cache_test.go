package fakeupstream

import (
	"bytes"
	"testing"
)

// #875: the padded-picture cache is keyed by what makes the padded bytes
// (size, format, variant, weight, filler), not by the per-request mark. Marks
// differ on nearly every request, so a key that carried the mark never hit and
// restarted the cache over and over. Different marks share one cached padded
// picture, and each answer still carries its own mark at the weight asked for.
func TestWeightedPictureCacheIsNotKeyedByTheRequestMark(t *testing.T) {
	weightedCache.Lock()
	weightedCache.files, weightedCache.total = nil, 0
	weightedCache.Unlock()

	const weight = 200_000
	for _, format := range []string{"png", "jpeg"} {
		spec := PictureSpec{Format: format, Width: 320, Height: 240}
		var previous []byte
		for _, mark := range []string{"aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb", "cccccccccccccccc"} {
			marked := spec
			marked.Mark = mark
			file, err := WeightedPicture(marked, PictureWeight{Bytes: weight, Filler: FillerText})
			if err != nil {
				t.Fatal(err)
			}
			if len(file.Data) < weight || len(file.Data) > weight+16 {
				t.Fatalf("%s mark %s: %d bytes, want about %d", format, mark, len(file.Data), weight)
			}
			if !bytes.Contains(file.Data, []byte(mark)) {
				t.Fatalf("%s: the picture lacks its mark %s", format, mark)
			}
			if previous != nil && bytes.Equal(previous, file.Data) {
				t.Fatalf("%s: marks %s and the one before answer the same bytes", format, mark)
			}
			previous = file.Data
		}
	}

	weightedCache.Lock()
	defer weightedCache.Unlock()
	if got := len(weightedCache.files); got != 2 {
		t.Fatalf("weighted cache holds %d pictures, want one per format (2): the mark is part of its key", got)
	}
}
