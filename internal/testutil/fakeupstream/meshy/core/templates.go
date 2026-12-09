package core

import (
	"fmt"
	"io/fs"
	"sync"

	"github.com/LeXwDeX/Plinth/internal/testutil/fakeupstream"
)

// A route version's committed samples can template the poll bodies of another
// version's kinds (Config.TemplateSamples). The v2 package cannot import the v1
// package (v1's tests import v2), so v1 registers its sample files here when it
// is linked in, and v2 looks them up by name when it builds its handler. A
// process that mounts v2 without v1 gets an error from the handler, not a fake
// that lacks the polls.

type templateSource struct {
	fsys  fs.FS
	files []string
}

var templateSources sync.Map // name -> templateSource

// RegisterTemplateSource names the committed sample files of a route version.
func RegisterTemplateSource(name string, fsys fs.FS, files []string) {
	templateSources.Store(name, templateSource{fsys: fsys, files: files})
}

// TemplateSamples loads the samples a version registered under name.
func TemplateSamples(name string) (*fakeupstream.Samples, error) {
	value, ok := templateSources.Load(name)
	if !ok {
		return nil, fmt.Errorf("meshy: no registered samples named %q (link the package that registers them)", name)
	}
	source := value.(templateSource)
	return fakeupstream.LoadSamples(source.fsys, source.files...)
}
