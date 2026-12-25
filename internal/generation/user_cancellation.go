package generation

// UserCancellation is what the kernel could prove about the charge when a
// person stopped a Task (#1444). It is frozen in Failure.UserCancellation by
// the cancellation itself, from the same judgment that picks its public text
// (canceledReason, stoppedCharge), so every reader says the same.
type UserCancellation string

const (
	// UserCanceledUncharged: nothing that costs anything was submitted.
	UserCanceledUncharged UserCancellation = "none"
	// UserCanceledMayBeCharged: the provider has the job, or may have it.
	UserCanceledMayBeCharged UserCancellation = "possible"
	// UserCanceledCharged: the provider finished the job or reported its charge.
	UserCanceledCharged UserCancellation = "charged"
)

// UserCanceled reports whether a person stopped the Task, and what that cost. A
// Task the provider ended as canceled is not one. A Task canceled before the
// judgment was stored reads as possibly charged, which claims less, unless its
// Offering costs nothing.
func UserCanceled(task Task) (UserCancellation, bool) {
	if task.State != TaskCanceled || task.Failure == nil {
		return "", false
	}
	switch task.Failure.Reason {
	case FailureReasonCanceledByUser, FailureReasonCanceledByUserMayCharge:
	default:
		return "", false
	}
	if task.Failure.UserCancellation != "" {
		return task.Failure.UserCancellation, true
	}
	if FreeOffering(task.Offering) {
		return UserCanceledUncharged, true
	}
	return UserCanceledMayBeCharged, true
}

// FreeOffering reports whether the Offering says that it charges nothing: a
// declared cost of zero, or a declared price of zero from a metered provider.
func FreeOffering(offering Offering) bool {
	return declaredFree(offering) || offering.NativePricing != nil && offering.NativePricing.Free()
}
