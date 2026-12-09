package imagewire_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"io"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/providers/imagewire"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

// #812: a PNG or WebP whose file header proves it opaque is sent as stored
// even over alpha_flatten.max_pixels, without being decoded. Everything the
// header cannot prove keeps the existing refusal. The PNG fixtures carry a
// body that is not a zlib stream, so any decode fails: a passing case shows
// the picture was never decoded.

func pngChunk(name string, data []byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	out = append(out, name...)
	out = append(out, data...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(append([]byte(name), data...)))
}

func pngIHDR(width, height uint32, colorType byte) []byte {
	body := binary.BigEndian.AppendUint32(nil, width)
	body = binary.BigEndian.AppendUint32(body, height)
	return pngChunk("IHDR", append(body, 8, colorType, 0, 0, 0))
}

// pngBeforeData is a PNG up to the first IDAT, followed by an undecodable
// image-data chunk and IEND.
func pngBeforeData(colorType byte, between ...[]byte) []byte {
	out := []byte("\x89PNG\r\n\x1a\n")
	out = append(out, pngIHDR(6000, 5000, colorType)...) // 30,000,000 pixels
	for _, chunk := range between {
		out = append(out, chunk...)
	}
	out = append(out, pngChunk("IDAT", []byte("not a zlib stream"))...)
	return append(out, pngChunk("IEND", nil)...)
}

func webpFile(chunks ...[]byte) []byte {
	body := []byte("WEBP")
	for _, chunk := range chunks {
		body = append(body, chunk...)
	}
	out := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...)
	return append(out, body...)
}

func webpChunk(name string, data []byte) []byte {
	out := append([]byte(name), binary.LittleEndian.AppendUint32(nil, uint32(len(data)))...)
	out = append(out, data...)
	if len(data)%2 == 1 {
		out = append(out, 0)
	}
	return out
}

// 16×16 files made with cwebp (-q 50 and -lossless) from a solid RGB and a
// horizontal-alpha-ramp RGBA source.
const (
	webpLossy         = "UklGRjYAAABXRUJQVlA4ICoAAACQAQCdASoQABAAAsBMJaACdLoAA5gA/u2QP4hd7G2//PTP62/j/xkAAAA="
	webpLossless      = "UklGRh4AAABXRUJQVlA4TBEAAAAvD8ADAAdQjyLXo/+BiOh/AAA="
	webpLossyAlpha    = "UklGRnQAAABXRUJQVlA4WAoAAAAQAAAADwAADwAAQUxQSCQAAAABfyAQSELYX3iFiEgdzAJAoxBLLLHEEkssscxgf0T/A5TT3V9WUDggKgAAAJABAJ0BKhAAEAACwEwloAJ0ugADmAD+7ZA/iF3sbb/89M/rb+P/GQAAAA=="
	webpLosslessAlpha = "UklGRjoAAABXRUJQVlA4TC0AAAAvD8ADEH8gEEgi2d90hUEej4FI6DgwCwCNQiyxxBJLLLHEMoP9Ef0PUE53fwEA"
)

func webpBytes(t *testing.T, encoded string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// webpWithVP8X wraps the picture chunk of a plain WebP (everything after the
// 12-byte RIFF header) behind a VP8X chunk with the given flag byte.
func webpWithVP8X(plain []byte, flags byte) []byte {
	vp8x := append([]byte{flags, 0, 0, 0}, 15, 0, 0, 15, 0, 0) // canvas 16×16
	return webpFile(webpChunk("VP8X", vp8x), plain[12:])
}

func TestHeaderOpaqueSkipsThePixelBoundWithoutDecoding(t *testing.T) {
	flatten := &schema.AlphaFlatten{BackgroundColor: "#ffffff", MaxPixels: 20_000_000}
	palette := pngChunk("PLTE", []byte{255, 0, 0, 0, 255, 0})
	lossy := webpBytes(t, webpLossy)
	cases := []struct {
		name    string
		data    []byte
		maxPx   int64
		opaque  bool
		refusal string // fragment of the error text when not opaque; empty means any error
	}{
		{"RGB", pngBeforeData(2), 0, true, ""},
		{"greyscale", pngBeforeData(0), 0, true, ""},
		{"RGB with ancillary chunks", pngBeforeData(2, pngChunk("gAMA", []byte{0, 0, 0xb1, 0x8f}), pngChunk("tEXt", []byte("k\x00v"))), 0, true, ""},
		{"palette without tRNS", pngBeforeData(3, palette), 0, true, ""},
		{"palette with tRNS all 255", pngBeforeData(3, palette, pngChunk("tRNS", []byte{255, 255})), 0, true, ""},
		{"palette with an empty tRNS", pngBeforeData(3, palette, pngChunk("tRNS", nil)), 0, true, ""},
		{"RGB with tRNS", pngBeforeData(2, pngChunk("tRNS", []byte{0, 1, 0, 2, 0, 3})), 0, false, "像素"},
		{"greyscale with tRNS", pngBeforeData(0, pngChunk("tRNS", []byte{0, 1})), 0, false, "像素"},
		{"palette with a transparent entry", pngBeforeData(3, palette, pngChunk("tRNS", []byte{255, 128})), 0, false, "像素"},
		{"palette with a transparent first entry", pngBeforeData(3, palette, pngChunk("tRNS", []byte{0})), 0, false, "像素"},
		{"RGBA", pngBeforeData(6), 0, false, "像素"},
		{"greyscale with alpha", pngBeforeData(4), 0, false, "像素"},
		{"WebP lossy", lossy, 100, true, ""},
		{"WebP lossy in VP8X without alpha", webpWithVP8X(lossy, 0), 100, true, ""},
		{"WebP lossy in VP8X flagged alpha", webpWithVP8X(lossy, 1<<4), 100, false, "像素"},
		{"WebP lossy in VP8X flagged animation", webpWithVP8X(lossy, 1<<1), 100, false, "像素"},
		{"WebP lossy with alpha", webpBytes(t, webpLossyAlpha), 100, false, "像素"},
		{"WebP lossless", webpBytes(t, webpLossless), 100, false, "像素"},
		{"WebP lossless in VP8X without the alpha flag", webpWithVP8X(webpBytes(t, webpLossless), 0), 100, false, "像素"},
		{"WebP lossless with alpha", webpBytes(t, webpLosslessAlpha), 100, false, "像素"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			policy := *flatten
			if c.maxPx > 0 {
				policy.MaxPixels = c.maxPx
			}
			sent, _, err := buildReference(t, &policy, c.data)
			if c.opaque {
				if err != nil {
					t.Fatalf("a header-opaque picture over the bound must be sent: %v", err)
				}
				if !bytes.Equal(sent, c.data) {
					t.Fatalf("the stored bytes must be sent unchanged")
				}
				return
			}
			if err == nil {
				t.Fatalf("a picture the header cannot prove opaque must still be refused")
			}
			if !strings.Contains(err.Error(), c.refusal) {
				t.Fatalf("err = %v, want the pixel refusal", err)
			}
		})
	}
}

