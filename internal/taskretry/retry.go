// Package taskretry starts a new task from the frozen input of a failed one.
//
// A retry is not a back door around approval or idempotency. It runs the same
// kernel path as any other paid step: PrepareInput freezes the original task's
// input again, an ExecutionGrant is prepared and approved by the session's
// approval mode (or waits for a person), and SubmitPrepared creates the Task.
// The idempotency key is derived from the original task, so repeating the
// request can never create a second task for the same failure.
//
// A failed upstream refetch (#295) submitted nothing of its own: its retry is
// the retry of the failed task it read (#1348), under that task's rules, frozen
// input and key.
package taskretry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/LeXwDeX/Plinth/internal/executiongrant"
	"github.com/LeXwDeX/Plinth/internal/generation"
)

var (
	// ErrNotFound: the task is not the caller's, or does not exist.
	ErrNotFound = errors.New("taskretry: task not found")
	// ErrNotRetryable: the task did not fail, the failure is not the person's
	// to retry (generation.UserRetryable: neither retryable nor the vendor's),
	// or the failure is ambiguous (the upstream may already have taken the job).
	ErrNotRetryable = errors.New("taskretry: task is not retryable")
	// ErrRefetching: the result is being fetched again for free (#1356). A paid
	// retry may start only once that ended without delivering it.
	ErrRefetching = errors.New("taskretry: the result is being fetched again")
	// ErrInProgress: this failure's retry is already being started or waits for
	// a decision that was prepared earlier.
	ErrInProgress = errors.New("taskretry: retry already in progress")
	// ErrDeclined: the person declined the retry of this failure. The key of a
	// declined retry cannot be reused, so this failure is not retried again.
	ErrDeclined = errors.New("taskretry: retry was declined")
	// ErrInvalid: the request or the wiring is incomplete.
	ErrInvalid = errors.New("taskretry: invalid request")
)

// Kernel is the task kernel as the retry needs it.
type Kernel interface {
	GetScoped(context.Context, generation.TaskListScope, generation.TaskID) (generation.Task, error)
	LookupByIdempotency(context.Context, generation.OwnerID, string) (generation.Task, error)
	PrepareInput(context.Context, generation.PrepareInputCommand) (generation.PreparedInput, error)
	GetPreparedInput(context.Context, generation.OwnerID, generation.PreparedInputID) (generation.PreparedInput, error)
	SubmitPrepared(context.Context, generation.SubmitPreparedCommand) (generation.Accepted, error)
	// PreparedStale reports an input frozen under an older Catalog, which the
	// kernel refuses to submit (#1358).
	PreparedStale(generation.PreparedInput) bool
	// SessionRefetchSources maps each refetch Task of the session to its source.
	SessionRefetchSources(context.Context, generation.OwnerID, string) (map[generation.TaskID]generation.TaskID, error)
}

// Grants prepares an ExecutionGrant and applies the session approval mode.
type Grants interface {
	Prepare(context.Context, executiongrant.PrepareCommand) (executiongrant.Grant, error)
	ApplyPolicy(context.Context, executiongrant.Grant) (executiongrant.Grant, error)
	// RetireKey makes a key unusable; only Denied proves that no Task has it.
	RetireKey(ctx context.Context, owner string, key string) (executiongrant.Status, error)
}

// Origin is what the bound grant of a task records about its admission.
type Origin struct {
	// PreparedInputID is the frozen input the task was admitted with, "" for a
	// task without a bound grant (an older task).
	PreparedInputID string
	// PlanStepID is set when the task was one step of a processing plan or a
	// skill run. Such a task is retried through its plan or run, which owns
	// the step's state and delivers its result; a standalone retry would be a
	// paid task whose output reaches neither.
	PlanStepID string
}

// Origins finds the admission of a task, so the retry keeps its scene or
// render-manifest context and refuses a task that belongs to a plan step.
type Origins interface {
	PreparedInputOf(ctx context.Context, owner string, task string) (Origin, error)
	// GrantByKey returns the grant that carries an idempotency key, if any.
	GrantByKey(ctx context.Context, owner string, key string) (executiongrant.Grant, bool, error)
}

