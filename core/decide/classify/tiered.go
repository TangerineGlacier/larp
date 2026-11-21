package classify

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/TangerineGlacier/larp/core/contract"
)

// TieredAPI is the ClassifyResult.API of Tiered.
const TieredAPI = "tiered"

// Tiered runs classifiers in order and escalates a question to the next tier when the
// confidence of its answer is below the tier's floor (PLAN D0): a cheap, fast backend
// answers what it is sure of, and a slower one answers the rest. Only the questions below
// the floor go to the next tier.
//
// Floors[i] is tier i's floor, compared with contract.Confidence of each answer. There may be
// one floor fewer than there are tiers (the last tier has nothing to escalate to, so its
// answers are always kept); missing floors are zero, which never escalates. QuestionFloors
// replaces Floors for the questions it names, so each question can escalate at its own level.
//
// A tier that fails is skipped: its questions go to the next tier, as if its answers had been
// below the floor. When a later tier fails, the best answer found so far for a question is
// kept, with its low confidence, for the policy to judge. When no tier answers a question the
// error is a *TiersError that says which tier failed and why. If the context is cancelled,
// Classify returns an error that wraps ctx.Err() at once.
//
// The result names, for every question, the tier and backend that answered it (Sources). Its
// own API is "tiered"; its Provider and Model are those of the highest tier that answered
// anything. Usage is the sum over the tiers asked.
type Tiered struct {
	Tiers  []contract.Classifier
	Floors []float64
	// QuestionFloors are the floors of single questions, by question ID, used instead of Floors.
	QuestionFloors map[string][]float64
}

var _ contract.Classifier = (*Tiered)(nil)

// TierFailure is one tier's error.
type TierFailure struct {
	// Tier is the tier's position, from 0.
	Tier int
	Err  error
}

// TiersError reports that questions stayed unanswered after every tier was tried.
type TiersError struct {
	// Failures lists the tiers that failed, in order. It may be empty when a tier answered
	// without covering a question.
	Failures []TierFailure
	// Unanswered lists the questions without an answer.
	Unanswered []string
}

// Error implements error.
func (e *TiersError) Error() string {
	var parts []string
	for _, f := range e.Failures {
		parts = append(parts, fmt.Sprintf("tier %d: %v", f.Tier, f.Err))
	}
	msg := "tiered classifier: no tier could answer"
	if len(e.Unanswered) > 0 {
		msg += " " + strings.Join(e.Unanswered, ", ")
	}
	if len(parts) > 0 {
		msg += " (" + strings.Join(parts, "; ") + ")"
	}
	return msg
}

// Unwrap returns the tiers' errors, so errors.As finds a *contract.ProviderError inside.
func (e *TiersError) Unwrap() []error {
	errs := make([]error, len(e.Failures))
	for i, f := range e.Failures {
		errs[i] = f.Err
	}
	return errs
}

// Validate reports whether the tiers and floors are usable.
func (t *Tiered) Validate() error {
	if len(t.Tiers) == 0 {
		return errors.New("tiered classifier: no tiers")
	}
	if len(t.Floors) > len(t.Tiers) {
		return fmt.Errorf("tiered classifier: %d floors for %d tiers", len(t.Floors), len(t.Tiers))
	}
	for i, c := range t.Tiers {
		if c == nil {
			return fmt.Errorf("tiered classifier: tier %d is nil", i)
		}
	}
	for i, f := range t.Floors {
		if f < 0 || f > 1 {
			return fmt.Errorf("tiered classifier: floor %d is %v, not in [0, 1]", i, f)
		}
	}
	for _, q := range slices.Sorted(maps.Keys(t.QuestionFloors)) {
		fs := t.QuestionFloors[q]
		if len(fs) > len(t.Tiers) {
			return fmt.Errorf("tiered classifier: question %s: %d floors for %d tiers", q, len(fs), len(t.Tiers))
		}
		for i, f := range fs {
			if f < 0 || f > 1 {
				return fmt.Errorf("tiered classifier: question %s: floor %d is %v, not in [0, 1]", q, i, f)
			}
		}
	}
	return nil
}

