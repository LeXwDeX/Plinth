package generationtool_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/catalog/catalogtest"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/chat/generationtool"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

func TestFreeProcessingKeepsRequestedTargetFormat(t *testing.T) {
	t.Parallel()
	for _, target := range []string{"FBX", "STL", "gltf", "GLTF"} {
		t.Run(target, func(t *testing.T) {
			h := newProcessingHarness(t, "auto", meshyCatalogTasks)
			// The session has several models and none is selected: a free step does not ask which (#1462).
			h.nothingSelected = true
			product, err := catalog.LoadDefault()
			if err != nil {
				t.Fatal(err)
			}
			legacy, ok := product.Get(catalogtest.TripoFormatConversionID)
			if !ok || legacy.Enabled {
				t.Fatal("default legacy converter must remain disabled")
			}
			h.gateway.product, h.gateway.normalize = product, true
			h.gateway.grantGateway.offering = product.Get
			source := h.gateway.tasks["tripo-1"]
			source.Assets[0].MediaType = "model/gltf-binary"
			h.gateway.tasks[source.ID] = source
			h.gateway.tasks["model-1"].Assets[0].MediaType = "model/gltf-binary"
			// Only the free local converters are in play (the service converters
			// are off), and no route passes the kernel's input check, so only
			// the ordinary Offering order is left (#1048 keeps it from choosing
			// a converter fixed to another format). The check fails for a reason
			// that is not the model's (#1060 skips an Offering only for a
			// refused model), so the ordinary order still decides.
			h.gateway.parameterFixture = func(offering generation.Offering) generation.Offering {
				offering.Enabled = offering.Enabled && strings.HasPrefix(string(offering.ID), "local/")
				return offering
			}
			gateway := &validatingGateway{processingGateway: h.gateway, refuse: map[generation.OfferingID]bool{}, code: generation.ErrInvalidInput}
			for _, offering := range h.gateway.Offerings("format-conversion") {
				gateway.refuse[offering.ID] = true
			}
			config := h.config
			config.Gateway = gateway
			if h.executor, err = generationtool.New(config); err != nil {
				t.Fatal(err)
			}
			result, _ := h.runAs("owner-a", "session-a", "convert_model_format", fmt.Sprintf(`{"source_task_id":"tripo-1","format":%q}`, target),
				[]chat.Message{{Role: "user", Content: "转换格式"}})
			if strings.EqualFold(target, "gltf") {
				// The route provides glTF whatever the case of the request
				// (#1048 review): the fixed target is not a conflict here.
				if result.NoSubmission || len(h.gateway.frozen) != 1 || h.gateway.submitCount != 1 || h.gateway.frozen[0].OfferingID != "local/static-glb/to-gltf" || h.frozenInput(0)["format"] != "gltf" {
					t.Fatalf("declared local target rejected or changed: %+v frozen=%+v", result, h.gateway.frozen)
				}
				return
			}
			h.expectRejected(result, "No available service can convert this model to "+target)
			if _, err := h.gateway.repo.LoadAgentOperation(context.Background(), "owner-a", "session-a", "turn-a", "call-1"); !errors.Is(err, generationtool.ErrOperationNotFound) {
				t.Fatalf("incompatible target created an operation: %v", err)
			}
			databaseURL := url.URL{Scheme: "file", Path: h.databasePath, RawQuery: "mode=ro"}
			db, err := sql.Open("sqlite", databaseURL.String())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			for _, table := range []string{"generation_prepared_inputs", "agent_generation_operations", "execution_grants", "generation_tasks"} {
				var count int
				if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&count); err != nil {
					t.Fatal(err)
				}
				if count != 0 {
					t.Fatalf("target rejection wrote %s: %d", table, count)
				}
			}
		})
	}
}

// validatingGateway adds the kernel's read-only input check to the harness
// gateway; refused Offerings fail it as an untrusted or oversized source would.
type validatingGateway struct {
	*processingGateway
	refuse map[generation.OfferingID]bool
	// code is what a refused Offering fails with; unset it is a refused model
	// (ErrUnsupportedModelInput).
	code      generation.ErrorCode
	validated []generation.OfferingID
}

