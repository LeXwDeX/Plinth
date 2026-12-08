package fakeupstream_test

import (
	"bytes"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

func decode(t *testing.T, data []byte) (image.Image, string) {
	t.Helper()
	picture, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("the fake picture does not decode: %v", err)
	}
	return picture, format
}

// I17: the picture has the requested pixel size, whatever the format and size.
func TestPictureHasTheRequestedSize(t *testing.T) {
	for _, tc := range []struct {
		format        string
		width, height int
	}{
		{"png", 64, 64}, {"png", 1536, 1152}, {"png", 1024, 640}, {"png", 3840, 2160},
		{"jpeg", 1024, 1024}, {"jpeg", 1376, 768}, {"jpeg", 4096, 4096}, {"jpeg", 5504, 3072},
	} {
		file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: tc.format, Width: tc.width, Height: tc.height})
		if err != nil {
			t.Fatal(err)
		}
		if file.MediaType != "image/"+tc.format {
			t.Fatalf("%s media type = %q", tc.format, file.MediaType)
		}
		config, format, err := image.DecodeConfig(bytes.NewReader(file.Data))
		if err != nil || format != tc.format || config.Width != tc.width || config.Height != tc.height {
			t.Fatalf("%s %dx%d decodes as %s %dx%d (%v)", tc.format, tc.width, tc.height, format, config.Width, config.Height, err)
		}
		if len(file.Data) > 4<<20 {
			t.Fatalf("%s %dx%d weighs %d bytes: the fake picture must stay small", tc.format, tc.width, tc.height, len(file.Data))
		}
	}
	for _, size := range [][2]int{{0, 10}, {10, 0}, {-1, 5}, {7000, 7000}} {
		if _, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: size[0], Height: size[1]}); err == nil {
			t.Fatalf("size %v was accepted", size)
		}
	}
	if _, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "gif", Width: 8, Height: 8}); err == nil {
		t.Fatal("an unknown format was accepted")
	}
}

// The picture passes the checklists the fake stack relies on at every size:
// the 3d_input checklist (one complete subject on a plain background) and the
// consistency measures of the three-view step.
func TestPicturePassesTheChecklistsAtEverySize(t *testing.T) {
	for _, size := range [][2]int{{64, 64}, {2048, 2048}, {1536, 1152}, {1376, 768}, {768, 1376}, {1820, 1024}} {
		file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: size[0], Height: size[1]})
		if err != nil {
			t.Fatal(err)
		}
		report, err := imageinspect.Inspect(file.Data, imageinspect.Limits{MaxBytes: 4 << 20, MaxPixels: 8 << 20})
		if err != nil {
			t.Fatal(err)
		}
		if report.SubjectRatio < 0.05 || report.SubjectRatio > 0.95 || report.TouchesEdge || report.ComponentCount != 1 {
			t.Fatalf("%v report = %+v", size, report)
		}
		checks := report.Review(imageinspect.Checklist{
			RequirePlainBackground: true, MaxBackgroundSpread: 32,
			MinSubjectRatio: 0.05, MaxSubjectRatio: 0.95, RequireEdgeClear: true, MaxComponents: 1,
		})
		if imageinspect.Failed(checks) {
			t.Fatalf("%v fails the 3d_input checklist: %+v", size, checks)
		}
	}
}

// #970: a real chat model read the old picture (one dark rectangle on white,
// or six flat colour blocks) as a blank or failed one and drew again. The
// picture now has a shaded figure of several materials on a soft backdrop; the
// test pins what a flat block lacks: many distinct colours, a backdrop that
// changes from top to bottom, and a subject of several colour families.
func TestPictureIsNotAFlatBlock(t *testing.T) {
	file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: 1024, Height: 1024})
	if err != nil {
		t.Fatal(err)
	}
	picture, _ := decode(t, file.Data)
	all, family := map[[3]uint8]bool{}, map[[3]uint8]bool{}
	for y := 0; y < 1024; y += 4 {
		for x := 0; x < 1024; x += 4 {
			c := color.NRGBAModel.Convert(picture.At(x, y)).(color.NRGBA)
			all[[3]uint8{c.R, c.G, c.B}] = true
			// A coarse colour family: the dominant channel and the brightness band.
			family[[3]uint8{c.R >> 6, c.G >> 6, c.B >> 6}] = true
		}
	}
	if len(all) < 500 {
		t.Fatalf("the picture has %d distinct colours, a flat block has a handful", len(all))
	}
	if len(family) < 6 {
		t.Fatalf("the picture has %d colour families, want a figure of several materials", len(family))
	}
	top := color.NRGBAModel.Convert(picture.At(8, 8)).(color.NRGBA)
	bottom := color.NRGBAModel.Convert(picture.At(8, 1015)).(color.NRGBA)
	if top == bottom {
		t.Fatal("the backdrop does not change from top to bottom")
	}
}