// Config wires the service. OperationID must be the identity the standalone
// task endpoint uses for a prepared input, so a decision made through it matches.
type Config struct {
	Kernel      Kernel
	Grants      Grants
	Origins     Origins
	OperationID func(generation.PreparedInputID) string
}

type Service struct {
	config Config
	// guard serializes retries of one failed task inside this process.
	guard sync.Map
}

func New(config Config) (*Service, error) {
	if config.Kernel == nil || config.Grants == nil || config.OperationID == nil {
		return nil, ErrInvalid
	}
	return &Service{config: config}, nil
}

// Result says what the retry did.
type Result struct {
	// TaskID is set once the new task exists (created now or found again).
	TaskID   string
	Replayed bool
	// Waiting is set when a person must decide before the task is created. The
	// caller finishes with the ordinary grant decision and task submit using
	// these values.
	Waiting *Waiting
}

type Waiting struct {
	PreparedInputID string
	RequestID       string
	IdempotencyKey  string
	// Price is what the decision approves; PriceChanged says that it is not the
	// one the person last knew.
	Price        generation.StepPrice
	PriceChanged bool
}

const keyPrefix = "retry-"

// IdempotencyKey derives the key of the retry of one task. It depends only on
// the failed task, so every request for the same failure shares it.
func IdempotencyKey(task generation.TaskID) string {
	sum := sha256.Sum256([]byte(task))
	return keyPrefix + hex.EncodeToString(sum[:16])
}

// Retry starts the retry of one failed task of the principal's owner.
func (s *Service) Retry(ctx context.Context, principal executiongrant.Principal, id string) (Result, error) {
	if principal.OwnerID == "" || principal.ActorID == "" || principal.Source != executiongrant.HumanBrowser || strings.TrimSpace(id) == "" {
		return Result{}, ErrInvalid
	}
	owner := generation.OwnerID(principal.OwnerID)
	original, err := s.config.Kernel.GetScoped(ctx, generation.OwnTasks(owner), generation.TaskID(id))
	if err != nil {
		if isCode(err, generation.ErrNotFound) {
			return Result{}, ErrNotFound
		}
		return Result{}, err
	}
	if original.OwnerID != owner {
		return Result{}, ErrNotFound
	}
	// The person's one-step retry follows UserRetryable, not the kernel's own
	// Retryable: a vendor failure the system does not resend is still the
	// person's to retry, through the approval mode below (#758).
	if original.State != generation.TaskFailed || !generation.UserRetryable(original.Failure) ||
		original.SessionID == "" {
		return Result{}, ErrNotRetryable
	}
	// source is the task whose step runs again: a refetch stands for the failed
	// task it read, so the two cards of one failure share one paid retry.
	source, refetching := original.ID, false
	if outlook := original.RetryOutlook; outlook != nil {
		refetching = outlook.Retry == generation.RetryRefetching
		if !refetching && outlook.Retry != generation.RetryAllowed {
			return Result{}, ErrNotRetryable
		}
		source = outlook.SourceTaskID
	}
	if _, busy := s.guard.LoadOrStore(guardKey(owner, source), struct{}{}); busy {
		return Result{}, ErrInProgress
	}
	defer s.guard.Delete(guardKey(owner, source))
	var origin Origin
	if s.config.Origins != nil {
		origin, err = s.config.Origins.PreparedInputOf(ctx, principal.OwnerID, string(source))
		if err != nil {
			return Result{}, err
		}
		if origin.PlanStepID != "" {
			// A plan or skill-run step is retried by its plan or run only.
			return Result{}, ErrNotRetryable
		}
	}
	key, err := s.retryKey(ctx, original, source)
	if err != nil {
		return Result{}, err
	}
	// A retry that already created its task is the answer, whatever the
	// catalog looks like today.
	if existing, err := s.config.Kernel.LookupByIdempotency(ctx, owner, key); err == nil {
		return Result{TaskID: string(existing.ID), Replayed: true}, nil
	} else if !isCode(err, generation.ErrNotFound) {
		return Result{}, err
	}
	if refetching {
		return Result{}, ErrRefetching
	}

	prepared, grant, err := s.admission(ctx, principal, original, source, origin, &key)
	if err != nil {
		return Result{}, err
	}
	operation := s.config.OperationID(prepared.ID)
	if grant.Status == executiongrant.Pending {
		before, err := s.priceBefore(ctx, original, origin, firstKey(key), key)
		if err != nil {
			return Result{}, err
		}
		if price := generation.PreparedPrice(prepared); price.ChangedFrom(before) {
			// The person decides at the new price, whatever the approval mode (#1358).
			waiting := waitingFor(prepared, grant, key)
			waiting.PriceChanged = true
			return Result{Waiting: waiting}, nil
		}
	}
	grant, err = s.config.Grants.ApplyPolicy(ctx, grant)
	if err != nil {
		return Result{}, err
	}
	if grant.Status != executiongrant.Approved {
		return Result{Waiting: waitingFor(prepared, grant, key)}, nil
	}
	accepted, err := s.config.Kernel.SubmitPrepared(ctx, generation.SubmitPreparedCommand{
		OwnerID: owner, SessionID: prepared.SessionID, PreparedInputID: prepared.ID,
		IdempotencyKey: key, OperationID: operation, AuthorizationRef: grant.RequestID,
		RetryOf: []generation.TaskID{source},
	})
	if err != nil {
		return Result{}, s.refused(ctx, owner, prepared.SessionID, key, err)
	}
	return Result{TaskID: string(accepted.TaskID), Replayed: accepted.Replayed}, nil
}