func (g *validatingGateway) ValidateOfferingInput(_ context.Context, _ generation.OwnerID, offering generation.OfferingID, _ string, input json.RawMessage) error {
	g.validated = append(g.validated, offering)
	var values map[string]any
	if err := json.Unmarshal(input, &values); err != nil || values["source_asset"] == nil {
		return &generation.Error{Code: generation.ErrInvalidInput, Detail: "source missing"}
	}
	if g.refuse[offering] {
		code := g.code
		if code == "" {
			code = generation.ErrUnsupportedModelInput
		}
		return &generation.Error{Code: code, Detail: "refused"}
	}
	return nil
}

// #264: chat picks the format coverage's Schema-ordered glTF route (the
// generated-model package first) after the kernel's own input check, and
// falls back to the ordinary Offering order when that check refuses it.
func TestConvertModelFormatFollowsTheCoverageRouteOrder(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		refuse []generation.OfferingID
		want   generation.OfferingID
		checks []generation.OfferingID
	}{
		{"trusted generated model", nil, "local/generated-glb/to-gltf", []generation.OfferingID{"local/generated-glb/to-gltf"}},
		{"refused by the generated route", []generation.OfferingID{"local/generated-glb/to-gltf"}, "local/static-glb/to-gltf",
			[]generation.OfferingID{"local/generated-glb/to-gltf", "local/static-glb/to-gltf"}},
		// The ordinary order does not pick a route the kernel refused for this
		// model again (#1060): nothing is submitted.
		{"refused by every route", []generation.OfferingID{"local/generated-glb/to-gltf", "local/static-glb/to-gltf"}, "",
			[]generation.OfferingID{"local/generated-glb/to-gltf", "local/static-glb/to-gltf"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := newProcessingHarness(t, "auto", meshyCatalogTasks)
			product, err := catalog.LoadDefault()
			if err != nil {
				t.Fatal(err)
			}
			h.gateway.product, h.gateway.normalize = product, true
			h.gateway.grantGateway.offering = product.Get
			source := h.gateway.tasks["model-1"]
			source.Assets[0].MediaType = "model/gltf-binary"
			h.gateway.tasks[source.ID] = source
			gateway := &validatingGateway{processingGateway: h.gateway, refuse: map[generation.OfferingID]bool{}}
			for _, offering := range test.refuse {
				gateway.refuse[offering] = true
			}
			config := h.config
			config.Gateway = gateway
			if h.executor, err = generationtool.New(config); err != nil {
				t.Fatal(err)
			}
			result, _ := h.run("convert_model_format", `{"source_task_id":"model-1","format":"gltf"}`)
			if test.want == "" {
				if !result.NoSubmission || len(h.gateway.frozen) != 0 || h.gateway.submitCount != 0 {
					t.Fatalf("a refused route was submitted: %+v frozen=%+v", result, h.gateway.frozen)
				}
				// The routes are checked first, in Schema order; the ordinary
				// order's own checks (#1060) follow them.
				if len(gateway.validated) < len(test.checks) || !slices.Equal(gateway.validated[:len(test.checks)], test.checks) {
					t.Fatalf("validated %v; want the routes %v first", gateway.validated, test.checks)
				}
				return
			}
			if result.NoSubmission || len(h.gateway.frozen) != 1 || h.gateway.frozen[0].OfferingID != test.want || h.frozenInput(0)["source_asset"] != "model-1-glb" {
				t.Fatalf("route = %+v frozen=%+v; want %s", result, h.gateway.frozen, test.want)
			}
			if !slices.Equal(gateway.validated, test.checks) {
				t.Fatalf("validated %v; want %v", gateway.validated, test.checks)
			}
		})
	}
	// Another format names no generated route and keeps the ordinary order.
	h := newProcessingHarness(t, "auto", meshyCatalogTasks)
	gateway := &validatingGateway{processingGateway: h.gateway}
	config := h.config
	config.Gateway = gateway
	var err error
	if h.executor, err = generationtool.New(config); err != nil {
		t.Fatal(err)
	}
	h.run("convert_model_format", `{"source_task_id":"model-1","format":"stl"}`)
	if slices.Contains(gateway.validated, "local/generated-glb/to-gltf") {
		t.Fatalf("an STL request tried the glTF package route: %v", gateway.validated)
	}
}
