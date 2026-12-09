package imagewire

import (
	"encoding/binary"
	"image"
	"io"
)

// This file decides, from the leading bytes of a file only and without
// decoding any pixel, that a PNG or WebP carries no transparency (#812). The
// alpha_flatten pixel bound protects the memory of decoding a picture that
// has to be composited; a source that needs no compositing is never decoded
// for flattening, so the bound does not apply to it and it is sent as stored.
// "Cannot tell" is always false: RGBA PNG, lossless WebP and every other
// format keep the existing rule, and so does any file that is malformed,
// truncated or longer than its header says. The scan only reads the chunk
// headers before the image data.

const (
	pngSignature        = "\x89PNG\r\n\x1a\n"
	pngIHDRLength       = 13
	pngMaxChunksBefore  = 64
	pngMaxPaletteAlphas = 256
	webpMaxChunks       = 16
)

// headerOpaque reports whether the picture, whose DecodeConfig format name is
// given, is known to be fully opaque from its header alone.
func headerOpaque(r io.Reader, format string) bool {
	switch format {
	case "png":
		return pngHeaderOpaque(r)
	case "webp":
		return webpHeaderOpaque(r)
	}
	return false
}

// skipsPixelBound is the shared decision for both the encoder and the
// pre-admission check: a picture over alpha_flatten.max_pixels is still sent
// as stored when its header proves it opaque. An empty picture (zero width or
// height) never qualifies; it cannot be sent at all.
func skipsPixelBound(config image.Config, format string, open func() (io.ReadCloser, error)) bool {
	if config.Width <= 0 || config.Height <= 0 || (format != "png" && format != "webp") {
		return false
	}
	reader, err := open()
	if err != nil {
		return false
	}
	defer reader.Close()
	return headerOpaque(reader, format)
}

// pngHeaderOpaque walks the chunks before the first IDAT. Colour type 0
// (grey) and 2 (truecolour) are opaque unless a tRNS chunk precedes the image
// data (the standard decoder does not report tRNS in DecodeConfig). Type 3
// (palette) is opaque when there is a PLTE chunk and no tRNS entry below 255.
// Types 4 and 6 carry an alpha channel; anything else is not judged.
func pngHeaderOpaque(r io.Reader) bool {
	var signature [len(pngSignature)]byte
	if _, err := io.ReadFull(r, signature[:]); err != nil || string(signature[:]) != pngSignature {
		return false
	}
	colorType := -1
	seenPalette, transparent := false, false
	for index := 0; index < pngMaxChunksBefore; index++ {
		var header [8]byte
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return false
		}
		length := binary.BigEndian.Uint32(header[:4])
		name := string(header[4:])
		if length > 1<<31-1 {
			return false
		}
		if index == 0 && (name != "IHDR" || length != pngIHDRLength) {
			return false
		}
		if index > 0 && name == "IHDR" {
			return false
		}
		switch name {
		case "IHDR":
			var body [pngIHDRLength]byte
			if _, err := io.ReadFull(r, body[:]); err != nil {
				return false
			}
			colorType = int(body[9])
			if colorType != 0 && colorType != 2 && colorType != 3 {
				return false
			}
			if _, err := io.CopyN(io.Discard, r, 4); err != nil { // CRC
				return false
			}
		case "PLTE":
			seenPalette = true
			if _, err := io.CopyN(io.Discard, r, int64(length)+4); err != nil {
				return false
			}
		case "tRNS":
			if colorType != 3 {
				return false // grey or truecolour colour key: cannot tell
			}
			if length > pngMaxPaletteAlphas {
				return false
			}
			alphas := make([]byte, length)
			if _, err := io.ReadFull(r, alphas); err != nil {
				return false
			}
			for _, alpha := range alphas {
				if alpha != 0xff {
					transparent = true
				}
			}
			if _, err := io.CopyN(io.Discard, r, 4); err != nil {
				return false
			}
		case "IDAT":
			if colorType == 3 {
				return seenPalette && !transparent
			}
			return true
		case "IEND":
			return false
		default:
			if _, err := io.CopyN(io.Discard, r, int64(length)+4); err != nil {
				return false
			}
		}
	}
	return false
}

// webpHeaderOpaque walks the RIFF chunks up to the picture chunk. A lossy
// ("VP8 ") picture is opaque when neither the VP8X alpha flag, the animation
// flag nor an ALPH chunk says otherwise; a lossless ("VP8L") picture has its
// own alpha channel and is not judged.
func webpHeaderOpaque(r io.Reader) bool {
	var riff [12]byte
	if _, err := io.ReadFull(r, riff[:]); err != nil || string(riff[:4]) != "RIFF" || string(riff[8:]) != "WEBP" {
		return false
	}
	for index := 0; index < webpMaxChunks; index++ {
		var header [8]byte
		if _, err := io.ReadFull(r, header[:]); err != nil {
			return false
		}
		length := binary.LittleEndian.Uint32(header[4:])
		switch string(header[:4]) {
		case "VP8 ":
			return true
		case "VP8X":
			const (
				animationBit = 1 << 1
				alphaBit     = 1 << 4
			)
			if index != 0 || length != 10 {
				return false
			}
			var flags [10]byte
			if _, err := io.ReadFull(r, flags[:]); err != nil || flags[0]&(animationBit|alphaBit) != 0 {
				return false
			}
		case "VP8L", "ALPH", "ANIM", "ANMF":
			return false
		default:
			if length > 1<<31-1 {
				return false
			}
			skip := int64(length) + int64(length&1) // chunks are padded to an even size
			if _, err := io.CopyN(io.Discard, r, skip); err != nil {
				return false
			}
		}
	}
	return false
}
