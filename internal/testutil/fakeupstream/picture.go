package fakeupstream

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// MaxPicturePixels bounds one fake picture. The largest official output an
// image Offering can ask for is a 4K Gemini 21:9 picture (6336x2688, about 17
// million pixels); Seedream's reference limit is 6000x6000.
const MaxPicturePixels = 36_000_000

// MaxPictureEdge bounds one side of a fake picture: no official output or
// reference is wider than 8K, so a longer side is a caller mistake, and the
// bound keeps every dimension far inside the PNG header's 32-bit fields.
const MaxPictureEdge = 16_384

// MaxPaddedJPEGBytes bounds what PadJPEG will allocate: the heaviest real
// answer the fake stands in for is a few megabytes.
const MaxPaddedJPEGBytes = 64 << 20

// PictureSpec describes one fake picture at its real pixel size (issue I17).
//
// The fake used to answer every request with the same 64x64 PNG (or a 1x1
// JPEG), so a request for 2048x2048 or a 16:9 4K picture came back at another
// size and nothing downstream could notice. Picture draws one subject at the
// requested size on a studio backdrop. What it shows follows Prompt and
// Reference (subject.go, #979, #1202): a real chat model compares the picture
// with its request, and one picture for every request made it draw again.
// Without either it is one shaded, featureless sphere (figure.go).
//
// The bytes are deterministic. PNG rows are rendered, filtered and deflated one
// at a time, so a 4096x4096 PNG needs no pixel buffer and costs about a
// megabyte; a JPEG keeps only its YCbCr planes. Pictures are cached per spec.
type PictureSpec struct {
	// Format is "png", "jpeg" or "webp". WebP is not drawn: no encoder exists
	// in the repository, so it answers the fixed 1x1 WebP of ImageFile whatever
	// the size (a documented gap; Plinth only ever asks for PNG).
	Format        string
	Width, Height int
	// Transparent gives a PNG a fully transparent background with an opaque
	// subject whose anti-aliased rim is partly transparent (an RGBA picture),
	// the shape of a background=transparent answer.
	Transparent bool
	// NearClear makes the background of a Transparent picture almost clear
	// instead of exactly clear, as real Gemini answers are (nearclear.go): a few
	// pixels have alpha 1 to 5 and the corners 0 to NearClear. 0 keeps it clear.
	NearClear uint8
	// HiddenColour gives the background of a Transparent picture a colour under
	// alpha 0 and 1, as a real Qwen-Image 3.5 answer has (nearclear.go), so a
	// reader that drops the alpha channel shows purple instead of nothing.
	HiddenColour bool
	// Variant changes the tone of the subject (not its silhouette) so n>1
	// candidates differ byte for byte.
	Variant int
	// Prompt is the request's prompt text; the drawn thing, its colour, the
	// backdrop and the view are read from it.
	Prompt string
	// Reference holds the bytes of the request's first reference picture (a
	// string, so the spec stays comparable). A PNG or JPEG is repainted with its
	// own colours and outline, or gives the part the prompt asks for (parts.go); bytes
	// the fake cannot decode only tell requests apart.
	Reference string
	// View fixes the camera view (ViewLeft, ...) instead of reading it from the
	// prompt, for an answer that holds several views of one request.
	View string
	// Mark tells requests apart (RequestMark): a non-empty mark is written into
	// one ancillary chunk (a PNG tEXt chunk after IHDR, a JPEG COM segment
	// after SOI) that every decoder skips, so two different requests answer
	// different bytes even where they draw the same pixels, and the same
	// request answers the same bytes again. Real services answer
	// different pictures for different requests; the fake used to answer the
	// same bytes for every request of one size, so the three views of a
	// three-view set had one SHA-256 and a lineage could not tell them apart.
	Mark string
}

// drawnKey is what the drawn bytes depend on: the spec without its mark and
// with prompt, reference and view resolved to a scene.
type drawnKey struct {
	spec  PictureSpec
	scene pictureScene
}

func drawnKeyOf(spec PictureSpec) drawnKey {
	key := drawnKey{spec: spec}
	if spec.Prompt != "" || spec.Reference != "" || spec.View != "" {
		key.scene = sceneOf(spec)
	}
	key.spec.Mark, key.spec.Prompt, key.spec.Reference, key.spec.View = "", "", "", ""
	// Variants that draw the same tone share one entry: a Meshy artifact name
	// carries any int as its variant, which must not grow the cache.
	key.spec.Variant = toneIndex(spec.Variant)
	return key
}

