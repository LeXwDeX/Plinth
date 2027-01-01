package processing

import "github.com/LeXwDeX/Plinth/internal/generation"

// TaskFailureAttribution is the port through which the caller supplies the
// platform's one attribution of a failed Task (#517, #518): the class report
// overridden by the charge and ambiguity rules the Schema declares. The
// processing package defines it and the Agent tool layer implements it, so a
// plan step and the task view tell the Agent the same next action.
type TaskFailureAttribution func(task generation.Task) generation.FailureReport

// ClassifyStepFailure maps a plan step's stored reason (and, when readable,
// the failed Task's own failure) to the Agent-actionable vocabulary (#251).
// Plan reasons come first because they describe the plan's own rules; an
// ordinary upstream failure falls back to the Task's attribution through
// attribute, or to its bare class when no attribution is wired. Unknown
// internal details never leave this function: the report holds only
// category, action and the public retry flags.
func ClassifyStepFailure(reason string, task *generation.Task, attribute TaskFailureAttribution) generation.FailureReport {
	switch reason {
	case ReasonSourceIncompatible, ReasonSourceExpired, ReasonSourceOverLimit,
		ReasonRetrySourceIncompatible, ReasonRetrySourceExpired, ReasonResumeSourceIncompatible,
		ReasonResumeSourceExpired, ReasonResumeFrozenExpired:
		return generation.FailureReport{Category: generation.CategoryInputInvalid, Action: generation.ActionFixInput}
	case ReasonSubmitRejected:
		return generation.FailureReport{Category: generation.CategoryParameterInvalid, Action: generation.ActionFixParameters}
	case ReasonTaskCanceled:
		if task != nil {
			// Who canceled it is the Task's to say (#1444).
			if charge, stopped := generation.UserCanceled(*task); stopped {
				return generation.UserCanceledReport(charge)
			}
		}
		return generation.FailureReport{Category: generation.CategoryUpstreamRefused, Action: generation.ActionAskUser}
	case ReasonOfferingUnavailable, ReasonPrepareUnavailable:
		return generation.FailureReport{Category: generation.CategoryUpstreamCapacity, Action: generation.ActionRetryLater}
	case ReasonSubmitUnknown, ReasonSubmitUnreconciled, ReasonReconciledAbsent, ReasonReconciledMismatch:
		return generation.FailureReport{Category: generation.CategoryInternal, Action: generation.ActionContactAdmin,
			UserDecisionRequired: true}
	case ReasonCheckpointFailed:
		return generation.FailureReport{Category: generation.CategoryParameterInvalid, Action: generation.ActionFixParameters}
	case ReasonCheckpointUnavailable:
		return generation.FailureReport{Category: generation.CategoryInternal, Action: generation.ActionAskUser}
	case ReasonRetryRefetching:
		return generation.FailureReport{Category: generation.CategoryUpstreamCapacity, Action: generation.ActionRetryLater}
	case ReasonRetryDelivered:
		// Nothing is left to pay for; the person decides how to go on from it.
		return generation.FailureReport{Category: generation.CategoryUpstreamCapacity, Action: generation.ActionAskUser,
			UserDecisionRequired: true}
	case ReasonDeliverySkipped, ReasonEnded, ReasonEndedUnverified:
		// The platform left its own format conversion to the person, or the person
		// ended the plan (#1432).
		return generation.FailureReport{Category: generation.CategoryUpstreamCapacity, Action: generation.ActionAskUser,
			UserDecisionRequired: true}
	case ReasonConsentRequired, ReasonOfferingChanged:
		// A manual-mode step waiting in the processing panel is a normal user
		// decision, not an internal error. So is one whose version or price
		// changed: it goes on only when the person continues it (#1358).
		return generation.FailureReport{Category: generation.CategoryUpstreamCapacity, Action: generation.ActionAskUser,
			UserDecisionRequired: true}
	case ReasonTaskFailed, "":
		if task != nil && task.Failure != nil {
			if attribute != nil {
				return attribute(*task)
			}
			return generation.ClassifyFailure(task.Failure.Class, task.Failure.Retryable, task.Failure.Ambiguous)
		}
		return generation.ClassifyFailure(generation.FailureInternal, false, false)
	}
	return generation.ClassifyFailure(generation.FailureInternal, false, false)
}
