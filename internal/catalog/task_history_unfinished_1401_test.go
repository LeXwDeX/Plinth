package catalog

import "testing"

// The query of the unfinished Tasks (#1401) is optional, and its name may not
// repeat another one of the lists that read it.
func TestTaskHistoryUnfinishedQueryIsOptionalAndUnique1401(t *testing.T) {
	loaded, err := LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	schema := loaded.Application().TaskHistory
	if schema.API.Query.Unfinished == "" {
		t.Fatal("the default Catalog does not declare it")
	}
	for name, valid := range map[string]bool{
		"": true, "at_work": true,
		" ": false, "status": false, "state": false, "cursor": false, "limit": false, "session_id": false, "capability": false,
	} {
		schema.API.Query.Unfinished = name
		if err := validateTaskHistory(schema); (err == nil) != valid {
			t.Errorf("unfinished %q: valid=%v, error %v", name, valid, err)
		}
	}
}