// floor is the floor of question id at a tier: the question's own floors if it has them.
func (t *Tiered) floor(tier int, id string) float64 {
	floors := t.Floors
	if fs, ok := t.QuestionFloors[id]; ok {
		floors = fs
	}
	if tier >= len(t.Tiers)-1 || tier >= len(floors) {
		return 0
	}
	return floors[tier]
}

// Classify implements contract.Classifier.
func (t *Tiered) Classify(ctx context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	if err := req.Validate(); err != nil {
		return nil, &contract.ProviderError{Message: err.Error(), Code: contract.ErrInvalidRequest}
	}
	res := &contract.ClassifyResult{
		API: TieredAPI, StopReason: contract.ClassifierStop, Answers: contract.Answers{},
		Sources: map[string]contract.AnswerSource{},
	}
	res.Timestamp = nowMillis()

	var failures []TierFailure
	pending := slices.Sorted(maps.Keys(req.Questions)) // questions still to answer
	top := -1                                          // the highest tier that answered anything
	var usage *contract.Usage

	for tier := 0; tier < len(t.Tiers) && len(pending) > 0; tier++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("tiered classifier: %w", err)
		}
		sub := subRequest(req, pending)
		got, err := t.Tiers[tier].Classify(ctx, sub)
		if err == nil {
			if cerr := sub.CheckAnswers(got.Answers); cerr != nil {
				err = fmt.Errorf("invalid answers: %w", cerr)
			}
		}
		if err != nil {
			if cerr := ctx.Err(); cerr != nil {
				return nil, fmt.Errorf("tiered classifier: %w", cerr)
			}
			failures = append(failures, TierFailure{Tier: tier, Err: err})
			continue
		}
		top = tier
		res.API, res.Provider, res.Model = TieredAPI, got.Provider, got.Model
		usage = addUsagePtr(usage, got.Usage)
		var next []string
		for _, id := range pending {
			a := got.Answers[id]
			// A later tier's answer replaces an earlier one whatever its confidence: the floor
			// sent the question there.
			res.Answers[id] = a
			res.Sources[id] = contract.AnswerSource{
				Tier: tier, API: got.API, Provider: got.Provider, Model: got.Model, Uncalibrated: !got.Calibrated(id),
			}
			if contract.Confidence(a) < t.floor(tier, id) {
				next = append(next, id)
			}
		}
		pending = next
	}

	if top < 0 {
		return nil, &TiersError{Failures: failures, Unanswered: slices.Sorted(maps.Keys(req.Questions))}
	}
	// What is left in pending was answered below the floor, and no later tier could improve
	// on it, so that answer stays. A question no tier answered is an error.
	var missing []string
	for id := range req.Questions {
		if _, ok := res.Answers[id]; !ok {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		return nil, &TiersError{Failures: failures, Unanswered: missing}
	}
	res.Usage = usage
	return res, nil
}

func subRequest(req *contract.ClassifyRequest, ids []string) *contract.ClassifyRequest {
	if len(ids) == len(req.Questions) {
		return req
	}
	sub := &contract.ClassifyRequest{State: req.State, Images: req.Images, Questions: make(contract.Questions, len(ids))}
	for _, id := range ids {
		sub.Questions[id] = req.Questions[id]
	}
	return sub
}

// SumUsage adds u to total, either of which may be nil, and returns the sum (nil when both are).
// It leaves both unchanged.
func SumUsage(total, u *contract.Usage) *contract.Usage { return addUsagePtr(total, u) }

func addUsagePtr(total, u *contract.Usage) *contract.Usage {
	if u == nil {
		return total
	}
	var base contract.Usage
	if total != nil {
		base = *total
	}
	sum := addUsage(base, *u)
	return &sum
}
