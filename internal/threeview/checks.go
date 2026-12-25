package threeview

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/imageinspect"
	"github.com/LeXwDeX/Plinth/internal/skillrun"
)

// measuredView is one view's picture read for the consistency decision: its
// geometry report and, when the Schema compares appearance, its look. When the
// Schema compares appearance the reading is by outline (#826); distance is the
// same picture read by the colour-distance rule, and fellBack says the outline
// could not be trusted for this picture, so report and appearance already are
// the distance reading.
type measuredView struct {
	report     imageinspect.Report
	appearance imageinspect.Appearance
	distance   *measuredView
	fellBack   bool
}

// byOneRule returns two views to be compared with each other read by one rule:
// by outline when both outlines hold, else both by colour distance, so a view
// whose backdrop made the outline fall back is never set against another
// view's outline (#826).
func byOneRule(reference, candidate measuredView) (measuredView, measuredView) {
	if (reference.fellBack || candidate.fellBack) && reference.distance != nil && candidate.distance != nil {
		return *reference.distance, *candidate.distance
	}
	return reference, candidate
}

// viewCheck is one check of the decision. Partner is the label of the other
// view a mirror check compared the picture with.
type viewCheck struct {
	imageinspect.Check
	Partner string
}

// viewChecks lists the automatic checks of one finished view (#243, #283). The
// front view has no reference: it must be a visible subject on a plain
// background, in as many pieces as the Schema allows. These are the facts the
// 3D input gate reads, but when the Schema compares appearance the subject is
// found by outline (#826) while the gate keeps the colour-distance rule, so a
// pale subject the check accepts can still read differently at the gate. A
// later view is compared with the accepted front view (geometry, then dominant
// colours and detached parts), and with the view opposite to it when that one
// is already accepted (mirrored silhouettes). The subject share is compared
// only on the views consistency.subject_size_views names (#1242).
func (s *Service) viewChecks(ctx context.Context, owner generation.OwnerID, run skillrun.Run,
	step skillrun.Step,
) ([]viewCheck, error) {
	consistency := s.consistencyForRecipe(run.RecipeID)
	candidate, err := s.measure(ctx, owner, step, step.OutputAssetID, consistency)
	if err != nil {
		return nil, err
	}
	if step.Spec.SourceStepKey == "" {
		return s.frontChecks(candidate.report, consistency), nil
	}
	sourceIndex := stepIndexByKey(run, step.Spec.SourceStepKey)
	if sourceIndex < 0 {
		return nil, skillrun.ErrConflict
	}
	source := run.Steps[sourceIndex]
	sourceAsset, ready := acceptedAsset(source)
	if !ready {
		return nil, skillrun.ErrConflict
	}
	reference, err := s.measure(ctx, owner, source, sourceAsset, consistency)
	if err != nil {
		return nil, err
	}
	compared, against := byOneRule(reference, candidate)
	// The subject share is compared only on the views the Schema declares to
	// show the front's outline (#1242): a side view of a flat subject is a thin
	// strip, and no redraw changes that.
	subjectDelta := 0.0
	if slices.Contains(consistency.SubjectSizeViews, step.Spec.Key) {
		subjectDelta = consistency.MaxSubjectRatioDelta
	}
	// The outline height is compared on the declared views, every later view when
	// none is (#1429): in a perspective view it follows the camera.
	maxHeightDelta := consistency.MaxBBoxHeightDelta
	if views := consistency.SilhouetteHeightViews; len(views) > 0 && !slices.Contains(views, step.Spec.Key) {
		maxHeightDelta = 0
	}
	checks := wrapChecks(imageinspect.Compare(compared.report, against.report, imageinspect.Consistency{
		MaxSubjectRatioDelta: subjectDelta,
		MaxBackgroundSpread:  consistency.MaxBackgroundSpread,
		MaxBBoxHeightDelta:   maxHeightDelta,
	}), "")
	// A later view is the same subject again, so it must be complete inside the
	// frame, as the front view is (#409). This reads the view alone, so its own
	// reading stands.
	checks = append(checks, viewCheck{Check: imageinspect.EdgeCheck(candidate.report)})
	if !s.comparesAppearance(consistency) {
		return checks, nil
	}
	checks = append(checks, wrapChecks(imageinspect.CompareAppearance(compared.appearance, against.appearance,
		imageinspect.AppearanceLimits{
			MaxPaletteDistance: consistency.Appearance.Palette.MaxDistance,
			MaxPartCountDelta:  consistency.Appearance.Parts.MaxCountDelta,
		}), "")...)
	mirror, err := s.mirrorChecks(ctx, owner, run, step, source, reference, candidate, consistency)
	if err != nil {
		return nil, err
	}
	return append(checks, mirror...), nil
}

