package catalog

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"testing"
)

// duplicateJSONKeys returns the path of every key an object repeats.
// encoding/json keeps the last value silently, so nothing else reports one.
func duplicateJSONKeys(data []byte) ([]string, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	var duplicates []string
	var walk func(path string) error
	walk = func(path string) error {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		opening, nested := token.(json.Delim)
		if !nested {
			return nil
		}
		seen := map[string]bool{}
		for index := 0; decoder.More(); index++ {
			child := fmt.Sprintf("%s[%d]", path, index)
			if opening == '{' {
				key, err := decoder.Token()
				if err != nil {
					return err
				}
				name := key.(string)
				child = path + "." + name
				if seen[name] {
					duplicates = append(duplicates, child)
				}
				seen[name] = true
			}
			if err := walk(child); err != nil {
				return err
			}
		}
		_, err = decoder.Token()
		return err
	}
	if err := walk("$"); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("data after the document: %v", err)
	}
	return duplicates, nil
}

func TestDefaultCatalogRepeatsNoKey1289(t *testing.T) {
	t.Parallel()
	found, err := duplicateJSONKeys([]byte(`{"a":{"x":1,"y":[{"z":1,"z":2}],"x":3},"b":{"x":1}}`))
	if want := []string{"$.a.y[0].z", "$.a.x"}; err != nil || !slices.Equal(found, want) {
		t.Fatalf("the check finds %v (%v), want %v", found, err, want)
	}
	found, err = duplicateJSONKeys(defaultCatalog)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range found {
		t.Errorf("default_catalog.json repeats %s", path)
	}
}