// A variant changes the clothes colours only: two candidates differ in bytes
// but their silhouettes (box, subject share) agree, which is what the
// three-view consistency checks measure.
func TestVariantsKeepTheSilhouette(t *testing.T) {
	var reference imageinspect.Report
	for variant := 0; variant < 16; variant++ {
		file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: 512, Height: 768, Variant: variant})
		if err != nil {
			t.Fatal(err)
		}
		report, err := imageinspect.Inspect(file.Data, imageinspect.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		if variant == 0 {
			reference = report
			continue
		}
		if report.SubjectBBox != reference.SubjectBBox || report.ComponentCount != 1 ||
			report.SubjectRatio < reference.SubjectRatio-0.005 || report.SubjectRatio > reference.SubjectRatio+0.005 {
			t.Fatalf("variant %d: %+v differs from variant 0: %+v", variant, report, reference)
		}
	}
}

func TestPictureIsDeterministicAndVariantsDiffer(t *testing.T) {
	spec := fakeupstream.PictureSpec{Format: "png", Width: 256, Height: 128}
	first, _ := fakeupstream.Picture(spec)
	again, _ := fakeupstream.Picture(spec)
	if !bytes.Equal(first.Data, again.Data) {
		t.Fatal("the same spec answered different bytes")
	}
	seen := map[string]int{}
	// 15 is the largest n of a fake answer (Seedream 4.0 group generation).
	for variant := 0; variant < 15; variant++ {
		for _, format := range []string{"png", "jpeg"} {
			file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: format, Width: 256, Height: 128, Variant: variant})
			if err != nil {
				t.Fatal(err)
			}
			key := format + string(file.Data)
			if previous, dup := seen[key]; dup {
				t.Fatalf("%s variant %d repeats variant %d", format, variant, previous)
			}
			seen[key] = variant
		}
	}
	// A variant from a request path can be any int (a Meshy artifact name): it
	// wraps onto the outfit table without a panic, also for math.MinInt, and
	// answers the bytes of the variant it wraps to.
	for _, tc := range []struct{ variant, same int }{
		{16, 0}, {17, 1}, {-1, 1}, {-17, 1}, {math.MinInt, 0}, {math.MaxInt, 15},
	} {
		for _, format := range []string{"png", "jpeg"} {
			wrapped, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: format, Width: 256, Height: 128, Variant: tc.variant})
			if err != nil {
				t.Fatal(err)
			}
			same, _ := fakeupstream.Picture(fakeupstream.PictureSpec{Format: format, Width: 256, Height: 128, Variant: tc.same})
			if !bytes.Equal(wrapped.Data, same.Data) {
				t.Fatalf("%s variant %d does not answer the bytes of variant %d", format, tc.variant, tc.same)
			}
		}
	}
}

// #720: a mark (RequestMark) makes two requests answer different bytes while
// the pixels, size, format and MIME stay those of the unmarked picture; the
// same mark answers the same bytes again, and a weighted picture keeps both.
func TestMarkedPicturesDifferOnlyInTheirBytes(t *testing.T) {
	front, side := fakeupstream.RequestMark([]byte("front view")), fakeupstream.RequestMark([]byte("side view"))
	if front == side || front != fakeupstream.RequestMark([]byte("front view")) {
		t.Fatalf("RequestMark is not a deterministic digest: %q %q", front, side)
	}
	if fakeupstream.RequestMark([]byte("ab"), []byte("c")) == fakeupstream.RequestMark([]byte("a"), []byte("bc")) {
		t.Fatal("RequestMark must tell its parts apart")
	}
	for _, spec := range []fakeupstream.PictureSpec{
		{Format: "png", Width: 96, Height: 64},
		{Format: "png", Width: 96, Height: 64, Transparent: true},
		{Format: "jpeg", Width: 96, Height: 64, Variant: 2},
	} {
		plain, err := fakeupstream.Picture(spec)
		if err != nil {
			t.Fatal(err)
		}
		marked := map[string][]byte{}
		for _, mark := range []string{front, side} {
			spec.Mark = mark
			first, err := fakeupstream.Picture(spec)
			if err != nil {
				t.Fatal(err)
			}
			again, _ := fakeupstream.Picture(spec)
			if !bytes.Equal(first.Data, again.Data) {
				t.Fatalf("%s: the same mark answered different bytes", spec.Format)
			}
			if first.MediaType != plain.MediaType || bytes.Equal(first.Data, plain.Data) {
				t.Fatalf("%s: marked %s, plain %s, same bytes %v", spec.Format, first.MediaType, plain.MediaType, bytes.Equal(first.Data, plain.Data))
			}
			picture, format := decode(t, first.Data)
			want, _ := decode(t, plain.Data)
			if format != spec.Format || picture.Bounds() != want.Bounds() {
				t.Fatalf("%s: marked picture decodes as %s %v", spec.Format, format, picture.Bounds())
			}
			for y := 0; y < want.Bounds().Dy(); y += 7 {
				for x := 0; x < want.Bounds().Dx(); x += 7 {
					if picture.At(x, y) != want.At(x, y) {
						t.Fatalf("%s: the mark changed pixel %d,%d", spec.Format, x, y)
					}
				}
			}
			info, err := imageinspect.Inspect(first.Data, imageinspect.Limits{MaxBytes: 4 << 20, MaxPixels: 8 << 20})
			if err != nil || info.Width != spec.Width || info.Height != spec.Height || info.HasAlpha != spec.Transparent {
				t.Fatalf("%s: inspect %v %+v", spec.Format, err, info)
			}
			weighted, err := fakeupstream.WeightedPicture(spec, fakeupstream.PictureWeight{Bytes: 200000})
			if err != nil || len(weighted.Data) < 200000 || !bytes.Contains(weighted.Data, []byte(mark)) {
				t.Fatalf("%s: weighted marked picture %d bytes, %v", spec.Format, len(weighted.Data), err)
			}
			marked[mark] = first.Data
		}
		if bytes.Equal(marked[front], marked[side]) {
			t.Fatalf("%s: two marks answered the same bytes", spec.Format)
		}
		// The unmarked picture is cached apart and stays as it was.
		spec.Mark = ""
		if again, _ := fakeupstream.Picture(spec); !bytes.Equal(again.Data, plain.Data) {
			t.Fatalf("%s: a mark changed the unmarked picture", spec.Format)
		}
	}
	other := fakeupstream.File{MediaType: "image/webp", Data: []byte("RIFF....WEBP")}
	if got := fakeupstream.MarkFile(other, front); !bytes.Equal(got.Data, other.Data) {
		t.Fatal("a format the mark does not know must be left alone")
	}
}

