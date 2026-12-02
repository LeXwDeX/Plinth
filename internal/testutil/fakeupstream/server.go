package fakeupstream

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Server mounts every registered Version under its own prefix.
type Server struct {
	env      *Env
	mux      *http.ServeMux
	versions []Version
}

// New builds a Server. Prefixes must be unique and distinct from each other's
// path space (no prefix may contain another); registering the same
// provider/API pair twice is an error because versions are append-only.
func New(config Config, versions ...Version) (*Server, error) {
	server := &Server{env: NewEnv(config), mux: http.NewServeMux(), versions: versions}
	seen := map[string]string{}
	for _, version := range versions {
		if version.Provider == "" || version.API == "" || !strings.HasPrefix(version.Prefix, "/") ||
			strings.HasSuffix(version.Prefix, "/") || version.Handler == nil {
			return nil, fmt.Errorf("fakeupstream: version %q/%q is incomplete", version.Provider, version.API)
		}
		for prefix, owner := range seen {
			if version.Prefix == prefix || strings.HasPrefix(version.Prefix+"/", prefix+"/") ||
				strings.HasPrefix(prefix+"/", version.Prefix+"/") {
				return nil, fmt.Errorf("fakeupstream: prefix %s of %s/%s overlaps %s", version.Prefix, version.Provider, version.API, owner)
			}
		}
		seen[version.Prefix] = version.Provider + "/" + version.API
		for _, endpoint := range version.Endpoints {
			if endpoint.Evidence == EvidenceConstructed && (endpoint.DocURL == "" || endpoint.CheckedAt == "") {
				return nil, fmt.Errorf("fakeupstream: constructed endpoint %s of %s/%s needs DocURL and CheckedAt",
					endpoint.Key(), version.Provider, version.API)
			}
			if endpoint.Evidence == EvidenceReal && endpoint.Sample == "" {
				return nil, fmt.Errorf("fakeupstream: real endpoint %s of %s/%s names no sample",
					endpoint.Key(), version.Provider, version.API)
			}
		}
		handler, err := version.Handler(server.env)
		if err != nil {
			return nil, fmt.Errorf("fakeupstream: %s/%s: %w", version.Provider, version.API, err)
		}
		server.mux.Handle(version.Prefix+"/", http.StripPrefix(version.Prefix, handler))
	}
	server.mux.HandleFunc("POST "+RenewPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"epoch":%d}`+"\n", server.env.RenewArtifactURLs())
	})
	// #247: the recorded chat requests are readable and clearable from tests
	// and the fake stack without touching a real upstream.
	server.mux.HandleFunc("GET "+ChatRequestsPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, err := json.Marshal(map[string]any{"requests": server.env.ChatRequests()})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(append(body, '\n'))
	})
	server.mux.HandleFunc("DELETE "+ChatRequestsPath, func(w http.ResponseWriter, _ *http.Request) {
		server.env.ResetChatRequests()
		w.WriteHeader(http.StatusNoContent)
	})
	// #752: the picture order of the accepted Meshy multi-image creates is
	// readable and clearable the same way.
	server.mux.HandleFunc("GET "+MultiImageRequestsPath, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		body, err := json.Marshal(map[string]any{"requests": server.env.MultiImageRequests()})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(append(body, '\n'))
	})
	server.mux.HandleFunc("DELETE "+MultiImageRequestsPath, func(w http.ResponseWriter, _ *http.Request) {
		server.env.ResetMultiImageRequests()
		w.WriteHeader(http.StatusNoContent)
	})
	// #629: the stack-wide picture weight (weight.go) is readable, settable
	// and resettable from tests and the fake stack.
	server.mux.HandleFunc("GET "+PictureWeightPath, func(w http.ResponseWriter, _ *http.Request) {
		writePictureWeight(w, server.env.StackPictureWeight())
	})
	server.mux.HandleFunc("PUT "+PictureWeightPath, func(w http.ResponseWriter, r *http.Request) {
		var weight PictureWeight
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&weight); err != nil {
			http.Error(w, "picture weight: "+err.Error(), http.StatusBadRequest)
			return
		}
		if err := server.env.SetPictureWeight(weight); err != nil {
			http.Error(w, "picture weight: "+err.Error(), http.StatusBadRequest)
			return
		}
		writePictureWeight(w, server.env.StackPictureWeight())
	})
	server.mux.HandleFunc("DELETE "+PictureWeightPath, func(w http.ResponseWriter, _ *http.Request) {
		_ = server.env.SetPictureWeight(PictureWeight{})
		w.WriteHeader(http.StatusNoContent)
	})
	// #251: any fake stack can upload one small valid GLB as a model source,
	// so a processing plan checkpoint can be exercised on every fault stack.
	server.mux.HandleFunc("GET "+ModelFixturePath, func(w http.ResponseWriter, _ *http.Request) {
		file, err := ModelFile("glb")
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", file.MediaType)
		_, _ = w.Write(file.Data)
	})
	return server, nil
}

// RenewPath is the control route (outside every version prefix) that starts a new
// artifact URL epoch: see Env.RenewArtifactURLs. It exists for tests and the
// fake's own binary only, like the rest of the package.
const RenewPath = "/fake/control/renew-artifacts"

// ModelFixturePath serves one small valid GLB for tests and the fake stack.
// It is public, read-only, and exists only in the fake upstream.
const ModelFixturePath = "/fake/control/model-fixture"

func writePictureWeight(w http.ResponseWriter, weight PictureWeight) {
	w.Header().Set("Content-Type", "application/json")
	body, _ := json.Marshal(weight)
	_, _ = w.Write(append(body, '\n'))
}

// Versions returns the registered versions.
func (s *Server) Versions() []Version { return append([]Version(nil), s.versions...) }

// Env exposes the shared state to tests.
func (s *Server) Env() *Env { return s.env }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// ArtifactOriginFor is the origin artifact URLs of a response to r carry.
func (e *Env) ArtifactOriginFor(r *http.Request) string {
	if e.ArtifactOrigin != "" {
		return strings.TrimRight(e.ArtifactOrigin, "/")
	}
	return Origin(r)
}

// Origin returns "scheme://host" of the request as the client addressed it, so
// artifact URLs in responses point back at this fake.
func Origin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