// maxDrawnCacheBytes bounds the drawn pictures kept; when a new one does not
// fit, the cache starts over (prompts and references are unbounded).
const maxDrawnCacheBytes = 128 << 20

var pictureCache struct {
	sync.Mutex
	files map[drawnKey]File
	total int
}

// Picture returns the fake picture of spec. The returned bytes are shared:
// callers must copy before changing them (Corrupt does).
func Picture(spec PictureSpec) (File, error) {
	if spec.Width <= 0 || spec.Height <= 0 || spec.Width > MaxPictureEdge || spec.Height > MaxPictureEdge ||
		int64(spec.Width)*int64(spec.Height) > MaxPicturePixels {
		return File{}, fmt.Errorf("fakeupstream: picture size %dx%d is outside 1..%d pixels and 1..%d per side", spec.Width, spec.Height, MaxPicturePixels, MaxPictureEdge)
	}
	// The drawn picture is cached without its mark, so requests that draw the
	// same pixels share it; WeightedPicture keeps its padded pictures the same
	// way (#875).
	key := drawnKeyOf(spec)
	pictureCache.Lock()
	cached, ok := pictureCache.files[key]
	pictureCache.Unlock()
	if ok {
		return MarkFile(cached, spec.Mark), nil
	}
	file, err := drawPicture(key, spec.Reference)
	if err != nil {
		return File{}, err
	}
	pictureCache.Lock()
	defer pictureCache.Unlock()
	if pictureCache.files == nil || pictureCache.total+len(file.Data) > maxDrawnCacheBytes {
		pictureCache.files, pictureCache.total = map[drawnKey]File{}, 0
	}
	if _, raced := pictureCache.files[key]; !raced {
		pictureCache.files[key] = file
		pictureCache.total += len(file.Data)
	}
	return MarkFile(file, spec.Mark), nil
}

func drawPicture(key drawnKey, reference string) (File, error) {
	spec := key.spec
	switch spec.Format {
	case "png":
		rows := rowsOf(spec, key.scene, reference)
		if spec.Transparent && spec.NearClear > 0 {
			rows = nearClearRows{rowSource: rows, width: spec.Width, height: spec.Height, corner: spec.NearClear}
		}
		if spec.Transparent && spec.HiddenColour {
			rows = hiddenColourRows{rowSource: rows, width: spec.Width, height: spec.Height}
		}
		data, err := encodePNGRows(rows, spec.Width, spec.Height)
		return File{MediaType: "image/png", Data: data}, err
	case "jpeg":
		if spec.Transparent {
			return File{}, fmt.Errorf("fakeupstream: a JPEG cannot be transparent")
		}
		data, err := encodeJPEGRows(rowsOf(spec, key.scene, reference), spec.Width, spec.Height)
		return File{MediaType: "image/jpeg", Data: data}, err
	case "webp":
		return ImageFile("webp")
	}
	return File{}, fmt.Errorf("fakeupstream: no picture for image format %q", spec.Format)
}

// rowsOf is the drawing of a scene.
func rowsOf(spec PictureSpec, scene pictureScene, reference string) rowSource {
	if scene == (pictureScene{}) {
		return newFigureShape(spec, scene, nil)
	}
	colour := floats(scene.colour)
	if scene.keep || scene.anchored || scene.part {
		subject := referenceSubjectOf(reference)
		if scene.keep && subject != nil {
			if subject.whole && scene.view != "" {
				// A view shows one subject on a plain backdrop, also when the
				// reference is a photograph: its middle stands for the subject, as
				// it does in a matte.
				subject.keepCentre()
				subject.whole = false
				if subject = subject.boxed(); subject == nil {
					return newFigureShape(spec, scene, &colour)
				}
			}
			return newReferenceShape(spec, scene, subject)
		}
		if scene.part && subject != nil {
			if flat := flatReferenceOf(reference, subject); flat != nil {
				if part := flat.partOf(scene); part != nil {
					scene.view = ""
					return newReferenceShape(spec, scene, part)
				}
				return newFlatShape(spec, scene, flat.colourOf(scene))
			}
		}
		if scene.anchored {
			colour = floats(subjectShapes[scene.shape].colour)
			if subject != nil {
				colour = subject.colourAt(subjectShapes[scene.shape].anchor)
			}
		}
	}
	return newFigureShape(spec, scene, &colour)
}

