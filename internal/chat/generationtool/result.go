package generationtool

import (
	"strings"

	"github.com/LeXwDeX/Plinth/internal/catalog"
	"github.com/LeXwDeX/Plinth/internal/chat"
	"github.com/LeXwDeX/Plinth/internal/generation"
	"github.com/LeXwDeX/Plinth/internal/moderation"
)

// ResultAssetURLs are the pictures of a finished Task that the tool's Schema
// shows in chat: the assets of the declared roles, through the Schema's URL
// template. A turn and a late approval result use the same projection.
//
// A 3D tool (result_attachment_kind "model") shows only the first matching
// picture: the model's cover. A provider may save more pictures for the same
// Task, such as the 2D picture drawn before modelling; they stay among the
// Task's assets (task detail, download package) but do not join the message,
// the stream's images event or the Agent's vision context.
func ResultAssetURLs(schema catalog.ChatSchema, tool catalog.ChatToolSchema, task generation.Task) []string {
	roles := make(map[string]struct{}, len(tool.ResultAssetRoles))
	for _, role := range tool.ResultAssetRoles {
		roles[role] = struct{}{}
	}
	var result []string
	for _, asset := range task.Assets {
		if _, accepted := roles[asset.Role]; !accepted {
			continue
		}
		result = append(result, strings.NewReplacer(
			"{task_id}", string(task.ID),
			"{asset_id}", string(asset.ID),
		).Replace(schema.Context.AssetURLTemplate))
		if tool.ResultAttachmentKind == chat.AttachmentKindModel {
			break
		}
	}
	return result
}

// MeteredFailureMessage is the Schema text that tells the Agent and the user a credit-metered
// Task failed in a way that must not be resubmitted automatically (for example the upstream
// finished and charged but our storage or integrity check rejected the result). "" when the
// Schema declares no such text for this Offering and failure class.
func MeteredFailureMessage(chat catalog.ChatSchema, metered bool, failure *generation.Failure) string {
	if !metered || failure == nil {
		return ""
	}
	return chat.Presentation.Messages.GenerationFailedMeteredByClass[string(failure.Class)]
}

// LocalizedFailureMessage is FailureMessage with each Schema text passed
// through localize (nil keeps the default locale), followed for a
// content-safety failure by the Schema's reasons template naming what the
// review gave (#35: "safety_violations=[sexual]"), so the Agent can rewrite
// the prompt by it. A failure the upstream answered with an HTTP error opens
// with the Schema's upstream text naming provider (the connection's display
// name), the status and its reason; a class text that guides the Agent
// follows it, the generic failure text is replaced. A metered failure keeps
// its own text. These texts instruct the Agent: a message the person reads
// takes PublicFailureText instead (#1285).
func LocalizedFailureMessage(chat catalog.ChatSchema, provider string, metered bool, failure *generation.Failure, localize func(string) string) string {
	if localize == nil {
		localize = func(text string) string { return text }
	}
	message := FailureMessage(chat, metered, failure)
	if MeteredFailureMessage(chat, metered, failure) == "" {
		if upstream := UpstreamFailureMessage(chat, provider, failure, localize); upstream != "" {
			if message == chat.Presentation.Messages.GenerationFailed {
				return upstream
			}
			return chat.Presentation.Messages.UpstreamHTTPError.Combined(upstream, localize(message), localize)
		}
	}
	return localize(message) +
		contentRejectedReasons(chat.Presentation.Messages, generation.ContentRejectedReasons(failure), localize)
}

// UpstreamFailureMessage is the Schema's upstream HTTP error text for a
// failed Task, the one wording a task card, the Agent's tool result and a
// posted approval result share: "{provider} 网关返回 {status}，原因：{reason}"
// for a failure whose upstream answered an error status, or the unreachable
// text for a connection failure with no answer. Only a failure class the
// Schema lists, or an ambiguous failure, gets it; provider is the display
// name of the Task's connection. "" otherwise, and the caller keeps its text.
// The status is internal evidence the kernel kept; the upstream's own words
// never reach this text.
func UpstreamFailureMessage(chat catalog.ChatSchema, provider string, failure *generation.Failure, localize func(string) string) string {
	if failure == nil {
		return ""
	}
	texts := chat.Presentation.Messages.UpstreamHTTPError
	ambiguous := upstreamFailureAmbiguous(failure)
	if !ambiguous && !texts.Covers(string(failure.Class)) {
		return ""
	}
	if failure.UpstreamStatus >= 400 {
		return texts.Message(provider, failure.UpstreamStatus, localize)
	}
	if failure.Class == generation.FailureTransport && !ambiguous {
		return texts.UnreachableMessage(provider, localize)
	}
	return ""
}

