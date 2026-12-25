package executiongrant

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/LeXwDeX/Plinth/internal/approvalpolicy"
	"github.com/LeXwDeX/Plinth/internal/budget"
	"github.com/LeXwDeX/Plinth/internal/harness"
	"github.com/LeXwDeX/Plinth/internal/schema"
)

const HumanBrowser = "human_browser"
const AgentPending = "agent_human_decision"

// AccessKey is the source of a grant a personal access key's call asked for
// (#332), for instance an external MCP client. No person decides it and no
// approval card exists for it: AccessKeyActor approves it, or denies it in
// place. See access_key.go.
const AccessKey = "access_key"

// Delivery is the source of a grant the platform asks for while keeping its own
// delivery promise (#457): a format a generation still owes is converted
// without anyone asking. No person decides it and no approval card exists for
// it, in any approval mode: the automatic completion's own ceiling is the only
// limit, and the 3D step count and the session budget stay untouched. See
// ApproveByPolicyDecision.
const Delivery = "delivery"

// DeliveryActorID is the Principal.ActorID of a delivery grant: the audit must
// read as the platform keeping its promise, never as a person's action.
const DeliveryActorID = "model-delivery"

// DeliveryActor is Grant.DecidedBy of the approval of a delivery grant. A
// person never has this actor ID.
const DeliveryActor = PolicyActorPrefix + "delivery"

// PolicyActorPrefix prefixes Grant.DecidedBy for an approval made by the
// session approval policy instead of a person. A human actor ID never has it.
const PolicyActorPrefix = "policy:"

// StoppedActor is Grant.DecidedBy of an approval that was denied by the system
// because the turn that asked for it was stopped before the approval card was
// detached from the turn. A person never has this actor ID.
const StoppedActor = "system:turn_stopped"

// CancelledByStop reports whether the system denied the grant because its
// trigger turn was stopped before the card was detached.
func (g Grant) CancelledByStop() bool { return g.Status == Denied && g.DecidedBy == StoppedActor }

// TurnEndedActor is Grant.DecidedBy of a three-view card the system denied
// because its trigger turn ended (done or error) or no longer exists without
// having been stopped, so nothing can answer it any more (#765). A card of a
// stopped turn is denied as StoppedActor instead. A person never has this
// actor ID.
const TurnEndedActor = "system:turn_ended"

// ExpiredActor is Grant.DecidedBy of an Agent approval the system denied
// because nobody decided it within the Schema's pending_approvals expiry
// (#665). A person never has this actor ID.
const ExpiredActor = "system:approval_expired"

// ExpiredUndecided reports whether the system denied the grant because its
// approval expired.
func (g Grant) ExpiredUndecided() bool { return g.Status == Denied && g.DecidedBy == ExpiredActor }

// ExpiredGrantStore denies an expired, still pending Agent grant as the system
// (ExpiredActor, audited). A grant that is no longer pending is returned as it
// is, unchanged.
type ExpiredGrantStore interface {
	ExpireExecutionGrant(ctx context.Context, ownerID, requestID string) (Grant, error)
}

// ExpirePending denies a pending Agent grant whose approval expired, so the
// grant's state says what its card says: it can no longer be approved (#665).
// A grant that has not expired, and a store without the capability, are left
// untouched.
func (s Service) ExpirePending(ctx context.Context, grant Grant) (Grant, error) {
	if !s.Expired(grant) {
		return grant, nil
	}
	store, ok := s.Grants.(ExpiredGrantStore)
	if !ok {
		return grant, nil
	}
	return store.ExpireExecutionGrant(ctx, grant.OwnerID, grant.RequestID)
}

// ApprovedByPolicy reports whether the grant was approved by session policy.
func (g Grant) ApprovedByPolicy() bool {
	return strings.HasPrefix(g.DecidedBy, PolicyActorPrefix)
}

// AgentOriginated reports whether the Agent started the step the grant
// authorizes: its own tool step (AgentPending), or a step of a processing plan
// an Agent tool created. Such a plan asks for its steps as browser grants that
// carry the plan's budget eligibility, and only an Agent-created plan's steps
// are ever budget eligible (#120). The Agent's approval rules (extra spend,
// unpriced steps, the recharge guard) apply to all of them (#665).
func (g Grant) AgentOriginated() bool {
	return g.Source == AgentPending || (g.Source == HumanBrowser && g.BudgetEligible)
}