// RequestMark derives a picture mark from the parts of a request that tell it
// apart (the decoded body, the digests of its pictures): the first 16 hex
// digits of their SHA-256. It is deterministic, so a replayed request answers
// the same bytes; nothing random or counted goes into it.
func RequestMark(parts ...[]byte) string {
	digest := sha256.New()
	for _, part := range parts {
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(part)))
		digest.Write(length[:])
		digest.Write(part)
	}
	return hex.EncodeToString(digest.Sum(nil))[:16]
}

// RequestMarkNote is the endpoint-table wording of PictureSpec.Mark for the 2D
// fakes that mark their pictures.
const RequestMarkNote = "Different requests answer different picture bytes and the same request the same bytes again: a mark derived from the request content (model, prompt, reference pictures) is written into one ancillary chunk (PNG tEXt, JPEG COM) that decoders skip, so size, format and MIME are unchanged (constructed, #720: real services answer different pictures for different requests; WebP answers are not marked). The picture itself follows the request (constructed, #979): the thing, colour, backdrop and view the prompt names by a fixed word list, an abstract solid picked by the prompt's digest when it names nothing known, and with a PNG or JPEG reference the reference's own subject, or the one part of it the prompt asks for in the reference's colours; a flat reference gives that part's own pixels, or a flat silhouette in its colours when the part cannot be told (#1316). It is a sketch for telling requests apart, not a real model's output."

// markKeyword is the tEXt keyword (and the JPEG comment prefix) of a mark.
const markKeyword = "fake-request"

// MarkFile writes mark into a fake PNG or JPEG (see PictureSpec.Mark); an empty
// mark, another format or bytes that are not a PNG or JPEG are returned as they
// are. The result is a new slice: the input bytes are never changed.
func MarkFile(file File, mark string) File {
	if mark == "" {
		return file
	}
	data := file.Data
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) && len(data) >= 33:
		// Signature (8) and the IHDR chunk (25): the tEXt chunk goes right after.
		const afterHeader = 33
		payload := markKeyword + "\x00" + mark
		out := make([]byte, 0, len(data)+12+len(payload))
		out = append(out, data[:afterHeader]...)
		out = binary.BigEndian.AppendUint32(out, uint32(len(payload)))
		start := len(out)
		out = append(out, "tEXt"...)
		out = append(out, payload...)
		out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[start:]))
		file.Data = append(out, data[afterHeader:]...)
	case len(data) >= 2 && data[0] == 0xFF && data[1] == 0xD8:
		text := markKeyword + " " + mark
		length := len(text) + 2 // the length field counts itself
		out := make([]byte, 0, len(data)+2+length)
		out = append(out, data[:2]...)
		out = append(out, 0xFF, 0xFE, byte(length>>8), byte(length))
		out = append(out, text...)
		file.Data = append(out, data[2:]...)
	}
	return file
}

// ParseSize reads a "WIDTHxHEIGHT" size (the form every 2D Offering sends).
func ParseSize(value string) (width, height int, ok bool) {
	left, right, found := strings.Cut(strings.TrimSpace(value), "x")
	if !found {
		return 0, 0, false
	}
	parsedWidth, widthErr := strconv.Atoi(left)
	parsedHeight, heightErr := strconv.Atoi(right)
	if widthErr != nil || heightErr != nil || parsedWidth <= 0 || parsedHeight <= 0 {
		return 0, 0, false
	}
	return parsedWidth, parsedHeight, true
}

// PadJPEG grows a JPEG to at least size bytes with COM (comment) segments,
// which every decoder skips. It stands in for a real 4K answer, whose JPEG is
// several megabytes: the fake's own flat pictures are far smaller than a real
// photograph, so a test of response limits and timeouts asks for the weight
// explicitly. The filler is a fixed text pattern (PadFileWith also has noise).
func PadJPEG(data []byte, size int) []byte { return padJPEG(data, size, FillerText) }