// frontChecks are the checks of a view that has no earlier view to follow.
func (s *Service) frontChecks(report imageinspect.Report, consistency catalog.ChatThreeViewConsistencySchema) []viewCheck {
	checks := report.Review(imageinspect.Checklist{
		RequirePlainBackground: consistency.MaxBackgroundSpread > 0,
		MaxBackgroundSpread:    consistency.MaxBackgroundSpread,
		MinSubjectRatio:        0.01,
		MaxComponents:          consistency.Front.MaxComponents,
		RequireEdgeClear:       true,
	})
	if consistency.Front.MinMainComponentRatio > 0 {
		checks = append(checks, imageinspect.MainComponentCheck(report, consistency.Front.MinMainComponentRatio))
	}
	return wrapChecks(checks, "")
}

// mirrorChecks compare the view with the view opposite to it for every pair
// the Schema names. The opposite view must already be accepted (or replaced by
// the person); an optional view that was never made, or one still waiting, is
// skipped. The front view the candidate was measured against is not read twice.
func (s *Service) mirrorChecks(ctx context.Context, owner generation.OwnerID, run skillrun.Run, step, source skillrun.Step,
	reference, candidate measuredView, consistency catalog.ChatThreeViewConsistencySchema,
) ([]viewCheck, error) {
	var checks []viewCheck
	for _, pair := range consistency.Appearance.Mirror.Pairs {
		if len(pair.Views) != 2 {
			continue
		}
		var partnerKey string
		switch step.Spec.Key {
		case pair.Views[0]:
			partnerKey = pair.Views[1]
		case pair.Views[1]:
			partnerKey = pair.Views[0]
		default:
			continue
		}
		index := stepIndexByKey(run, partnerKey)
		if index < 0 {
			continue
		}
		partner := run.Steps[index]
		asset, ready := acceptedAsset(partner)
		if !ready {
			continue
		}
		view := reference
		if partner.Spec.Key != source.Spec.Key {
			var err error
			if view, err = s.measure(ctx, owner, partner, asset, consistency); err != nil {
				return nil, err
			}
		}
		label := partner.Spec.Label
		if label == "" {
			label = partner.Spec.Key
		}
		partnerView, candidateView := byOneRule(view, candidate)
		checks = append(checks, wrapChecks(imageinspect.CompareMirror(partnerView.appearance, candidateView.appearance,
			imageinspect.MirrorLimits{MinOverlap: pair.MinOverlap, MaxOrientationMargin: pair.MaxOrientationMargin}), label)...)
	}
	return checks, nil
}

// acceptedAsset is the picture that stands for a finished view: the one the
// person put in its place, else the accepted output. A view that is not
// finally usable has none.
func acceptedAsset(step skillrun.Step) (generation.AssetID, bool) {
	if step.ReplacementAssetID != "" {
		return step.ReplacementAssetID, true
	}
	if step.Phase == skillrun.OutputReady && step.Review == skillrun.Accepted && step.OutputAssetID != "" {
		return step.OutputAssetID, true
	}
	return "", false
}

func wrapChecks(checks []imageinspect.Check, partner string) []viewCheck {
	wrapped := make([]viewCheck, 0, len(checks))
	for _, check := range checks {
		wrapped = append(wrapped, viewCheck{Check: check, Partner: partner})
	}
	return wrapped
}

// comparesAppearance reports whether the declared consistency bounds compare
// what the views look like at all; without them no picture is decoded beyond
// its geometry report.
func (s *Service) comparesAppearance(consistency catalog.ChatThreeViewConsistencySchema) bool {
	appearance := consistency.Appearance
	return appearance.SubjectThreshold > 0 &&
		(appearance.Palette.MaxDistance > 0 || appearance.Parts.MaxCountDelta > 0 || len(appearance.Mirror.Pairs) > 0)
}