// I19: a transparent PNG has a clear background and an opaque subject.
func TestTransparentPictureHasAnAlphaChannel(t *testing.T) {
	file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: 128, Height: 128, Transparent: true})
	if err != nil {
		t.Fatal(err)
	}
	picture, _ := decode(t, file.Data)
	if _, _, _, alpha := picture.At(2, 2).RGBA(); alpha != 0 {
		t.Fatalf("background alpha = %d, want 0", alpha)
	}
	if _, _, _, alpha := picture.At(64, 64).RGBA(); alpha != 0xffff {
		t.Fatalf("subject alpha = %d, want opaque", alpha)
	}
	if _, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "jpeg", Width: 8, Height: 8, Transparent: true}); err == nil {
		t.Fatal("a transparent JPEG was accepted")
	}
	opaque, _ := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: 128, Height: 128})
	plain, _ := decode(t, opaque.Data)
	if _, _, _, alpha := plain.At(2, 2).RGBA(); alpha != 0xffff {
		t.Fatalf("an opaque picture has background alpha %d", alpha)
	}
}

func TestPadJPEGKeepsAValidPicture(t *testing.T) {
	file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "jpeg", Width: 64, Height: 48})
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{len(file.Data) + 10, 70000, 200000, 1 << 20} {
		padded := fakeupstream.PadJPEG(file.Data, size)
		if len(padded) < size || (len(padded) > size+8 && size > len(file.Data)+10) {
			t.Fatalf("padded to %d bytes, want about %d", len(padded), size)
		}
		config, format, err := image.DecodeConfig(bytes.NewReader(padded))
		if err != nil || format != "jpeg" || config.Width != 64 || config.Height != 48 {
			t.Fatalf("padded JPEG (%d) does not decode: %v", size, err)
		}
		if _, _ = decode(t, padded); false {
			t.Fatal("unreachable")
		}
	}
	if got := fakeupstream.PadJPEG(file.Data, 3); !bytes.Equal(got, file.Data) {
		t.Fatal("a size below the picture must leave it alone")
	}
}

func TestParseSize(t *testing.T) {
	for value, want := range map[string][2]int{"1024x1024": {1024, 1024}, " 1536x1152 ": {1536, 1152}} {
		width, height, ok := fakeupstream.ParseSize(value)
		if !ok || width != want[0] || height != want[1] {
			t.Fatalf("%q = %d %d %v", value, width, height, ok)
		}
	}
	for _, value := range []string{"", "auto", "2K", "1024", "0x10", "10x0", "-4x4", "axb", "10x10x10"} {
		if _, _, ok := fakeupstream.ParseSize(value); ok {
			t.Fatalf("%q was accepted", value)
		}
	}
}

func TestPadPNGKeepsAValidPicture(t *testing.T) {
	file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: 64, Height: 48})
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range []int{len(file.Data) + 40, 100000, 1 << 20} {
		padded := fakeupstream.PadFile(file, size).Data
		if len(padded) < size || len(padded) > size+16 {
			t.Fatalf("padded to %d bytes, want about %d", len(padded), size)
		}
		picture, format := decode(t, padded)
		if format != "png" || picture.Bounds().Dx() != 64 || picture.Bounds().Dy() != 48 {
			t.Fatalf("padded PNG (%d) decodes as %s %v", size, format, picture.Bounds())
		}
	}
	if got := fakeupstream.PadFile(file, 3).Data; !bytes.Equal(got, file.Data) {
		t.Fatal("a size below the picture must leave it alone")
	}
	jpegFile, _ := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "jpeg", Width: 32, Height: 32})
	if padded := fakeupstream.PadFile(jpegFile, 200000); len(padded.Data) < 200000 || padded.MediaType != "image/jpeg" {
		t.Fatalf("a padded JPEG is %d bytes (%s)", len(padded.Data), padded.MediaType)
	}
}