// RechargeGuard names one Task of the session (one the upstream finished before
// one that only may have been charged, the newest of its kind) that failed after the
// upstream charged for it, or may have (#1321), without a result, of the given
// capability, that nothing has answered since (#294); "" when there is none.
// A step the Agent started that would repeat such a Task charges again, so the
// policy never approves it: it waits for a person on its card (#665). offeringID
// is the step's Offering, "" when only the capability is known (a listing hint).
type RechargeGuard func(ctx context.Context, ownerID, sessionID, offeringID, capability string) (string, error)

// CanceledTurnGuard reports whether the person stopped a Task of the session
// since the Agent turn began or since they last approved a step there (#1444).
// The policy then approves no paid step of that turn: the person decides. A
// step that costs nothing is not held.
type CanceledTurnGuard func(ctx context.Context, ownerID, sessionID, turnID, offeringID string) (bool, error)

// TurnCanceled is that guard, false without one or without a turn.
func (s Service) TurnCanceled(ctx context.Context, ownerID, sessionID, turnID, offeringID string) (bool, error) {
	if s.CanceledTurn == nil || turnID == "" {
		return false, nil
	}
	return s.CanceledTurn(ctx, ownerID, sessionID, turnID, offeringID)
}

// SessionApprovedSteps counts the session's grants that a person or the policy
// approved (approved, claimed or bound), delivery grants excluded (#702). It is
// the count the approval mode's checkpoint window is measured against.
type SessionApprovedSteps func(ctx context.Context, ownerID, sessionID string) (int, error)

type continuingSeriesKey struct{}

// ContinuingSeries marks a policy decision made for the next step of a series
// the person already let run: the next view of a three-view group, a bounded 2D
// series (#702). The approval window does not stop such a step, since nothing
// would show its card; its grant still counts toward the window. Every other
// rule of the mode applies as usual.
func ContinuingSeries(ctx context.Context) context.Context {
	return context.WithValue(SeriesView(ctx), continuingSeriesKey{}, true)
}

type seriesViewKey struct{}

// SeriesView marks a policy decision made for one view of a bounded 2D series
// the Agent started (#808), the group's first view included. In the approve
// mode an approved plan still pays for the view when it covers it; a plan that
// does not (the view is off the plan, or the plan is used up) does not stop the
// series: the view follows the mode's own rules, so no grant is left pending on
// a card nobody can reach. A plan decides the views it names; it never takes
// away what the mode would approve anyway.
func SeriesView(ctx context.Context) context.Context {
	return context.WithValue(ctx, seriesViewKey{}, true)
}

func seriesView(ctx context.Context) bool {
	marked, _ := ctx.Value(seriesViewKey{}).(bool)
	return marked
}

func continuingSeries(ctx context.Context) bool {
	marked, _ := ctx.Value(continuingSeriesKey{}).(bool)
	return marked
}

type consentedSeriesKey struct{}

// ConsentedSeries is ContinuingSeries for the strict mode (#808): the caller
// proved that a person approved the group's first step on its card, so the
// later steps of the same group are consented to and the strict mode does not
// ask again for a step a person's own click would spare. It only widens the
// strict mode's capability and cost rule: the recharge guard, the extra-spend
// rule and the unpriced-step rule still apply, and a step outside the series
// (any other grant) is never decided with this mark.
func ConsentedSeries(ctx context.Context) context.Context {
	return context.WithValue(ContinuingSeries(ctx), consentedSeriesKey{}, true)
}

func consentedSeries(ctx context.Context) bool {
	marked, _ := ctx.Value(consentedSeriesKey{}).(bool)
	return marked
}

// Principal is supplied by authenticated server middleware, never decoded from
// the grant request body. Other client sources require a separate identity and
// decision policy before they can use this service.
type Principal struct {
	OwnerID string
	ActorID string
	Source  string
}

type PreparedSnapshot struct {
	NativeQuote      *schema.NativeQuote `json:"native_quote,omitempty"`
	ID               string              `json:"id"`
	OwnerID          string              `json:"owner_id"`
	SessionID        string              `json:"session_id"`
	OfferingID       string              `json:"offering_id"`
	OfferingRevision string              `json:"offering_revision"`
	InputHash        string              `json:"input_hash"`
	Capability       string              `json:"capability"`
	// ExtraCredits is the extra credits the frozen input incurs; a step that
	// incurs some is the person's to approve in manual mode, whatever its
	// capability.
	ExtraCredits int `json:"extra_credits,omitempty"`
	// EstimatedCredits is the server's quote for this frozen input (#103
	// budget). It is part of the input hash; zero on records written before
	// the field existed.
	EstimatedCredits int `json:"estimated_credits,omitempty"`
	// CreditsMetered is true when the Offering bills in credits. With a zero
	// estimate it marks an input the server cannot price; a budget plan must
	// leave that step to a person (#103 review B1).
	CreditsMetered bool `json:"credits_metered,omitempty"`
}