// failureReasonKeyPrefix limits Failure.Reason to the Schema's reason texts, so
// a stored value can never select any other message.
const failureReasonKeyPrefix = "failure.reason."

// PublicFailureReason is the Schema text of the cause the platform named itself
// (Failure.Reason), "" when the failure names none or the Schema has no text
// for it. message reads a content message by key in the reader's locale.
func PublicFailureReason(failure *generation.Failure, message func(key string) string) string {
	if failure == nil || !strings.HasPrefix(failure.Reason, failureReasonKeyPrefix) {
		return ""
	}
	text := message(failure.Reason)
	if text == "" && failure.Reason == generation.FailureReasonCanceledByUserMayCharge {
		// A custom Catalog may lack the optional text (#1413).
		text = message(generation.FailureReasonCanceledByUser)
	}
	return strings.ReplaceAll(text, "{detail}", failure.ReasonArg)
}

// OversizeFailureText is the Schema text of a paid model that is too large to
// save (#1395), "" for any other failure. The Agent reads it in place of the
// class text, which would offer a free fetch that ends the same way.
func OversizeFailureText(failure *generation.Failure, message func(key string) string) string {
	if failure == nil || failure.Reason != generation.FailureReasonModelTooLarge {
		return ""
	}
	return PublicFailureReason(failure, message)
}

// PublicFailureText is the text a person reads for a failure, before
// PublicFailureDetail names the upstream: the platform-named reason, which is
// the whole answer (the class text would only say "input invalid"), else the
// public class text with what a content-safety review objected to. The task
// card and a posted approval result share it; it never instructs the Agent.
func PublicFailureText(chat catalog.ChatSchema, failure *generation.Failure, message func(key string) string, localize func(string) string) string {
	if failure == nil {
		return ""
	}
	if reason := PublicFailureReason(failure, message); reason != "" {
		return reason
	}
	return message("failure."+string(failure.Class)) +
		contentRejectedReasons(chat.Presentation.Messages, generation.ContentRejectedReasons(failure), localize)
}

// MayHaveCharged reports whether the upstream may already have charged for a
// failed Task: the failures TaskFailureReport leaves to the person, a job that
// reports a charge or leaves it open, and a submission whose outcome is unknown.
func MayHaveCharged(chat catalog.ChatSchema, metered bool, failure *generation.Failure) bool {
	return failure != nil && (chargeUnconfirmed(failure) || failureReason(chat, metered, failure) != "")
}

// PublicFailureDetail is a failed Task's public detail (detail, already in
// the reader's locale) with the upstream text: in place of a listed class's
// text, and in front of an ambiguous failure's text, which must keep saying
// the upstream may already have charged (#136). An empty account's class text
// is the reason after the status: upstreams report it with 429 (OpenAI) or 403
// (Tripo, Ark) too, whose own reason says "rate limited, try again later" or
// "no permission" (#1285, #1302).
func PublicFailureDetail(chat catalog.ChatSchema, provider string, failure *generation.Failure, detail string, localize func(string) string) string {
	upstream := UpstreamFailureMessage(chat, provider, failure, localize)
	if upstream == "" {
		return detail
	}
	texts := chat.Presentation.Messages.UpstreamHTTPError
	if upstreamFailureAmbiguous(failure) {
		return texts.Combined(upstream, detail, localize)
	}
	if failure.Class == generation.FailureInsufficientBalance && detail != "" {
		return texts.MessageWithReason(provider, failure.UpstreamStatus, detail, localize)
	}
	return upstream
}

