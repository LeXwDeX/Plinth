package catalog_test

import (
	"bytes"
	"maps"
	"strings"
	"testing"

	"github.com/LeXwDeX/Plinth/internal/catalog"
)

// The extra-charge denial texts before #870, as the default Catalog declared
// them. A custom CATALOG_FILE copied from that release still carries them.
const (
	preIssue870DeniedExtraCredits = "已拒绝：用 {model} 的这一步没有执行，没有消耗积分。被拒绝的部分包含{label}（{items}）约 {extra} 积分，合计约 {total} 积分。可以减少{label}后重新生成（不含这部分约 {base} 积分），或换一个没有附加费用的模型；告诉我想怎么做，我来安排。"
	preIssue870DeniedNativeExtra  = "已拒绝：{model} 的这一步没有执行。冻结估算包含附加项目（{items}）{extra} {unit}，基础金额 {base} {unit}，合计 {total} {unit}。可重新选择服务并准备新的报价；不会沿用此次批准执行。"
	preIssue870EnExtraCredits     = "Declined: this step with {model} was not run, and no credits were used. The declined part included {label} ({items}) of about {extra} credits, for a total of about {total} credits. You can remove some of the {label} and generate again (about {base} credits without that part), or switch to a model without extra charges. Tell me what you'd like and I'll set it up."
	preIssue870EnNativeExtra      = "Declined: this {model} step was not run. The frozen estimate includes add-ons ({items}) of {extra} {unit}, a base amount of {base} {unit} and a total of {total} {unit}. You can choose a service again and prepare a new quote; this approval will not be reused."
)

func defaultApplication870(t *testing.T) catalog.ApplicationSchema {
	t.Helper()
	product, err := catalog.LoadDefault()
	if err != nil {
		t.Fatal(err)
	}
	return product.Application()
}

// setEnglishField replaces one English field on a copy of the bundle, so the
// loaded Catalog shared by other tests is not changed.
func setEnglishField(app *catalog.ApplicationSchema, path, text string) {
	bundles := maps.Clone(app.Localization.Bundles)
	bundle := bundles["en"]
	bundle.Fields = maps.Clone(bundle.Fields)
	bundle.Fields[path] = text
	bundles["en"] = bundle
	localization := *app.Localization
	localization.Bundles = bundles
	app.Localization = &localization
}

func requireRejected870(t *testing.T, err error, field string, placeholders ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("Catalog accepted a pre-#870 %s", field)
	}
	message := err.Error()
	if !strings.Contains(message, field) {
		t.Fatalf("error %q does not name %s", message, field)
	}
	for _, placeholder := range placeholders {
		if !strings.Contains(message, placeholder) {
			t.Fatalf("error %q does not name the placeholder %s to remove", message, placeholder)
		}
	}
	if strings.Contains(message, "{model}、") || strings.Contains(message, "、{model}") {
		t.Fatalf("error %q lists {model} among the placeholders to remove", message)
	}
}

func TestDeniedExtraTextsRejectPreIssue870Placeholders(t *testing.T) {
	t.Run("credit denial text", func(t *testing.T) {
		app := defaultApplication870(t)
		app.Chat.PendingApprovals.Messages.DeniedExtraCredits = preIssue870DeniedExtraCredits
		requireRejected870(t, catalog.ValidateApplicationSchema(app),
			"pending_approvals.messages.denied_extra_credits", "{label}", "{items}", "{extra}", "{base}", "{total}")
	})
	t.Run("native-quote denial text", func(t *testing.T) {
		app := defaultApplication870(t)
		app.Chat.PendingApprovals.Messages.DeniedNativeExtra = preIssue870DeniedNativeExtra
		requireRejected870(t, catalog.ValidateApplicationSchema(app),
			"pending_approvals.messages.denied_native_extra", "{items}", "{extra}", "{unit}", "{base}", "{total}")
	})
	t.Run("one stale placeholder is enough", func(t *testing.T) {
		app := defaultApplication870(t)
		app.Chat.PendingApprovals.Messages.DeniedNativeExtra = "已拒绝：{model} 的这一步没有执行，合计 {total}。"
		requireRejected870(t, catalog.ValidateApplicationSchema(app),
			"pending_approvals.messages.denied_native_extra", "{total}")
	})
	t.Run("English credit denial text", func(t *testing.T) {
		app := defaultApplication870(t)
		setEnglishField(&app, "chat.pending_approvals.messages.denied_extra_credits", preIssue870EnExtraCredits)
		requireRejected870(t, catalog.ValidateApplicationSchema(app),
			"bundles.en.fields.chat.pending_approvals.messages.denied_extra_credits",
			"{label}", "{items}", "{extra}", "{base}", "{total}")
	})
	t.Run("English native-quote denial text", func(t *testing.T) {
		app := defaultApplication870(t)
		setEnglishField(&app, "chat.pending_approvals.messages.denied_native_extra", preIssue870EnNativeExtra)
		requireRejected870(t, catalog.ValidateApplicationSchema(app),
			"bundles.en.fields.chat.pending_approvals.messages.denied_native_extra",
			"{items}", "{extra}", "{unit}", "{base}", "{total}")
	})
}

// A custom CATALOG_FILE copied from the release before #870 is refused at load
// (the process does not start) instead of sending literal braces to the user.
func TestCatalogFileWithPreIssue870DenialTextsDoesNotLoad(t *testing.T) {
	t.Parallel()
	app := defaultApplication870(t)
	messages := app.Chat.PendingApprovals.Messages
	english := app.Localization.Bundles["en"].Fields
	document := catalog.DefaultDocument()
	for current, old := range map[string]string{
		messages.DeniedExtraCredits:                                     preIssue870DeniedExtraCredits,
		messages.DeniedNativeExtra:                                      preIssue870DeniedNativeExtra,
		english["chat.pending_approvals.messages.denied_extra_credits"]: preIssue870EnExtraCredits,
		english["chat.pending_approvals.messages.denied_native_extra"]:  preIssue870EnNativeExtra,
	} {
		if bytes.Count(document, []byte(`"`+current+`"`)) != 1 {
			t.Fatalf("default Catalog should declare %q exactly once", current)
		}
		document = bytes.Replace(document, []byte(`"`+current+`"`), []byte(`"`+old+`"`), 1)
	}
	_, err := catalog.Load(bytes.NewReader(document))
	requireRejected870(t, err, "pending_approvals.messages.denied_extra_credits", "{label}", "{extra}")
}

func TestDeniedExtraTextsWithOnlyTheModelAreAccepted(t *testing.T) {
	t.Parallel()
	app := defaultApplication870(t)
	if err := catalog.ValidateApplicationSchema(app); err != nil {
		t.Fatalf("default Catalog rejected: %v", err)
	}
	app.Chat.PendingApprovals.Messages.DeniedExtraCredits = "已拒绝：{model} 没有执行。"
	app.Chat.PendingApprovals.Messages.DeniedNativeExtra = "已拒绝：{model} 没有执行，告诉我就重新报价。"
	setEnglishField(&app, "chat.pending_approvals.messages.denied_extra_credits", "Declined: {model} was not run.")
	setEnglishField(&app, "chat.pending_approvals.messages.denied_native_extra", "Declined: {model} was not run; tell me to quote again.")
	if err := catalog.ValidateApplicationSchema(app); err != nil {
		t.Fatalf("new-style denial texts rejected: %v", err)
	}
}
