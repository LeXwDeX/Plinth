package tripov3

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"
)

// The source ceilings of the model steps (#1495). The rig page
// (https://developers.tripo3d.ai/en/docs/animations-rig, read 2027-01-01) says a source
// is at most 150 MB and 100,000 faces; the texture, rig check, segment, decimate and
// convert pages say 150 MB. The pages do not say which answer a source over them gets.
// The fake refuses the creation with the invalid-parameter envelope (400/code 1004),
// the answer the pages give for other unusable parameters: constructed, never observed.
// Whether 150 MB means 150,000,000 or 157,286,400 bytes is not said either; the smaller
// one is used, as in the Catalog.
//
// What is measured is the file the source names: the delivered model of a task id or of
// one of this fake's artifact URLs, the uploaded bytes of a file token. A file token or a
// URL this fake did not make is not measurable and passes, as before.
const (
	documentedMaxSourceBytes  = 150_000_000
	documentedMaxRigTriangles = 100_000
)

// sourceLimitedPaths are the endpoints that document the file ceiling.
var sourceLimitedPaths = map[string]bool{
	"/models/texture": true, "/animations/rig": true, "/animations/rig-check": true,
	"/mesh/segment": true, "/mesh/decimate": true, "/models/convert": true,
}

// sourceFile is what the fake remembers of an uploaded or delivered file. triangles is 0
// when the file is not a GLB it can count.
type sourceFile struct {
	bytes, triangles int64
}

// sourceLimitError returns what is wrong with the source of a model step, or "".
func (h *handler) sourceLimitError(k kind, body map[string]any) string {
	input, _ := body["input"].(string)
	if !sourceLimitedPaths[k.Path] || input == "" {
		return ""
	}
	file, known := h.namedSource(input)
	switch {
	case !known:
		return ""
	case file.bytes > h.maxSourceBytes:
		return fmt.Sprintf("the source model is %d bytes; at most %d are accepted", file.bytes, h.maxSourceBytes)
	case k.Path == "/animations/rig" && file.triangles > h.maxRigTriangles:
		return fmt.Sprintf("the source model has %d faces; at most %d are accepted", file.triangles, h.maxRigTriangles)
	}
	return ""
}

func (h *handler) namedSource(input string) (sourceFile, bool) {
	if strings.HasPrefix(input, "file_") {
		h.mu.Lock()
		defer h.mu.Unlock()
		file, known := h.files[input]
		return file, known
	}
	name := ""
	source := h.lookup(input)
	if isHTTP(input) {
		source = h.urlSource(input)
		if parsed, err := url.Parse(input); err == nil {
			name = path.Base(parsed.Path)
		}
	} else if source != nil {
		name = source.artifactName("model")
	}
	if source == nil {
		return sourceFile{}, false
	}
	delivered, err := source.artifact(name)
	if err != nil {
		return sourceFile{}, false
	}
	file, err := readSourceFile(bytes.NewReader(delivered.Data))
	return file, err == nil
}

// readSourceFile reads a file to its end, keeping its size and, for a GLB, the triangles
// its JSON chunk declares. Only that chunk is held in memory.
func readSourceFile(r io.Reader) (sourceFile, error) {
	counted := &countingReader{Reader: r}
	triangles := glbTriangles(counted)
	_, err := io.Copy(io.Discard, counted)
	return sourceFile{bytes: counted.read, triangles: triangles}, err
}

type countingReader struct {
	io.Reader
	read int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.read += int64(n)
	return n, err
}

// glbTriangles counts the triangles drawn by a GLB's nodes, 0 for anything else.
func glbTriangles(r io.Reader) int64 {
	header := make([]byte, 20)
	if _, err := io.ReadFull(r, header); err != nil || string(header[:4]) != "glTF" || string(header[16:20]) != "JSON" {
		return 0
	}
	length := int64(binary.LittleEndian.Uint32(header[12:16]))
	if length > 16<<20 {
		return 0
	}
	var document struct {
		Nodes []struct {
			Mesh *int `json:"mesh"`
		} `json:"nodes"`
		Meshes []struct {
			Primitives []struct {
				Indices    *int           `json:"indices"`
				Mode       *int           `json:"mode"`
				Attributes map[string]int `json:"attributes"`
			} `json:"primitives"`
		} `json:"meshes"`
		Accessors []struct {
			Count int64 `json:"count"`
		} `json:"accessors"`
	}
	raw, err := io.ReadAll(io.LimitReader(r, length))
	if err != nil || json.Unmarshal(raw, &document) != nil {
		return 0
	}
	var total int64
	for _, node := range document.Nodes {
		if node.Mesh == nil || *node.Mesh < 0 || *node.Mesh >= len(document.Meshes) {
			continue
		}
		for _, primitive := range document.Meshes[*node.Mesh].Primitives {
			if primitive.Mode != nil && *primitive.Mode != 4 {
				continue
			}
			accessor, found := primitive.Attributes["POSITION"]
			if primitive.Indices != nil {
				accessor, found = *primitive.Indices, true
			}
			if found && accessor >= 0 && accessor < len(document.Accessors) {
				total += document.Accessors[accessor].Count / 3
			}
		}
	}
	return total
}

// deliversDenseGLB reports a generation of the dense-model scenario.
func (t *task) deliversDenseGLB() bool {
	return t.dense && isGenerationTaskType(t.kind.Type) && !t.generatesQuadFBX()
}
