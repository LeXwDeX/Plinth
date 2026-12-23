package mattingapiv1

import (
	"bytes"
	"fmt"
	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream/testkit"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// I21: the service's result is the source picture with its background taken
// away: an RGBA PNG of the source's own size whose background is transparent.
// The fake used to answer one opaque white 64x64 picture whatever was uploaded.
// Constructed (see Constructed()): the committed live captures keep no artifact
// bytes, only that the answer was a PNG.
func TestDownloadIsAnRGBAPictureOfTheSourceSizeWithTransparency(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	pictures := []testPicture{{"wide.png", 300, 200}, {"small.png", 64, 64}, {"tall.jpg", 17, 91}, {"odd.png", 5, 3}}
	final := finishedBatch(t, f, pictures...)
	for index, picture := range pictures {
		header, data := downloaded(t, f, final, index)
		if header.Get("Content-Type") != "image/png" || header.Get("Content-Length") != fmt.Sprint(len(data)) {
			t.Fatalf("%s: headers %v", picture.name, header)
		}
		config, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", picture.name, err)
		}
		if config.Width != picture.width || config.Height != picture.height {
			t.Fatalf("%s: delivered %dx%d, want the source's %dx%d", picture.name, config.Width, config.Height, picture.width, picture.height)
		}
		if config.ColorModel != color.NRGBAModel {
			t.Fatalf("%s: color model %v is not RGBA with alpha", picture.name, config.ColorModel)
		}
		decoded, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", picture.name, err)
		}
		transparent, opaque := alphaCounts(decoded)
		if picture.width >= 16 && picture.height >= 16 && (transparent == 0 || opaque == 0) {
			t.Fatalf("%s: %d transparent and %d opaque pixels, a matte has both", picture.name, transparent, opaque)
		}
	}
}

func alphaCounts(picture image.Image) (transparent, opaque int) {
	bounds := picture.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			switch _, _, _, alpha := picture.At(x, y).RGBA(); alpha {
			case 0:
				transparent++
			case 0xffff:
				opaque++
			}
		}
	}
	return transparent, opaque
}

// A file whose header the fake cannot read keeps the old fixed size, still with
// an alpha channel: the service always reads the size, so what it does with a
// file that is not a picture was never observed (constructed).
func TestDownloadOfAFileThatIsNotAPictureIsTheFixedSizeRGBA(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	status, created := submit(f, t) // "png bytes", which no decoder reads
	if status != http.StatusOK {
		t.Fatalf("create: %d %v", status, created)
	}
	final := pollUntil(f, t, created["batch_id"].(string), "SUCCESS")
	_, data := downloaded(t, f, final, 0)
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width != 64 || config.Height != 64 || config.ColorModel != color.NRGBAModel {
		t.Fatalf("fallback picture = %+v, %v", config, err)
	}
}

// The picture is a function of the uploaded file alone, so two uploads of the
// same picture are the same bytes (a retry of a download is not a different file).
func TestDownloadBytesAreDeterministicPerSource(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	final := finishedBatch(t, f, testPicture{"a.png", 40, 30}, testPicture{"b.png", 40, 30}, testPicture{"c.png", 30, 40})
	_, first := downloaded(t, f, final, 0)
	_, second := downloaded(t, f, final, 1)
	_, third := downloaded(t, f, final, 2)
	if !bytes.Equal(first, second) || bytes.Equal(first, third) {
		t.Fatalf("same source same bytes = %v, different source differs = %v", bytes.Equal(first, second), !bytes.Equal(first, third))
	}
}

// A source larger than the fake is willing to draw is answered scaled down to
// the cap, keeping the ratio (a documented deviation: the service keeps the
// size; the fake bounds its own memory).
func TestDownloadOfAHugeSourceIsCappedKeepingTheRatio(t *testing.T) {
	width, height := scaledToCap(8192, 4096)
	if width != maxEchoSide || height != maxEchoSide/2 {
		t.Fatalf("scaled = %dx%d", width, height)
	}
	if width, height := scaledToCap(300, 200); width != 300 || height != 200 {
		t.Fatalf("a small source changed: %dx%d", width, height)
	}
}

// #979: the matte is the uploaded picture without its plain background: the
// subject keeps its colours, and two pictures of one size get two mattes.
func TestDownloadCutsTheSubjectOutOfTheUpload(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	var files [][]byte
	for _, prompt := range []string{"a red hat, green background", "a blue car, white background"} {
		file, err := fakeupstream.Picture(fakeupstream.PictureSpec{Format: "png", Width: 320, Height: 240, Prompt: prompt})
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file.Data)
	}
	var form bytes.Buffer
	writer := multipart.NewWriter(&form)
	_ = writer.WriteField(PipelineField, pipeline)
	for index, data := range files {
		part, _ := writer.CreateFormFile("files", fmt.Sprintf("part%d.png", index))
		_, _ = part.Write(data)
	}
	_ = writer.Close()
	status, _, created := f.Do("POST", Prefix+"/jobs", key, testkit.Body{ContentType: writer.FormDataContentType(), Data: form.Bytes()})
	if status != http.StatusOK {
		t.Fatalf("create: %d %v", status, created)
	}
	final := pollUntil(f, t, created["batch_id"].(string), "SUCCESS")
	for index, data := range files {
		_, matte := downloaded(t, f, final, index)
		source, _ := png.Decode(bytes.NewReader(data))
		cut, err := png.Decode(bytes.NewReader(matte))
		if err != nil || cut.Bounds() != source.Bounds() {
			t.Fatalf("file %d: %v %v", index, err, cut.Bounds())
		}
		transparent, opaque := alphaCounts(cut)
		if share := float64(opaque) / (320 * 240); share < 0.05 || share > 0.6 || transparent < 320*240/3 {
			t.Fatalf("file %d: %d transparent and %d opaque pixels", index, transparent, opaque)
		}
		for y := range 240 {
			for x := range 320 {
				got := color.NRGBAModel.Convert(cut.At(x, y)).(color.NRGBA)
				if got.A == 255 && got != color.NRGBAModel.Convert(source.At(x, y)) {
					t.Fatalf("file %d: opaque pixel %d,%d is %v, the source has %v", index, x, y, got, source.At(x, y))
				}
				if got.A > 0 && index == 0 && int(got.G) > int(got.R)+60 {
					t.Fatalf("pixel %d,%d kept the green background: %v", x, y, got)
				}
			}
		}
	}
}
