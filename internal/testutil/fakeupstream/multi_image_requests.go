package fakeupstream

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// Multi-image request recording (#752).
//
// The fake Meshy Multi Image to 3D create records, for tests and the fake
// stack only, the order of the pictures each accepted request carried in
// image_urls and a sha256 of each: of the decoded bytes for a data URI, of the
// URL text otherwise (the fake never fetches a URL), and the ai_model it sent.
// A create that names input_task_id is not recorded: the page says the task
// wins over image_urls. The Multi Image to 3D page
// says that with meshy-7.5, meshy-7.1 or latest the first image is the front view, so a
// regression compares the first digest with the front view's picture. The
// record keeps no picture bytes and no URL text, and the create's wire answer
// does not change.
//
// This record is a test fixture, not an upstream contract.

// MultiImageRequestsPath is the control route that returns the recorded
// multi-image requests and clears them (DELETE).
const MultiImageRequestsPath = "/fake/control/meshy-multi-image-requests"

// multiImageRequestRecords bounds how many requests are kept; older ones fall
// off.
const multiImageRequestRecords = 50

// MultiImageRequestRecord is one accepted create.
type MultiImageRequestRecord struct {
	// Sequence counts accepted creates since the fake started (from 1); a
	// reset clears the records but not the count.
	Sequence int `json:"sequence"`
	// TaskID is the task the create made.
	TaskID string `json:"task_id"`
	// AIModel is the request's ai_model as sent, "" when it named none (the
	// page's default is latest).
	AIModel string             `json:"ai_model"`
	Images  []MultiImageRecord `json:"images"`
}

// MultiImageRecord is one image_urls entry, in request order.
type MultiImageRecord struct {
	Index int `json:"index"`
	// SHA256 is the hex sha256 of the decoded data URI bytes, or of the URL
	// text for any other string; "" for an invalid entry.
	SHA256  string `json:"sha256"`
	DataURI bool   `json:"data_uri"`
	// Bytes is the decoded size of a data URI, 0 otherwise.
	Bytes int `json:"bytes"`
	// Invalid marks an entry that is not a string, or a data: URI without a
	// decodable base64 payload (the reading of the create validation,
	// meshy/core imageDataURIError).
	Invalid bool `json:"invalid,omitempty"`
}

// RecordMultiImageRequest appends one accepted create, dropping the oldest
// record when the bound is reached. imageURLs are the request's decoded JSON
// list items.
func (e *Env) RecordMultiImageRequest(taskID, aiModel string, imageURLs []any) {
	record := MultiImageRequestRecord{TaskID: taskID, AIModel: aiModel, Images: make([]MultiImageRecord, 0, len(imageURLs))}
	for index, item := range imageURLs {
		image := MultiImageRecord{Index: index}
		address, isString := item.(string)
		switch {
		case !isString:
			image.Invalid = true
		case strings.HasPrefix(address, "data:"):
			image.DataURI = true
			if data, ok := DecodeDataURI(address); ok {
				image.Bytes = len(data)
				sum := sha256.Sum256(data)
				image.SHA256 = hex.EncodeToString(sum[:])
			} else {
				image.Invalid = true
			}
		default:
			sum := sha256.Sum256([]byte(address))
			image.SHA256 = hex.EncodeToString(sum[:])
		}
		record.Images = append(record.Images, image)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.multiImageSequence++
	record.Sequence = e.multiImageSequence
	e.multiImageRequests = append(e.multiImageRequests, record)
	if len(e.multiImageRequests) > multiImageRequestRecords {
		e.multiImageRequests = append([]MultiImageRequestRecord(nil),
			e.multiImageRequests[len(e.multiImageRequests)-multiImageRequestRecords:]...)
	}
}

// MultiImageRequests returns the recorded creates, oldest first (never nil).
func (e *Env) MultiImageRequests() []MultiImageRequestRecord {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]MultiImageRequestRecord{}, e.multiImageRequests...)
}

// ResetMultiImageRequests forgets every recorded create.
func (e *Env) ResetMultiImageRequests() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.multiImageRequests = nil
}

// DecodeDataURI reads a "data:" URI the way the create validation does
// (meshy/core imageDataURIError): a ";base64" header before the first comma
// and a standard base64 payload after it. Anything else is not decodable.
func DecodeDataURI(address string) ([]byte, bool) {
	header, payload, found := strings.Cut(strings.TrimPrefix(address, "data:"), ",")
	if !found || !strings.Contains(header, ";base64") {
		return nil, false
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	return data, err == nil
}

// FirstReference is the bytes of the first data URI in the JSON of a request's
// reference pictures (one string or a list of them), or "": a remote address
// is not fetched.
func FirstReference(raw json.RawMessage) string {
	var list []string
	if json.Unmarshal(raw, &list) != nil {
		var one string
		if json.Unmarshal(raw, &one) != nil {
			return ""
		}
		list = []string{one}
	}
	for _, address := range list {
		if !strings.HasPrefix(address, "data:") {
			continue
		}
		if data, ok := DecodeDataURI(address); ok {
			return string(data)
		}
	}
	return ""
}