type PreparedReader interface {
	GetExecutionPreparedSnapshot(context.Context, string, string) (PreparedSnapshot, error)
}

type PrepareCommand struct {
	Harness harness.Binding `json:"harness,omitempty"`
	Principal
	SessionID         string
	OfferingID        string
	OfferingRevision  string
	PreparedInputID   string
	PreparedInputHash string
	IdempotencyKey    string
	OperationID       string
	PlanStepID        string
	TriggerTurnID     string
	// BudgetEligible marks a step the Agent started that may be approved by an
	// active production plan instead of a per-step human decision (#103). It
	// is stored with the grant; browser-started steps are never eligible.
	BudgetEligible bool
	// AccessKeyID names the personal access key of a Source AccessKey grant
	// (#332); empty for every other source.
	AccessKeyID string
}

// SessionModeReader returns the owner's approval mode for one of its sessions.
type SessionModeReader interface {
	SessionApprovalMode(ctx context.Context, owner, session string) (string, error)
}

// Service prepares and decides grants. Policy and Modes enable approval by
// session policy; without them every grant waits for a human.
type Service struct {
	Grants   Repository
	Prepared PreparedReader
	Policy   approvalpolicy.Policy
	Modes    SessionModeReader
	// Budgets stores production plans and reservations (#103). Without it the
	// budget mode behaves like manual: every Agent step waits for a person.
	Budgets ProductionBudgetStore
	// PendingTTL is how long an Agent approval stays approvable (Schema
	// chat.pending_approvals.ttl_seconds). Zero means it never expires.
	PendingTTL time.Duration
	// Clock is the time source for expiry; nil means time.Now.
	Clock func() time.Time
	// Recharge is the #294 recharge guard every policy decision of an
	// Agent-originated step consults (three-view views and their continuation,
	// Agent processing-plan steps, #665). Nil means no guard.
	Recharge RechargeGuard
	// SessionPaidSteps counts the session's approved steps for the checkpoint
	// window of the auto and budget modes (#702). Nil means no checkpoint.
	SessionPaidSteps SessionApprovedSteps
	// CanceledTurn holds the paid steps of an Agent turn in which the person
	// stopped a Task (#1444). Nil means no hold.
	CanceledTurn CanceledTurnGuard
}

func (s Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock()
	}
	return time.Now()
}

// ExpiresAt is when a pending Agent approval stops being approvable; the zero
// time when approvals do not expire.
func (s Service) ExpiresAt(g Grant) time.Time {
	if s.PendingTTL <= 0 {
		return time.Time{}
	}
	return g.PendingSince().Add(s.PendingTTL)
}

// ExpiryCutoff is the moment before which a pending Agent approval has already
// expired: one that started waiting at or before it can no longer be approved.
// It is the zero time when approvals do not expire.
func (s Service) ExpiryCutoff() time.Time {
	if s.PendingTTL <= 0 {
		return time.Time{}
	}
	return s.now().Add(-s.PendingTTL)
}

// Expired reports whether an Agent approval waited past the Schema's expiry.
// Only a pending Agent grant can expire; a decided one is never undone.
func (s Service) Expired(g Grant) bool {
	return s.PendingTTL > 0 && g.Source == AgentPending && g.Status == Pending &&
		!s.now().Before(g.PendingSince().Add(s.PendingTTL))
}