func padJPEG(data []byte, size int, filler Filler) []byte {
	if size <= len(data) || len(data) < 2 || data[0] != 0xFF || data[1] != 0xD8 {
		return data
	}
	if size > MaxPaddedJPEGBytes {
		size = MaxPaddedJPEGBytes
	}
	const segment = 65533             // a COM segment holds at most 65533 bytes of text
	out := make([]byte, 0, len(data)) // grows by append up to the bounded size; no allocation by caller value
	out = append(out, data[:2]...)
	source := newPaddingSource(filler)
	for len(out)+4+segment+len(data)-2 <= size {
		out = append(out, 0xFF, 0xFE, 0xFF, 0xFF)
		out = source.appendSegment(out, segment)
	}
	if rest := size - len(out) - (len(data) - 2); rest > 4 {
		length := rest - 2 // the length field counts itself
		out = append(out, 0xFF, 0xFE, byte(length>>8), byte(length))
		out = source.appendSegment(out, length-2)
	}
	return append(out, data[2:]...)
}

// PadPNG grows a PNG to at least size bytes with one ancillary tEXt chunk
// before IEND, which every decoder skips (see PadJPEG).
func PadPNG(data []byte, size int) []byte { return padPNG(data, size, FillerText) }

// noiseChunk is the private ancillary chunk that carries noise padding: tEXt
// must hold Latin-1 text without NUL bytes, so arbitrary bytes go in a chunk
// of their own. The lower-case first and second letters mark it ancillary and
// private, the upper-case third is the reserved bit and the lower-case fourth
// marks it safe to copy, so every decoder skips it.
const noiseChunk = "faKe"

func padPNG(data []byte, size int, filler Filler) []byte {
	const trailer = 12 // the IEND chunk: length, type, CRC
	if size <= len(data) || len(data) < trailer || !bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")) {
		return data
	}
	if size > MaxPaddedJPEGBytes {
		size = MaxPaddedJPEGBytes
	}
	kind, keyword := "tEXt", "Comment\x00"
	if filler == FillerNoise {
		kind, keyword = noiseChunk, ""
	}
	overhead := 12 + len(keyword) // chunk framing plus the keyword
	text := size - len(data) - overhead
	if text < 1 {
		text = 1
	}
	out := make([]byte, 0, len(data)) // grows by append up to the bounded size
	out = append(out, data[:len(data)-trailer]...)
	out = binary.BigEndian.AppendUint32(out, uint32(len(keyword)+text))
	start := len(out)
	out = append(out, kind...)
	out = append(out, keyword...)
	out = newPaddingSource(filler).appendSegment(out, text)
	out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(out[start:]))
	return append(out, data[len(data)-trailer:]...)
}

// PadFile pads a fake picture to at least size bytes with the text filler
// (JPEG and PNG only; other formats are returned as they are).
func PadFile(file File, size int) File { return PadFileWith(file, size, FillerText) }

// PadFileWith pads a fake picture to at least size bytes with the given
// filler (JPEG and PNG only; other formats are returned as they are).
func PadFileWith(file File, size int, filler Filler) File {
	switch file.MediaType {
	case "image/jpeg":
		file.Data = padJPEG(file.Data, size, filler)
	case "image/png":
		file.Data = padPNG(file.Data, size, filler)
	}
	return file
}

// paddingText is the repeating text filler.
const paddingText = "fake-upstream-padding "

// paddingSource writes filler bytes. Text repeats paddingText from the start
// of every segment, so a padded picture compresses to almost nothing (the
// historical filler). Noise is a fixed xorshift stream that continues across
// segments: deterministic, with no repeat inside one picture, so a general
// compressor (gzip on the wire, a compressing store) cannot shrink it.
type paddingSource struct {
	filler Filler
	state  uint64
}

func newPaddingSource(filler Filler) *paddingSource {
	return &paddingSource{filler: filler, state: 0x9E3779B97F4A7C15}
}

// appendSegment appends n filler bytes to out.
func (s *paddingSource) appendSegment(out []byte, n int) []byte {
	start := len(out)
	out = slices.Grow(out, n)[:start+n]
	segment := out[start:]
	if s.filler != FillerNoise {
		for index := range segment {
			segment[index] = paddingText[index%len(paddingText)]
		}
		return out
	}
	var word [8]byte
	for index := 0; index < len(segment); index += len(word) {
		s.state ^= s.state << 13
		s.state ^= s.state >> 7
		s.state ^= s.state << 17
		binary.LittleEndian.PutUint64(word[:], s.state)
		copy(segment[index:], word[:])
	}
	return out
}
