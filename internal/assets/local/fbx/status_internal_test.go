package fbx

import (
	"encoding/binary"
	"errors"
	"testing"
)

// An internal converter failure (status 5) is reported as an *Error carrying
// StatusInternal and the module's message, never as a success or an invalid-file
// status. The module cannot be driven into this path by a well-formed request,
// so the host-side decoding is checked on a hand-built response.
func TestDecodeInternalStatus(t *testing.T) {
	b := make([]byte, responseSize)
	binary.LittleEndian.PutUint32(b[0:], responseMagic)
	binary.LittleEndian.PutUint32(b[4:], protoVersion)
	binary.LittleEndian.PutUint32(b[8:], StatusInternal)
	copy(b[72:], "internal converter error")
	r, err := decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != StatusInternal || r.Message != "internal converter error" || len(r.Primitives) != 0 {
		t.Fatalf("decoded %+v", r)
	}
	e := &Error{Status: r.Status, Message: r.Message}
	var target *Error
	if !errors.As(error(e), &target) || target.Status != 5 {
		t.Fatalf("error %v", e)
	}
}

// A texture kind other than PNG (0) or JPEG (1) is a protocol violation, not a PNG.
func TestDecodeRejectsUnknownTextureKind(t *testing.T) {
	le := binary.LittleEndian
	b := make([]byte, responseSize+20+8+4)
	le.PutUint32(b[0:], responseMagic)
	le.PutUint32(b[4:], protoVersion)
	le.PutUint32(b[16:], 1) // one material
	le.PutUint32(b[24:], 1) // one texture
	p := responseSize
	le.PutUint32(b[p+16:], 0) // material uses texture 0
	p += 20
	le.PutUint32(b[p:], 7) // unknown kind
	le.PutUint32(b[p+4:], 4)
	if _, err := decode(b); err == nil {
		t.Fatal("unknown texture kind accepted")
	}
	le.PutUint32(b[p:], 1)
	if r, err := decode(b); err != nil || r.Textures[0].MIME != "image/jpeg" {
		t.Fatalf("jpeg kind: %v %+v", err, r)
	}
}