func (s Service) Prepare(ctx context.Context, cmd PrepareCommand) (Grant, error) {
	if !cmd.Harness.Valid() || s.Grants == nil || s.Prepared == nil || cmd.OwnerID == "" || cmd.ActorID == "" ||
		(cmd.Source != HumanBrowser && cmd.Source != AgentPending && cmd.Source != AccessKey && cmd.Source != Delivery) ||
		cmd.SessionID == "" || cmd.PreparedInputID == "" {
		return Grant{}, ErrInvalid
	}
	if (cmd.Source == AgentPending && cmd.TriggerTurnID == "") ||
		(cmd.Source != AgentPending && cmd.TriggerTurnID != "") {
		return Grant{}, ErrInvalid
	}
	// The key that asked belongs to an access-key grant and to nothing else;
	// no production plan ever approves such a grant.
	if (cmd.Source == AccessKey) != (cmd.AccessKeyID != "") || (cmd.Source == AccessKey && cmd.BudgetEligible) {
		return Grant{}, ErrInvalid
	}
	// A delivery grant is never budget eligible: its money is the automatic
	// completion's own per-task ceiling, not the session's plan (#457 D7).
	if cmd.Source == Delivery && (cmd.ActorID != DeliveryActorID || cmd.BudgetEligible) {
		return Grant{}, ErrInvalid
	}
	snapshot, err := s.Prepared.GetExecutionPreparedSnapshot(ctx, cmd.OwnerID, cmd.PreparedInputID)
	if err != nil {
		return Grant{}, err
	}
	if snapshot.ID != cmd.PreparedInputID || snapshot.OwnerID != cmd.OwnerID ||
		snapshot.SessionID != cmd.SessionID || snapshot.OfferingID != cmd.OfferingID ||
		snapshot.OfferingRevision != cmd.OfferingRevision || snapshot.InputHash != cmd.PreparedInputHash {
		return Grant{}, ErrConflict
	}
	identity := Identity{
		OwnerID: cmd.OwnerID, SessionID: cmd.SessionID,
		OfferingID: snapshot.OfferingID, OfferingRevision: snapshot.OfferingRevision,
		PreparedInputID: snapshot.ID, PreparedInputHash: snapshot.InputHash,
		IdempotencyKey: cmd.IdempotencyKey, OperationID: cmd.OperationID,
		PlanStepID: cmd.PlanStepID, Harness: cmd.Harness,
	}
	if cmd.Source == AccessKey {
		store, ok := s.Grants.(AccessKeyGrantStore)
		if !ok {
			return Grant{}, ErrInvalid
		}
		return store.PreparePendingForAccessKey(ctx, identity, cmd.AccessKeyID)
	}
	if cmd.BudgetEligible {
		// Budget eligibility is declared by the server-side caller: an Agent
		// step of a chat turn, or a step of an Agent-created processing plan.
		// A browser-started step never sets it.
		store, ok := s.Grants.(BudgetGrantStore)
		if !ok {
			return Grant{}, ErrInvalid
		}
		return store.PreparePendingWithBudget(ctx, identity, cmd.Source, cmd.TriggerTurnID, true)
	}
	return s.Grants.PreparePending(ctx, identity, cmd.Source, cmd.TriggerTurnID)
}

// Decide requires the human's separate action and a server-authenticated
// principal bound to the same owner as the pending request.
func (s Service) Decide(ctx context.Context, principal Principal, requestID string, decision Decision) (Grant, error) {
	if s.Grants == nil || principal.OwnerID == "" || principal.ActorID == "" ||
		principal.Source != HumanBrowser || requestID == "" {
		return Grant{}, ErrInvalid
	}
	g, err := s.Grants.GetExecutionGrant(ctx, principal.OwnerID, requestID)
	if err != nil {
		return Grant{}, err
	}
	if g.OwnerID != principal.OwnerID || (g.Source != HumanBrowser && g.Source != AgentPending) {
		return Grant{}, ErrConflict
	}
	// An expired approval stays refused as expired after the sweep denied it
	// (ExpiredActor, #665).
	if decision == Approve && (s.Expired(g) || g.ExpiredUndecided()) {
		return Grant{}, ErrExpired
	}
	return s.Grants.DecideExecutionGrant(ctx, principal.OwnerID, requestID, principal.ActorID, decision)
}

// ApproveByPolicy approves a pending grant without a human decision when the
// session mode and the frozen step capability allow it. The capability comes
// from the server-held prepared input, never from the caller. Owner, state and
// frozen identity must all match; a grant that needs a human is left pending
// and ErrHumanRequired is returned. A repeated call for a grant already
// approved by the same policy actor returns it unchanged.
func (s Service) ApproveByPolicy(ctx context.Context, ownerID, requestID, mode string) (Grant, error) {
	result, err := s.ApproveByPolicyDecision(ctx, ownerID, requestID, mode)
	return result.Grant, err
}