// PublicTaskFailureText is what the person reads when a step's Task failed
// (#1285, #1294): the public text the task card shows for the same failure,
// never the Schema's texts that instruct the Agent (LocalizedFailureMessage). A
// class text does not always say that the provider may already have charged, so
// the Schema's own frame says it; a reason the platform named is the whole
// answer and states it itself. A posted approval result and the task_update
// event of a running turn share it. message and localize read in the reader's
// locale; a nil localize keeps the default one.
func PublicTaskFailureText(chat catalog.ChatSchema, provider string, task generation.Task, message func(key string) string, localize func(string) string) string {
	if localize == nil {
		localize = func(text string) string { return text }
	}
	detail := PublicFailureText(chat, task.Failure, message, localize)
	if detail == "" {
		// A custom Catalog may lack the text of a class the validation does not
		// require (upstream_queue_timeout): the generic text stands for it, and
		// the frame below still says the provider may have charged.
		detail = localize(chat.Presentation.Messages.GenerationFailed)
	}
	if task.Failure == nil {
		return detail
	}
	detail = PublicFailureDetail(chat, provider, task.Failure, detail, localize)
	if PublicFailureReason(task.Failure, message) != "" ||
		!MayHaveCharged(chat, task.Offering.CreditsMetered, task.Failure) {
		return detail
	}
	return ChargedFrame(chat, detail, localize)
}

// ChargedFrame puts the Schema's "may already have been charged" frame around a
// failure's public detail; without a declared frame the detail stands alone.
// The task card uses it for a job that reports a charge (#1329) or leaves it
// open (#1360).
func ChargedFrame(chat catalog.ChatSchema, detail string, localize func(string) string) string {
	frame := chat.PendingApprovals.Messages.FailedMayHaveCharged
	if frame == "" {
		return detail
	}
	return strings.ReplaceAll(localize(frame), "{detail}", detail)
}

// publicFailureText is the text of a failed Task the person reads (#1294).
func (executor *Executor) publicFailureText(command chat.ToolCommand, task generation.Task) string {
	return PublicTaskFailureText(executor.chat, executor.providerNames[task.Offering.AdapterKey], task,
		func(key string) string { return executor.texts.Message(command.Options.Locale, key) },
		executor.localizeText(command))
}

func upstreamFailureAmbiguous(failure *generation.Failure) bool {
	return failure.Ambiguous || failure.Class == generation.FailureSubmissionUnknown
}

// contentRejectedReasons is the Schema's reasons text for a content-safety
// refusal (#35).
func contentRejectedReasons(messages catalog.ChatMessageTexts, reasons []string, localize func(string) string) string {
	return moderation.Explain(messages.ContentRejectedReasons, reasons,
		messages.ContentRejectedReasonLabels, messages.ContentRejectedReasonSeparator, localize)
}

// failureReason is the Schema text that attributes a failure the person must decide on, in the one
// priority both FailureMessage and TaskFailureReport follow: the metered no-auto-retry text, then the
// text of a job that reports a charge (#1329), then the vendor-failure text (#758), then the ambiguous
// text (#136). Empty when none applies.
func failureReason(chat catalog.ChatSchema, metered bool, failure *generation.Failure) string {
	if message := MeteredFailureMessage(chat, metered, failure); message != "" {
		return message
	}
	if message := ChargedFailureMessage(chat, failure); message != "" {
		return message
	}
	if message := VendorFailureMessage(chat, metered, failure); message != "" {
		return message
	}
	return AmbiguousFailureMessage(chat, failure)
}

// FailureMessage is the public text of a failed Task: the attributing text of failureReason (the same
// one TaskFailureReport reports), else the Schema's text for its failure class, else the generic
// failure text.
func FailureMessage(chat catalog.ChatSchema, metered bool, failure *generation.Failure) string {
	if message := failureReason(chat, metered, failure); message != "" {
		return message
	}
	if failure != nil {
		if message := chat.Presentation.Messages.GenerationFailedByClass[string(failure.Class)]; message != "" {
			return message
		}
	}
	return chat.Presentation.Messages.GenerationFailed
}

