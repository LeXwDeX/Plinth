package agentconfiguration_test

import (
	"context"
	"errors"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/agentconfiguration"
	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #765: the administration page says how the skipped-Skill notice goes away,
// so these pin what actually clears it. A packaged Skill that no longer passes
// the Schema is carried through a publish (#665), so publishing what the page
// shows keeps the notice; resetting to the presets (Restore revision 0)
// clears it; restoring an older version that still holds the invalid Skill is
// refused and leaves the notice as it was.
func TestSkippedSkillSurvivesPublishAndOnlyResetClearsIt765(t *testing.T) {
	ctx := context.Background()
	retired, err := catalog.RetiredBuiltInSkills()
	if err != nil || len(retired) == 0 {
		t.Fatalf("retired built-in Skills: %v", err)
	}
	id := retired[0].ID
	f := newFollowFixture(t)
	before, err := f.service.Management(ctx)
	if err != nil {
		t.Fatal(err)
	}
	invalid := storeConfiguration(t, f, before.Revision, withSkills(before.Configuration, catalog.SkillSchema{ID: id, Name: "Packaged",
		Category: "category-retired-by-an-upgrade", Prompt: "an older release's prompt of this Skill"}))
	skipped := func(step string) []string {
		t.Helper()
		m, err := f.service.Management(ctx)
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		return m.SkippedSkills
	}
	if got := skipped("stored"); len(got) != 1 || got[0] != id {
		t.Fatalf("skipped after storing = %v, want [%s]", got, id)
	}

	// Publishing what the page shows (the read view, without the skipped Skill) carries it.
	shown, err := f.service.Management(ctx)
	if err != nil {
		t.Fatal(err)
	}
	published, err := f.service.Publish(ctx, shown.Revision, "admin", "publish", shown.Configuration)
	if err != nil {
		t.Fatal(err)
	}
	if got := skipped("published"); len(got) != 1 || got[0] != id {
		t.Fatalf("skipped after publish = %v, want [%s] carried", got, id)
	}

	// Resetting to the presets drops it.
	reset, err := f.service.Restore(ctx, published.Revision, "0", "admin")
	if err != nil {
		t.Fatal(err)
	}
	if got := skipped("reset"); len(got) != 0 {
		t.Fatalf("skipped after reset = %v, want none", got)
	}

	// Restoring the older version that still holds the invalid Skill is refused.
	_, err = f.service.Restore(ctx, reset.Revision, invalid.Revision, "admin")
	if err == nil || errors.Is(err, agentconfiguration.ErrConflict) || errors.Is(err, agentconfiguration.ErrNotFound) {
		t.Fatalf("restoring a version with an invalid packaged Skill: err = %v, want a validation refusal", err)
	}
	latest, err := f.service.Management(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if latest.Revision != reset.Revision || len(latest.SkippedSkills) != 0 {
		t.Fatalf("after refused restore: revision %s skipped %v, want %s and none", latest.Revision, latest.SkippedSkills, reset.Revision)
	}
}