// ApproveByPolicyDecision is ApproveByPolicy with the budget context the
// Agent's tool result reports (#103): the outcome, why a step was left to a
// person, and the session plan summary that was read. In the internal steps
// mode (#330) a 3D step over the asset's cap comes back as ErrStepCapReached
// with the denied grant: nothing was approved.
func (s Service) ApproveByPolicyDecision(ctx context.Context, ownerID, requestID, mode string) (PolicyResult, error) {
	if s.Grants == nil || s.Prepared == nil || ownerID == "" || requestID == "" {
		return PolicyResult{Grant: Grant{}, Outcome: PolicyOutcomeNone}, ErrInvalid
	}
	normalized := s.Policy.NormalizeMode(mode)
	actor := PolicyActorPrefix + normalized
	grant, err := s.Grants.GetExecutionGrant(ctx, ownerID, requestID)
	if err != nil {
		return PolicyResult{Grant: Grant{}, Outcome: PolicyOutcomeNone}, err
	}
	if grant.OwnerID != ownerID ||
		(grant.Source != HumanBrowser && grant.Source != AgentPending && grant.Source != Delivery) {
		return PolicyResult{Grant: Grant{}, Outcome: PolicyOutcomeNone}, ErrConflict
	}
	// A delivery grant is the platform keeping its own promise (#457 D2): every
	// approval mode decides it here. It is never left to a person (no card), it
	// never counts a 3D step (#330), and it never touches the session budget
	// (D7) — its only limit is the automatic completion's own ceiling.
	if grant.Source == Delivery {
		return s.approveDeliveryPolicy(ctx, grant)
	}
	if grant.Status != Pending {
		if (grant.DecidedBy == actor || grant.ApprovedByBudget()) &&
			(grant.Status == Approved || grant.Status == Claimed || grant.Status == Bound) {
			return PolicyResult{Grant: grant, Outcome: PolicyOutcomeApproved}, nil
		}
		if normalized == approvalpolicy.ModeSteps && grant.StepCapReached() {
			// The steps mode already refused this grant: repeat that answer.
			return PolicyResult{Grant: grant, Outcome: PolicyOutcomeStepCap}, ErrStepCapReached
		}
		return PolicyResult{Grant: grant, Outcome: PolicyOutcomeNone}, ErrState
	}
	snapshot, err := s.Prepared.GetExecutionPreparedSnapshot(ctx, ownerID, grant.PreparedInputID)
	if err != nil {
		return PolicyResult{Grant: grant, Outcome: PolicyOutcomeNone}, err
	}
	if snapshot.ID != grant.PreparedInputID || snapshot.OwnerID != ownerID ||
		snapshot.SessionID != grant.SessionID || snapshot.OfferingID != grant.OfferingID ||
		snapshot.OfferingRevision != grant.OfferingRevision || snapshot.InputHash != grant.PreparedInputHash {
		return PolicyResult{Grant: Grant{}, Outcome: PolicyOutcomeNone}, ErrConflict
	}
	// A step the Agent started that repeats a charged-but-unstored attempt of
	// the session charges again: it is never the policy's to approve, whatever
	// the mode, plan or step setting says (#294, #665).
	held, err := s.rechargeHeld(ctx, grant, snapshot)
	if err != nil {
		return PolicyResult{Grant: grant, Outcome: PolicyOutcomeNone}, err
	}
	if held {
		return PolicyResult{Grant: grant, Outcome: PolicyOutcomeHuman}, ErrHumanRequired
	}
	// Nor is a paid step of a turn in which the person stopped a Task (#1444).
	// The Agent's tools refuse such a step before they ask; this is the same rule
	// for a cancellation that lands in between, and for every other entry.
	if !snapshot.NativeQuote.Zero() {
		canceled, err := s.TurnCanceled(ctx, ownerID, grant.SessionID, grant.TriggerTurnID, snapshot.OfferingID)
		if err != nil {
			return PolicyResult{Grant: grant, Outcome: PolicyOutcomeNone}, err
		}
		if canceled {
			return PolicyResult{Grant: grant, Outcome: PolicyOutcomeHuman}, ErrHumanRequired
		}
	}
	// The internal steps mode decides on its own: nothing waits for a person
	// and the owner's 3D step setting is the only limit (#330).
	if normalized == approvalpolicy.ModeSteps {
		return s.applyStepPolicy(ctx, grant, snapshot)
	}
	// Every window of approved steps of the session, the next step asks a
	// person once, whatever the mode or a plan would decide (#702). Approving
	// it moves the count on, so the window starts again; denying it leaves the
	// count where it is, so the step after it asks again. A continuing series
	// (ContinuingSeries) is counted but not stopped.
	if s.SessionPaidSteps != nil && !continuingSeries(ctx) &&
		(normalized == approvalpolicy.ModeAuto || normalized == approvalpolicy.ModeBudget) {
		approvedSteps, err := s.SessionPaidSteps(ctx, ownerID, grant.SessionID)
		if err != nil {
			return PolicyResult{Grant: grant, Outcome: PolicyOutcomeNone}, err
		}
		if s.Policy.CheckpointDue(normalized, approvedSteps) {
			return PolicyResult{Grant: grant, Outcome: PolicyOutcomeHuman}, ErrHumanRequired
		}
	}
	// A budget-mode Agent step is decided against the approved plan before the
	// per-capability rules. A browser-started step and a grant created before
	// budget eligibility existed still follow manual's rules below.
	humanReason := ""
	var planSummary *budget.Summary
	if normalized == approvalpolicy.ModeBudget && grant.BudgetEligible {
		result, handled, budgetErr := s.applyBudgetPolicy(ctx, grant, snapshot)
		if budgetErr != nil {
			return result, budgetErr
		}
		// A view of a 2D series the plan does not cover (off the plan or used up)
		// follows the mode's rules below instead of waiting on a card (#808).
		skipPlan := handled && result.Outcome == PolicyOutcomeHuman && seriesView(ctx) &&
			s.Policy.SeriesContinuation(normalized, snapshot.Capability) == approvalpolicy.SeriesEveryView &&
			(result.Reason == BudgetReasonOffPlan || result.Reason == BudgetReasonOver)
		if handled && !skipPlan {
			if result.Outcome == PolicyOutcomeHuman {
				return result, ErrHumanRequired
			}
			return result, nil
		}
		// No active plan: the step follows manual's rules. If those leave it to
		// a person, the tool result says why the budget did not decide it. A
		// series view the plan skipped (#808) keeps the plan's own reason.
		humanReason = BudgetReasonNoPlan
		if skipPlan {
			humanReason = result.Reason
		}
		planSummary = result.Budget
	}
	leave, err := s.leftToPerson(ctx, mode, normalized, grant, snapshot)
	if err != nil {
		return PolicyResult{Grant: Grant{}, Outcome: PolicyOutcomeNone}, err
	}
	if leave {
		return PolicyResult{Grant: grant, Outcome: PolicyOutcomeHuman, Reason: humanReason, Budget: planSummary}, ErrHumanRequired
	}
	approved, err := s.Grants.ApproveExecutionGrantByPolicy(ctx, ownerID, requestID, actor)
	if err != nil {
		return PolicyResult{Grant: grant, Outcome: PolicyOutcomeNone}, err
	}
	return PolicyResult{Grant: approved, Outcome: PolicyOutcomeApproved}, nil
}

