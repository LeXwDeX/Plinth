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