// Malformed or truncated input is "cannot tell", never opaque and never a panic.
func TestHeaderOpaqueIsConservativeOnMalformedInput(t *testing.T) {
	flatten := &schema.AlphaFlatten{BackgroundColor: "#ffffff", MaxPixels: 20_000_000}
	head := append([]byte("\x89PNG\r\n\x1a\n"), pngIHDR(6000, 5000, 2)...)
	oversized := append(binary.BigEndian.AppendUint32(nil, 0xffffffff), "tEXt"...)
	beyondFile := append(binary.BigEndian.AppendUint32(nil, 1000), append([]byte("tEXt"), 1, 2, 3)...)
	manyChunks := append([]byte(nil), head...)
	for index := 0; index < 80; index++ {
		manyChunks = append(manyChunks, pngChunk("tEXt", []byte("k\x00v"))...)
	}
	manyChunks = append(manyChunks, pngChunk("IDAT", []byte("x"))...)
	cases := map[string][]byte{
		"signature and IHDR only":     head,
		"truncated chunk header":      append(append([]byte(nil), head...), 0, 0, 0),
		"chunk length 0xffffffff":     append(append([]byte(nil), head...), oversized...),
		"chunk longer than the file":  append(append([]byte(nil), head...), beyondFile...),
		"IEND before any image data":  append(append([]byte(nil), head...), pngChunk("IEND", nil)...),
		"too many chunks before data": manyChunks,
		// A 6000×5000 VP8X canvas, over the bound, so the header scan decides.
		"WebP truncated after VP8X": webpFile(webpChunk("VP8X", []byte{0, 0, 0, 0, 0x6f, 0x17, 0, 0x87, 0x13, 0}))[:30],
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			if sent, _, err := buildReference(t, flatten, data); err == nil {
				t.Fatalf("malformed input must not be treated as opaque, sent %d bytes", len(sent))
			}
		})
	}
}

// The pre-admission check (#801) and the encoder use the same rule: a
// header-opaque picture over the bound passes both and is carried as stored;
// a transparent one is refused by both with the unchanged Schema text.
func TestPreAdmissionAndEncoderAgreeOnHeaderOpaque(t *testing.T) {
	const input = `{"prompt":"p","reference_assets":["a"]}`
	offering := pixelLimitedMultipart(20_000_000)
	opaque := pngBeforeData(2)
	request := pixelRequest(offering, input)
	if err := imagewire.CheckInputLimits(context.Background(), offering, request.Input, request.InputAssets, &fixtureAssets{data: opaque}); err != nil {
		t.Fatalf("pre-admission must pass a header-opaque picture: %v", err)
	}
	body, _, err := imagewire.EncodeMultipart(context.Background(), request, &fixtureAssets{data: opaque})
	if err != nil {
		t.Fatalf("encoder must pass a header-opaque picture: %v", err)
	}
	encoded, err := io.ReadAll(body)
	if err != nil || !bytes.Contains(encoded, opaque) {
		t.Fatalf("the multipart body must carry the stored bytes (err %v)", err)
	}

	for name, transparent := range map[string][]byte{
		"RGBA":          pngBeforeData(6),
		"RGB with tRNS": pngBeforeData(2, pngChunk("tRNS", []byte{0, 0, 0, 0, 0, 0})),
	} {
		t.Run(name, func(t *testing.T) {
			want := "「参考图」6000×5000 > 20000000，缩小到 4898×4082"
			err := imagewire.CheckInputLimits(context.Background(), offering, request.Input, request.InputAssets, &fixtureAssets{data: transparent})
			requirePixelRefusal(t, err, want)
			_, _, err = imagewire.EncodeMultipart(context.Background(), request, &fixtureAssets{data: transparent})
			requirePixelRefusal(t, err, want)
		})
	}
}