// rechargeHeld reports whether the #294 recharge guard keeps the step from the
// policy: a step the Agent started that repeats a charged-but-unstored attempt
// of the session charges again (#294, #665).
func (s Service) rechargeHeld(ctx context.Context, grant Grant, snapshot PreparedSnapshot) (bool, error) {
	if !grant.AgentOriginated() || s.Recharge == nil {
		return false, nil
	}
	taskID, err := s.Recharge(ctx, grant.OwnerID, grant.SessionID, snapshot.OfferingID, snapshot.Capability)
	return taskID != "", err
}

// leftToPerson applies the rules that follow a plan's decision (or stand alone
// when no plan decides the step) and reports whether one of them leaves the
// step to a person. ApproveByPolicyDecision decides with it and
// PredictSeriesStep foresees with it, so the two never read different rules. A
// frozen quote that cannot be read is ErrConflict.
func (s Service) leftToPerson(ctx context.Context, mode, normalized string, grant Grant,
	snapshot PreparedSnapshot,
) (bool, error) {
	// In the budget ("approve") mode the policy's per-step credit threshold, when
	// it is positive, cards the expensive processing steps that the capability
	// list does not name (#490); the default Catalog sets it to 0, i.e. off
	// (#799). The estimate is the frozen one the approval card shows.
	// #702: strict asks for every step the Agent starts; a 2D step the person
	// started in the browser (not one of an Agent-created plan) was their own
	// click, which is the consent, so it does not ask a second time.
	consented := normalized == approvalpolicy.ModeManual && grant.Source == HumanBrowser &&
		!grant.AgentOriginated() && s.Policy.StrictSparesPersonClick(snapshot.Capability)
	// #808: the later steps of a group whose first step a person approved are
	// consented to as a whole. The caller proved the consent (ConsentedSeries);
	// only an Agent step of that series the declared strict continuation covers
	// is spared, so a 3D step or an unknown capability still asks.
	if normalized == approvalpolicy.ModeManual && consentedSeries(ctx) && grant.AgentOriginated() &&
		s.Policy.SeriesContinuation(normalized, snapshot.Capability) == approvalpolicy.SeriesAfterFirstApproval {
		consented = true
	}
	if !consented && approvalpolicy.RequiresHumanForCredits(s.Policy, mode, snapshot.Capability, snapshot.EstimatedCredits) {
		return true, nil
	}
	// An Agent step that spends extra credits is the person's to approve in
	// strict mode, even on a capability that is otherwise automatic: the
	// extra part is shown on the approval card and agreed to there. The budget
	// ("approve") mode does not ask for it (#799): only its capability list
	// cards a step.
	extra := snapshot.ExtraCredits > 0
	if snapshot.NativeQuote != nil {
		var err error
		extra, err = snapshot.NativeQuote.HasExtra()
		if err != nil {
			return false, ErrConflict
		}
	}
	// A step of an Agent-created processing plan is the Agent's step too, even
	// though the plan asks for it as a browser grant (#665).
	if grant.AgentOriginated() && approvalpolicy.RequiresHumanForExtraSpend(s.Policy, mode, extra) {
		return true, nil
	}
	// An Agent step the server cannot price (an Offering that bills in credits
	// with no estimate and no native quote) cannot be judged against the manual
	// threshold: a zero estimate is "unknown", not "free", so it waits for a
	// person wherever the threshold applies (#665).
	if grant.AgentOriginated() && snapshot.CreditsMetered && snapshot.EstimatedCredits <= 0 &&
		snapshot.NativeQuote == nil && s.Policy.ManualCreditsThreshold > 0 &&
		normalized != approvalpolicy.ModeAuto {
		return true, nil
	}
	return false, nil
}