func waitingFor(prepared generation.PreparedInput, grant executiongrant.Grant, key string) *Waiting {
	return &Waiting{PreparedInputID: string(prepared.ID), RequestID: grant.RequestID, IdempotencyKey: key,
		Price: generation.PreparedPrice(prepared)}
}

// priceBefore is the price the person last knew: that of the request this key
// replaced, else that of the original task.
func (s *Service) priceBefore(ctx context.Context, original generation.Task, origin Origin, first, key string) (generation.StepPrice, error) {
	replaced := ""
	if previous := executiongrant.PreviousKey(first, key); previous != "" {
		grant, _, err := s.config.Origins.GrantByKey(ctx, string(original.OwnerID), previous)
		if err != nil {
			return generation.StepPrice{}, err
		}
		replaced = grant.PreparedInputID
	}
	return generation.PriceBefore(ctx, s.config.Kernel.GetPreparedInput, original,
		generation.PreparedInputID(replaced), generation.PreparedInputID(origin.PreparedInputID))
}

// CheckSubmit refuses to submit a retry that waited for a person while its
// result came for free (#1356): the key is that of a retry whose source, or a
// refetch of it, is being fetched again or was delivered since, or so is an
// earlier attempt it was the paid retry of (#1435). Any other key, and a retry
// that already created its Task, passes.
func (s *Service) CheckSubmit(ctx context.Context, owner generation.OwnerID, session, key string) error {
	if !strings.HasPrefix(key, keyPrefix) {
		return nil
	}
	sources, err := s.config.Kernel.SessionRefetchSources(ctx, owner, session)
	if err != nil {
		return err
	}
	// A replaced key (#1358) is still the retry of the same failure.
	first := firstKey(key)
	var source generation.TaskID
	for refetch, of := range sources {
		if first == IdempotencyKey(of) || first == IdempotencyKey(refetch) {
			source = of
			break
		}
	}
	if _, err := s.config.Kernel.LookupByIdempotency(ctx, owner, key); err == nil {
		return nil
	} else if !isCode(err, generation.ErrNotFound) {
		return err
	}
	for refetch, of := range sources {
		if source == "" || of != source {
			continue
		}
		task, err := s.config.Kernel.GetScoped(ctx, generation.OwnTasks(owner), refetch)
		if isCode(err, generation.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		switch task.State {
		case generation.TaskFailed, generation.TaskCanceled:
		case generation.TaskSucceeded:
			return ErrNotRetryable
		default:
			return ErrRefetching
		}
	}
	return s.checkOutlook(ctx, owner, key)
}

// checkOutlook refuses the retry behind key while the kernel's outlook of the
// failed Task it runs again does, which also looks at the attempts before that
// Task (#1435).
func (s *Service) checkOutlook(ctx context.Context, owner generation.OwnerID, key string) error {
	if s.config.Origins == nil {
		return nil
	}
	grant, found, err := s.config.Origins.GrantByKey(ctx, string(owner), key)
	if err != nil || !found {
		return err
	}
	prepared, err := s.config.Kernel.GetPreparedInput(ctx, owner, generation.PreparedInputID(grant.PreparedInputID))
	if err != nil || prepared.RetryOf == "" {
		return err
	}
	failed, err := s.config.Kernel.GetScoped(ctx, generation.OwnTasks(owner), prepared.RetryOf)
	if isCode(err, generation.ErrNotFound) {
		return nil
	}
	if err != nil || failed.RetryOutlook == nil {
		return err
	}
	switch failed.RetryOutlook.Retry {
	case generation.RetryDelivered:
		return ErrNotRetryable
	case generation.RetryRefetching:
		return ErrRefetching
	}
	return nil
}

// retryKey is the key of the source's retry. A refetch retried before #1348 did
// so under its own key: that retry stays the answer, on the source and on every
// refetch of it, instead of a second one. A request the person declined there
// blocks only the refetch it was made on.
func (s *Service) retryKey(ctx context.Context, original generation.Task, source generation.TaskID) (string, error) {
	key := IdempotencyKey(source)
	if s.config.Origins == nil {
		return key, nil
	}
	sources, err := s.config.Kernel.SessionRefetchSources(ctx, original.OwnerID, original.SessionID)
	if err != nil {
		return "", err
	}
	tasks := []generation.TaskID{source}
	for refetch, of := range sources {
		if of == source && refetch != original.ID {
			tasks = append(tasks, refetch)
		}
	}
	slices.Sort(tasks[1:])
	if original.ID != source {
		tasks = append([]generation.TaskID{original.ID}, tasks...)
	}
	for _, task := range tasks {
		earlier, grant, found, err := s.currentKey(ctx, original.OwnerID, IdempotencyKey(task))
		if err != nil {
			return "", err
		}
		if task == source {
			key = earlier
		}
		if found && (grant.Status != executiongrant.Denied || task == original.ID) {
			return earlier, nil
		}
	}
	return key, nil
}

func (s *Service) currentKey(ctx context.Context, owner generation.OwnerID, key string) (string, executiongrant.Grant, bool, error) {
	return executiongrant.CurrentKey(key, func(key string) (executiongrant.Grant, bool, error) {
		return s.config.Origins.GrantByKey(ctx, string(owner), key)
	})
}

// refused retires the key of a submission the kernel refused before it wrote
// anything, so the next request prepares the retry again (#1358). A refusal for a
// free refetch keeps the request, as the check before the submission does.
func (s *Service) refused(ctx context.Context, owner generation.OwnerID, session, key string, err error) error {
	if errors.Is(err, generation.ErrNotSubmitted) {
		_, retireErr := s.config.Grants.RetireKey(ctx, string(owner), key)
		return errors.Join(err, retireErr)
	}
	return s.RefetchRefusal(ctx, owner, session, key, err)
}

// RefetchRefusal names the refusal of a retry whose refetch started after
// CheckSubmit was asked, which the kernel found while it created the Task
// (#1430). Any other error is returned as it is.
func (s *Service) RefetchRefusal(ctx context.Context, owner generation.OwnerID, session, key string, err error) error {
	if !errors.Is(err, generation.ErrResultRefetched) {
		return err
	}
	if held := s.CheckSubmit(ctx, owner, session, key); held != nil {
		return held
	}
	// It ended meanwhile: the person can ask again.
	return ErrRefetching
}

// admission returns the frozen input and grant of this failure's retry: the
// ones an earlier request already made, or fresh ones. An input frozen before
// today's Catalog is refused by the kernel, so its request is retired and made
// again under the next key (#1358).
func (s *Service) admission(ctx context.Context, principal executiongrant.Principal, original generation.Task, source generation.TaskID, origin Origin, key *string) (generation.PreparedInput, executiongrant.Grant, error) {
	owner := generation.OwnerID(principal.OwnerID)
	if s.config.Origins != nil {
		earlier, found, err := s.config.Origins.GrantByKey(ctx, principal.OwnerID, *key)
		if err != nil {
			return generation.PreparedInput{}, executiongrant.Grant{}, err
		}
		if found {
			switch earlier.Status {
			case executiongrant.Denied:
				return generation.PreparedInput{}, executiongrant.Grant{}, ErrDeclined
			case executiongrant.Pending, executiongrant.Approved:
				prepared, err := s.config.Kernel.GetPreparedInput(ctx, owner, generation.PreparedInputID(earlier.PreparedInputID))
				if err != nil || !s.config.Kernel.PreparedStale(prepared) {
					return prepared, earlier, err
				}
				if status, err := s.config.Grants.RetireKey(ctx, principal.OwnerID, *key); err != nil {
					return generation.PreparedInput{}, executiongrant.Grant{}, err
				} else if status != executiongrant.Denied {
					return generation.PreparedInput{}, executiongrant.Grant{}, ErrInProgress
				}
				if *key, _, _, err = s.currentKey(ctx, owner, firstKey(*key)); err != nil {
					return generation.PreparedInput{}, executiongrant.Grant{}, err
				}
			default:
				// Claimed or bound without a task is an admission in flight.
				return generation.PreparedInput{}, executiongrant.Grant{}, ErrInProgress
			}
		}
	}
	command := generation.PrepareInputCommand{
		OwnerID: owner, SessionID: original.SessionID, Capability: original.Capability,
		OfferingID: original.Offering.ID, Input: original.Input,
		RetryOf: source, PriceTold: true,
	}
	if origin.PreparedInputID != "" {
		frozen, err := s.config.Kernel.GetPreparedInput(ctx, owner, generation.PreparedInputID(origin.PreparedInputID))
		if err != nil {
			return generation.PreparedInput{}, executiongrant.Grant{}, err
		}
		command.Capability, command.OfferingID, command.Input = frozen.Capability, frozen.OfferingID, frozen.NormalizedInput
		command.SceneID, command.ManifestID, command.ManifestHash = frozen.SceneID, frozen.ManifestID, frozen.ManifestHash
		command.SourceSceneObjectID, command.SourceSceneRevision = frozen.SourceSceneObjectID, frozen.SourceSceneRevision
		// The same pictures are sent again, so they still come from the board (#1214).
		command.BoardAssets = frozen.BoardAssets
		command.ParameterReasons = make(map[string]string, len(frozen.ParameterAdjustments))
		command.ParameterSources = make(map[string]string, len(frozen.ParameterAdjustments))
		for _, adjustment := range frozen.ParameterAdjustments {
			command.ParameterReasons[adjustment.Name] = adjustment.Reason
			// A value the session's production purpose contributed stays
			// labelled with its purpose on the retried input (#103).
			if strings.HasPrefix(adjustment.Source, "profile:") {
				command.ParameterSources[adjustment.Name] = adjustment.Source
			}
		}
	}
	input, err := generation.ConsentedInput(s.config.Kernel, command.OfferingID, command.Input)
	if err != nil {
		return generation.PreparedInput{}, executiongrant.Grant{}, err
	}
	command.Input = input
	prepared, err := s.config.Kernel.PrepareInput(ctx, command)
	if err != nil {
		return generation.PreparedInput{}, executiongrant.Grant{}, err
	}
	grant, err := s.config.Grants.Prepare(ctx, executiongrant.PrepareCommand{
		Principal: principal, SessionID: prepared.SessionID,
		OfferingID: string(prepared.OfferingID), OfferingRevision: prepared.OfferingRevision,
		PreparedInputID: string(prepared.ID), PreparedInputHash: prepared.InputHash,
		IdempotencyKey: *key, OperationID: s.config.OperationID(prepared.ID),
	})
	if err != nil {
		if errors.Is(err, executiongrant.ErrConflict) {
			return generation.PreparedInput{}, executiongrant.Grant{}, ErrInProgress
		}
		return generation.PreparedInput{}, executiongrant.Grant{}, err
	}
	return prepared, grant, nil
}

// firstKey is the key a replaced one stands for.
func firstKey(key string) string {
	first, _, _ := strings.Cut(key, executiongrant.ReplacedKeyMark)
	return first
}

func guardKey(owner generation.OwnerID, task generation.TaskID) string {
	return string(owner) + "\x00" + string(task)
}

func isCode(err error, code generation.ErrorCode) bool {
	var failure *generation.Error
	return errors.As(err, &failure) && failure.Code == code
}
