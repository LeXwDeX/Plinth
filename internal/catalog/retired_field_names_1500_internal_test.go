package catalog

import "testing"

// The single pass over the document must see every retired key, wherever its
// quotes stand, and nothing in the shipped document (#1500).
func TestRetiredFieldNamesAreFoundInOnePass1500(t *testing.T) {
	t.Parallel()
	for name := range retiredFieldNames {
		for _, document := range []string{
			`{"` + name + `":1}`, `{"a":"b","` + name + `":{}}`, `"` + name + `"`, `"a\"` + name + `"`, `""` + name + `"`,
		} {
			if !namesRetiredField([]byte(document)) {
				t.Errorf("%s not found in %s", name, document)
			}
		}
		for _, document := range []string{``, `"`, name, `"` + name, `{"x` + name + `":1}`, `{"` + name + ` ":1}`} {
			if namesRetiredField([]byte(document)) {
				t.Errorf("%s reported in %s", name, document)
			}
		}
	}
	if namesRetiredField(DefaultDocument()) {
		t.Error("the shipped document names a retired key")
	}
}