// ContinuationBasis says what lets the server submit the next step of a series
// (the views of a three-view group) without a person.
type ContinuationBasis string

const (
	// ContinuationNone: every step waits for a person.
	ContinuationNone ContinuationBasis = ""
	// ContinuationBudget: the approve mode (the Schema's "budget" mode) lets a
	// 2D series go on; its views are decided by the mode's own rules (an
	// approved plan or the policy) and only count toward the checkpoint window.
	ContinuationBudget ContinuationBasis = "budget"
	// ContinuationAuto: the session approves every paid step by itself (the auto
	// mode), so the next step is exactly what a person clicking it would start.
	ContinuationAuto ContinuationBasis = "auto"
	// ContinuationConsent: the strict mode lets the later steps of a group go on
	// once a person approved the group's first step on its card. The mode only
	// says the series may go on; the caller proves the approval (ConsentedSeries).
	ContinuationConsent ContinuationBasis = "consent"
)

// Continuation is the basis on which a series of count steps of the capability
// continues without a person (#808). The Schema declares it per mode
// (approval_policy.series_continuation): the auto and approve modes go on with
// every later view, only counting them toward the checkpoint window; the strict
// mode goes on after the person approved the group's first step. A missing mode
// reader, a mode without a declaration, and a capability the mode itself asks a
// person for answer none.
func (s Service) Continuation(ctx context.Context, ownerID, sessionID, capability, offeringID string,
	count int,
) (ContinuationBasis, error) {
	if ownerID == "" || sessionID == "" || capability == "" || count < 1 || s.Modes == nil {
		return ContinuationNone, nil
	}
	mode, err := s.Modes.SessionApprovalMode(ctx, ownerID, sessionID)
	if err != nil {
		return ContinuationNone, err
	}
	normalized := s.Policy.NormalizeMode(mode)
	switch s.Policy.SeriesContinuation(normalized, capability) {
	case approvalpolicy.SeriesEveryView:
		if normalized == approvalpolicy.ModeAuto {
			return ContinuationAuto, nil
		}
		return ContinuationBudget, nil
	case approvalpolicy.SeriesAfterFirstApproval:
		return ContinuationConsent, nil
	}
	return ContinuationNone, nil
}

