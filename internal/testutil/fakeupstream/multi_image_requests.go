package fakeupstream

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/url"
	"strings"
)

// Multi-image request recording (#752).
//
// The fake Meshy Multi Image to 3D create records, for tests and the fake
// stack only, the order of the pictures each accepted request carried in
// image_urls and a sha256 of each: of the decoded bytes for a data URI, of the
// URL text otherwise (the fake never fetches a URL). The Multi Image to 3D page
// says that with meshy-7.1 or latest the first image is the front view, so a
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
	TaskID string             `json:"task_id"`
	Images []MultiImageRecord `json:"images"`
}

// MultiImageRecord is one image_urls entry, in request order.
type MultiImageRecord struct {
	Index int `json:"index"`
	// SHA256 is the hex sha256 of the decoded data URI bytes, or of the URL
	// text when the entry is not a decodable data URI.
	SHA256  string `json:"sha256"`
	DataURI bool   `json:"data_uri"`
	// Bytes is the decoded size of a data URI, 0 otherwise.
	Bytes int `json:"bytes"`
}

// RecordMultiImageRequest appends one accepted create, dropping the oldest
// record when the bound is reached.
func (e *Env) RecordMultiImageRequest(taskID string, imageURLs []string) {
	record := MultiImageRequestRecord{TaskID: taskID, Images: make([]MultiImageRecord, 0, len(imageURLs))}
	for index, address := range imageURLs {
		image := MultiImageRecord{Index: index}
		if data, ok := decodeDataURI(address); ok {
			image.DataURI, image.Bytes = true, len(data)
			sum := sha256.Sum256(data)
			image.SHA256 = hex.EncodeToString(sum[:])
		} else {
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

// decodeDataURI returns the bytes of a "data:" URI (base64 or percent-encoded).
func decodeDataURI(address string) ([]byte, bool) {
	if !strings.HasPrefix(strings.ToLower(address), "data:") {
		return nil, false
	}
	header, payload, found := strings.Cut(address[len("data:"):], ",")
	if !found {
		return nil, false
	}
	if strings.HasSuffix(strings.ToLower(header), ";base64") {
		data, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, false
		}
		return data, true
	}
	text, err := url.PathUnescape(payload)
	if err != nil {
		return nil, false
	}
	return []byte(text), true
}
