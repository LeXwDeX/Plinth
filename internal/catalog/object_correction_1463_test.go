package catalog_test

import (
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// #1463: both corrections ship in two languages, say how to go on, and a
// Catalog that lost a placeholder is refused.
func TestShippedObjectCorrections_1463(t *testing.T) {
	app := shippedApplication(t)
	english := app.Localization.Bundles["en"].Fields
	for text, wants := range map[string][]string{
		app.Chat.Processing.RebuildCorrection:         {"还没有提交", "{model}", "retexture_model", "原样再调用一次"},
		app.Chat.Processing.PictureCorrection:         {"还没有提交", "{pictures}", "原样再调用一次"},
		app.Chat.Processing.PartCorrection:            {"还没有提交", "{parts}", "{source}", "原样再调用一次"},
		app.Chat.Processing.SellerCorrection:          {"还没有提交", "{named}", "{requested}", "原样再调用一次"},
		english["chat.processing.seller_correction"]:  {"not submitted", "{named}", "{requested}", "the same arguments"},
		app.Chat.Processing.SplitSource:               {"还没有提交", "{parts}", "{source}", "不要替他选"},
		english["chat.processing.split_source"]:       {"Nothing was submitted", "{parts}", "{source}", "Do not choose"},
		english["chat.processing.part_correction"]:    {"not submitted", "{parts}", "{source}", "the same arguments"},
		english["chat.processing.rebuild_correction"]: {"not submitted", "{model}", "retexture_model", "the same arguments"},
		english["chat.processing.picture_correction"]: {"not submitted", "{pictures}", "the same arguments"},
	} {
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("correction lacks %q: %q", want, text)
			}
		}
	}
	broken := app
	broken.Chat.Processing.RebuildCorrection = "改用加工工具"
	if err := catalog.ValidateApplicationSchema(broken); err == nil || !strings.Contains(err.Error(), "rebuild_correction") {
		t.Errorf("a correction without {model} is accepted: %v", err)
	}
	broken = app
	broken.Chat.Processing.PictureCorrection = "换图"
	if err := catalog.ValidateApplicationSchema(broken); err == nil || !strings.Contains(err.Error(), "picture_correction") {
		t.Errorf("a correction without {pictures} is accepted: %v", err)
	}
	broken = app
	broken.Chat.Processing.PartCorrection = "改用部件 {parts}"
	if err := catalog.ValidateApplicationSchema(broken); err == nil || !strings.Contains(err.Error(), "part_correction") {
		t.Errorf("a correction without {source} is accepted: %v", err)
	}
	broken = app
	broken.Chat.Processing.SellerCorrection = "改用 {named}"
	if err := catalog.ValidateApplicationSchema(broken); err == nil || !strings.Contains(err.Error(), "seller_correction") {
		t.Errorf("a correction without {requested} is accepted: %v", err)
	}
	broken = app
	broken.Chat.Processing.SplitSource = "{source} 要选部件"
	if err := catalog.ValidateApplicationSchema(broken); err == nil || !strings.Contains(err.Error(), "split_source") {
		t.Errorf("a question without {parts} is accepted: %v", err)
	}
}