// TaskFailureReport is the platform's one attribution of a failed Task (#517):
// the actionable category and next action of its failure class (#251), with
// the person's decision required and no retry offered when the Task may
// already have been charged. That is a credit-metered Offering whose class the
// Schema declares a no-auto-retry text for, a vendor failure of a
// credit-metered Offering (#758), a job that reports a charge (#1329), or an
// ambiguous failure (#136).
// A Task the person stopped is reported as that, not as a refusal (#1444).
// The second result is that Schema reason in the default locale, "" for any
// other failure; a Task without a failure has the zero report. The platform
// Agent's primary result and task view and the external MCP all project it.
func TaskFailureReport(chat catalog.ChatSchema, task generation.Task) (generation.FailureReport, string) {
	if task.Failure == nil {
		return generation.FailureReport{}, ""
	}
	if charge, stopped := generation.UserCanceled(task); stopped {
		return generation.UserCanceledReport(charge), ""
	}
	report := generation.ClassifyFailure(task.Failure.Class, task.Failure.Retryable, task.Failure.Ambiguous)
	reason := failureReason(chat, task.Offering.CreditsMetered, task.Failure)
	if reason != "" {
		report.Retryable, report.UserDecisionRequired = false, true
		report.Action = generation.ActionAskUser
	}
	return report, reason
}

// VendorFailureMessage is the Schema text the Agent relays for a vendor
// failure of an Offering that bills in credits that the system does not
// resend (#758): the provider failed on its side, not the input, and whether
// the failed job was charged is not proven (a Tripo task accepted and then
// failed), so a new submission is the person's call and may be charged again.
// The Agent tells the person and does not resubmit on its own. Empty for a
// retryable failure (the upstream did not take the job: 429, a declared 5xx;
// the kernel's own classification stands), any other failure, a free Offering
// (the Agent may retry it) or when the Schema declares no text.
func VendorFailureMessage(chat catalog.ChatSchema, metered bool, failure *generation.Failure) string {
	if !metered || failure == nil || failure.Retryable || !generation.VendorFailure(failure) {
		return ""
	}
	return chat.Presentation.Messages.GenerationFailedVendorMetered
}

// ChargedFailureMessage is the Schema text the Agent relays for a job that
// ended failed and reports it was charged (generation.Failure.Charged, #1329).
// A Catalog without it keeps the shared ambiguous text, which also says a
// charge is possible and a repeat is the person's call. Empty for any other
// failure.
func ChargedFailureMessage(chat catalog.ChatSchema, failure *generation.Failure) string {
	if failure == nil || !failure.Charged {
		return ""
	}
	if message := chat.Presentation.Messages.GenerationFailedCharged; message != "" {
		return message
	}
	return chat.Presentation.Messages.GenerationFailedAmbiguous
}

// ChargedFailureText is ChargedFailureMessage with the cause of the failure and
// its next step (#1343), for the Agent: the public text the task card shows, so
// an empty account is not hidden behind the charge. The class texts that
// instruct the Agent say the step was not run, which a charge contradicts, so
// they are not used here. "" for any other failure, or when the Schema declares
// no generation_failed_charged_reason: the caller keeps its text. message and
// localize are those of PublicTaskFailureText.
func ChargedFailureText(chat catalog.ChatSchema, provider string, metered bool, failure *generation.Failure, message func(key string) string, localize func(string) string) string {
	if localize == nil {
		localize = func(text string) string { return text }
	}
	frame := chat.Presentation.Messages.GenerationFailedChargedReason
	charged := ChargedFailureMessage(chat, failure)
	if frame == "" || charged == "" || MeteredFailureMessage(chat, metered, failure) != "" {
		return ""
	}
	detail := PublicFailureDetail(chat, provider, failure, PublicFailureText(chat, failure, message, localize), localize)
	if detail == "" {
		return ""
	}
	return strings.NewReplacer("{message}", localize(charged), "{detail}", detail).Replace(localize(frame))
}

// AmbiguousFailureMessage is the Schema text the Agent relays for a failure
// whose upstream may already have run and charged (#136), or that timed out
// there without saying whether it charged (#1360; failureReason prefers the
// vendor-failure text for it): the class text, else the shared ambiguous text.
// Empty for any other failure.
func AmbiguousFailureMessage(chat catalog.ChatSchema, failure *generation.Failure) string {
	if failure == nil || !failure.Ambiguous && !failure.ChargeUnconfirmed {
		return ""
	}
	if message := chat.Presentation.Messages.GenerationFailedByClass[string(failure.Class)]; message != "" {
		return message
	}
	return chat.Presentation.Messages.GenerationFailedAmbiguous
}