func (s *Service) appearanceOptions(consistency catalog.ChatThreeViewConsistencySchema) imageinspect.AppearanceOptions {
	appearance := consistency.Appearance
	return imageinspect.AppearanceOptions{
		SubjectThreshold:     appearance.SubjectThreshold,
		OutlineThreshold:     appearance.SilhouetteThreshold,
		PaletteColours:       appearance.Palette.Colours,
		PaletteMinShare:      appearance.Palette.MinShare,
		PaletteMergeDistance: appearance.Palette.MergeDistance,
		PartMinShare:         appearance.Parts.MinShare,
		NormalizedSide:       appearance.Mirror.NormalizedSide,
	}
}

// measure reads one view's picture: a generated Task output, or the input
// asset the person put in its place.
func (s *Service) measure(ctx context.Context, owner generation.OwnerID, step skillrun.Step,
	assetID generation.AssetID, consistency catalog.ChatThreeViewConsistencySchema,
) (measuredView, error) {
	data, err := s.assetData(ctx, owner, step, assetID)
	if err != nil {
		return measuredView{}, err
	}
	limits := imageinspect.Limits{MaxBytes: s.review.Limits.MaxBytes, MaxPixels: s.review.Limits.MaxPixels}
	if !s.comparesAppearance(consistency) {
		report, err := imageinspect.Inspect(data, limits)
		if err != nil {
			return measuredView{}, err
		}
		return measuredView{report: report}, nil
	}
	// The views of one subject are compared by outline, so a pale subject on a
	// light backdrop is as whole as its high-contrast accessories (#826): the
	// geometry report and the appearance read the same outline mask. The
	// distance reading is kept for comparisons with a view whose outline fell
	// back (byOneRule).
	reading, err := imageinspect.MeasureOutline(data, limits, s.appearanceOptions(consistency))
	if err != nil {
		return measuredView{}, err
	}
	return measuredView{
		report: reading.Report, appearance: reading.Appearance, fellBack: reading.FellBack,
		distance: &measuredView{report: reading.DistanceReport, appearance: reading.DistanceAppearance},
	}, nil
}

// assetData reads the bytes of one view's picture, within the review limits.
func (s *Service) assetData(ctx context.Context, owner generation.OwnerID, step skillrun.Step,
	assetID generation.AssetID,
) ([]byte, error) {
	if assetID == "" {
		return nil, skillrun.ErrConflict
	}
	var body io.ReadCloser
	if step.ReplacementAssetID != "" && step.ReplacementAssetID == assetID {
		_, opened, err := s.assets.OpenOwned(ctx, owner, assetID)
		if err != nil {
			return nil, err
		}
		body = opened
	} else {
		content, err := s.assets.OpenAsset(ctx, owner, step.TaskID, assetID)
		if err != nil {
			return nil, err
		}
		body = content.Body
	}
	if body == nil {
		return nil, fmt.Errorf("threeview: asset %s has no reader", assetID)
	}
	defer body.Close()
	var reader io.Reader = body
	if limit := s.review.Limits.MaxBytes; limit > 0 {
		reader = io.LimitReader(body, limit+1)
	}
	return io.ReadAll(reader)
}

// reasonText words one failed check with the Schema's reason for it. A check
// the Schema has no words for is reported by its name and measurement.
func (s *Service) reasonText(check viewCheck, consistency catalog.ChatThreeViewConsistencySchema) string {
	template := consistency.Reasons[check.Name]
	if template == "" {
		return check.Name + " (" + check.Actual + ")"
	}
	return strings.NewReplacer("{actual}", check.Actual, "{expected}", check.Expected,
		"{partner}", check.Partner).Replace(template)
}

// findingsText words stored findings with the Schema's reasons, joined by its
// separator.
func (s *Service) findingsText(findings []skillrun.ReviewFinding,
	consistency catalog.ChatThreeViewConsistencySchema,
) string {
	parts := make([]string, 0, len(findings))
	for _, finding := range findings {
		parts = append(parts, s.reasonText(viewCheck{Check: imageinspect.Check{Name: finding.Check,
			Actual: finding.Actual, Expected: finding.Expected}, Partner: finding.Partner}, consistency))
	}
	separator := consistency.ReasonSeparator
	if separator == "" {
		separator = "; "
	}
	return strings.Join(parts, separator)
}