// PlanLimitsSeries reports whether the session's approved plan names the
// capability but reserves fewer than count steps of it (#808). A group the plan
// pays for does not grow past the plan: the optional right view of a four-view
// request is left to the person on the card when the plan only covers the
// required views. A session without an active plan, and a plan that does not
// list the capability at all, leave the series as the mode declares it.
func (s Service) PlanLimitsSeries(ctx context.Context, ownerID, sessionID, capability, offeringID string,
	count int,
) (bool, error) {
	if s.Budgets == nil || ownerID == "" || sessionID == "" {
		return false, nil
	}
	summary, found, err := s.Budgets.ProductionBudgetSummary(ctx, ownerID, sessionID)
	if err != nil || !found {
		return false, err
	}
	if summary.State != budget.StateActive && summary.State != budget.StateExhausted {
		return false, nil
	}
	return summary.Plan.ListsCapability(capability) && !summary.Plan.Covers(capability, offeringID, count), nil
}

// ApplyPolicy looks up the session approval mode and approves the grant by
// policy when no human is required. Every grant creation site calls it right
// after Prepare. A grant that is not pending, or that needs a human, is
// returned unchanged without error. A failed mode lookup is an error: the
// caller must not guess a mode.
func (s Service) ApplyPolicy(ctx context.Context, grant Grant) (Grant, error) {
	result, err := s.ApplyPolicyDecision(ctx, grant)
	return result.Grant, err
}

// ApplyPolicyDecision is ApplyPolicy with the budget context of the decision
// (#103). Budget reasons come back with a nil error when the grant was left
// pending for a human; a real failure comes back with the error.
func (s Service) ApplyPolicyDecision(ctx context.Context, grant Grant) (PolicyResult, error) {
	if grant.Status != Pending || s.Modes == nil {
		return PolicyResult{Grant: grant, Outcome: PolicyOutcomeNone}, nil
	}
	mode, err := s.Modes.SessionApprovalMode(ctx, grant.OwnerID, grant.SessionID)
	if err != nil {
		return PolicyResult{Grant: grant, Outcome: PolicyOutcomeNone}, err
	}
	result, err := s.ApproveByPolicyDecision(ctx, grant.OwnerID, grant.RequestID, mode)
	if err == nil {
		return result, nil
	}
	if errors.Is(err, ErrHumanRequired) {
		result.Grant = grant
		return result, nil
	}
	if errors.Is(err, ErrStepCapReached) {
		// The steps mode refused the step: the denied grant is the answer, and
		// no card follows.
		return result, nil
	}
	return PolicyResult{Grant: grant, Outcome: PolicyOutcomeNone, Reason: result.Reason, Budget: result.Budget}, err
}

// approveDeliveryPolicy approves a delivery grant with no human decision, in
// every approval mode. It rechecks the frozen identity the same way the mode
// policies do, so a grant whose prepared input no longer matches is a conflict
// rather than an approval, and it records the delivery actor so the audit says
// who let the platform spend.
func (s Service) approveDeliveryPolicy(ctx context.Context, grant Grant) (PolicyResult, error) {
	if grant.Status != Pending {
		if grant.Status == Approved && grant.DecidedBy == DeliveryActor {
			return PolicyResult{Grant: grant, Outcome: PolicyOutcomeApproved}, nil
		}
		return PolicyResult{Grant: Grant{}, Outcome: PolicyOutcomeNone}, ErrState
	}
	snapshot, err := s.Prepared.GetExecutionPreparedSnapshot(ctx, grant.OwnerID, grant.PreparedInputID)
	if err != nil {
		return PolicyResult{Grant: Grant{}, Outcome: PolicyOutcomeNone}, err
	}
	if snapshot.ID != grant.PreparedInputID || snapshot.OwnerID != grant.OwnerID ||
		snapshot.SessionID != grant.SessionID || snapshot.OfferingID != grant.OfferingID ||
		snapshot.OfferingRevision != grant.OfferingRevision || snapshot.InputHash != grant.PreparedInputHash {
		return PolicyResult{Grant: Grant{}, Outcome: PolicyOutcomeNone}, ErrConflict
	}
	approved, err := s.Grants.ApproveExecutionGrantByPolicy(ctx, grant.OwnerID, grant.RequestID, DeliveryActor)
	if err != nil {
		return PolicyResult{Grant: Grant{}, Outcome: PolicyOutcomeNone}, err
	}
	return PolicyResult{Grant: approved, Outcome: PolicyOutcomeApproved}, nil
}
