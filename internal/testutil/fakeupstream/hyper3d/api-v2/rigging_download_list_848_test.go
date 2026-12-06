package hyper3dapiv2

import (
	"net/http"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// #848: DownloadListHeader on a Rigging submission replaces the download list of
// that task; without it the list stays the single placeholder file.
func TestRiggingDownloadListHeader(t *testing.T) {
	f := newFixture(t, fakeupstream.Config{})
	source := finishedGeneration(t, f)
	rig := func(header string) submitted {
		t.Helper()
		headers := []string{}
		if header != "" {
			headers = []string{DownloadListHeader, header}
		}
		return submit(t, f, "/rigging", form(map[string]string{"asset_id": source.uuid}), headers...)
	}
	entries := func(s submitted) []map[string]any {
		t.Helper()
		poll(t, f, s)
		var out []map[string]any
		for _, item := range download(t, f, s) {
			out = append(out, item.(map[string]any))
		}
		return out
	}

	t.Run("default list is unchanged", func(t *testing.T) {
		list := entries(rig(""))
		if len(list) != 1 || list[0]["name"] != riggingModelName {
			t.Fatalf("list = %v", list)
		}
	})
	t.Run("names and verbatim addresses", func(t *testing.T) {
		list := entries(rig(`[{"name":"a.glb"},{"name":"UnRigged.GLB"},{"name":"b.glb","url":"relative/b.glb"},{"name":"c.glb","url":" "},{"name":"d.glb","url":""}]`))
		if len(list) != 5 {
			t.Fatalf("list = %v", list)
		}
		for index, want := range []string{"a.glb", "UnRigged.GLB", "b.glb", "c.glb", "d.glb"} {
			if list[index]["name"] != want {
				t.Errorf("entry %d name = %v, want %s", index, list[index]["name"], want)
			}
		}
		for index, url := range []string{list[0]["url"].(string), list[1]["url"].(string)} {
			if !strings.Contains(url, Prefix+"/files/") {
				t.Errorf("entry %d url = %q, want the fake's file route", index, url)
			}
		}
		for index, want := range map[int]string{2: "relative/b.glb", 3: " ", 4: ""} {
			if list[index]["url"] != want {
				t.Errorf("entry %d url = %q, want %q verbatim", index, list[index]["url"], want)
			}
		}
		// A name the header chose is served from the file route, whatever the case
		// of its extension.
		for _, index := range []int{0, 1} {
			if status, contentType, data := f.Download(list[index]["url"].(string)); status != http.StatusOK || contentType != "model/gltf-binary" || len(data) == 0 {
				t.Errorf("entry %d = %d %q %d bytes", index, status, contentType, len(data))
			}
		}
	})
	t.Run("the address is fixed after some reads", func(t *testing.T) {
		s := rig(`[{"name":"model_rigged.glb","url":"relative/model_rigged.glb","fix_after_reads":2}]`)
		poll(t, f, s)
		for read := 1; read <= 4; read++ {
			list := download(t, f, s)
			url := list[0].(map[string]any)["url"].(string)
			if broken := url == "relative/model_rigged.glb"; broken != (read <= 2) {
				t.Errorf("read %d lists %q", read, url)
			}
		}
	})
	t.Run("a list is empty before the jobs end and an empty array stays empty", func(t *testing.T) {
		s := rig(`[]`)
		if list := download(t, f, s); len(list) != 0 {
			t.Fatalf("list before the jobs ended = %v", list)
		}
		if list := entries(s); len(list) != 0 {
			t.Fatalf("list = %v", list)
		}
	})
	t.Run("an invalid header is refused", func(t *testing.T) {
		for _, header := range []string{`not json`, `{"name":"a.glb"}`, `null`, `[{"name":""}]`, `[{"name":"a.glb","extra":1}]`, `[{"name":"a.glb","fix_after_reads":1}]`, `[{"name":"a.glb","url":"x","fix_after_reads":-1}]`} {
			status, _, body := f.Do("POST", Prefix+"/rigging", key, form(map[string]string{"asset_id": source.uuid}), DownloadListHeader, header)
			if status != http.StatusBadRequest || body["uuid"] != nil {
				t.Errorf("header %s = %d %v", header, status, body)
			}
		}
	})
	t.Run("only Rigging reads it", func(t *testing.T) {
		s := submit(t, f, "/bang", form(map[string]string{"asset_id": source.uuid, "material": "None"}), DownloadListHeader, `[{"name":"x.glb"}]`)
		if list := entries(s); len(list) != 1 || list[0]["name"] != "base.glb" {
			t.Fatalf("bang list = %v", list)
		}
	})
}
