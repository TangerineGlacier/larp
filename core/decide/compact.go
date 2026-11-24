package decide

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/decide/policy"
)

// The compact hook's thresholds (hooks.compact.thresholds): the confidence a classifier's choice needs
// to be acted on. A message it wants dropped below ThresholdDrop is summarized instead, and one it
// wants summarized below ThresholdSummarize is kept.
const (
	ThresholdSummarize = "summarize"
	ThresholdDrop      = "drop"
)

func init() { builders[policy.HookCompact] = buildCompact }

// buildCompact registers the compact hook: compaction planned by a decision model (PLAN D2,
// CORE-111). It is a BeforeCompact hook: it runs before the compactor the agent would use and
// takes its place for that compaction.
//
// With mode "on" the compactor becomes compaction.Decision: the classifier says, for each message or
// tool group older than the recent tail, whether to keep it verbatim, summarize it or drop it, and
// the summaries come from the agent's own compactor when that one can summarize a run (the Summary
// compactor), else from the digest. Anything the decision cannot do, the agent's own compactor does.
//
// In shadow mode the agent's compactor does the compaction as it would have; the hook makes the
// decision plan next to it, without summaries, and records both plans in one decision record.
func buildCompact(api contract.ExtensionAPI, d Deps) error {
	h := &compactHook{d: d}
	api.BeforeCompact(h.prepare)
	return nil
}

type compactHook struct{ d Deps }

func (h *compactHook) prepare(_ context.Context, prep *contract.CompactionPrep) error {
	def := prep.Compactor
	if def == nil {
		def = &compaction.Digest{KeepRecentTokens: h.d.Compaction.KeepRecent()}
	}
	if h.d.Policy.Acts() {
		dec := h.decision()
		dec.Summarizer, _ = def.(compaction.RunSummarizer)
		dec.Fallback = def
		dec.Observe = func(t *compaction.DecisionTrace) { h.record(context.Background(), t, nil, true) }
		prep.Compactor = dec
		return nil
	}
	prep.Compactor = &shadowCompactor{h: h, inner: def}
	return nil
}

// decision is the Decision compactor with the hook's settings.
func (h *compactHook) decision() *compaction.Decision {
	return &compaction.Decision{
		Classifier: h.d.Classifier, KeepRecentTokens: h.d.Compaction.KeepRecent(),
		SummarizeAt: h.d.Policy.Thresholds[ThresholdSummarize], DropAt: h.d.Policy.Thresholds[ThresholdDrop],
	}
}

// shadowCompactor does what the agent's compactor does and, beside it, asks what the hook would have
// done, and records the two together. Nothing it does to make the decision changes the result.
type shadowCompactor struct {
	h     *compactHook
	inner contract.Compactor
}

var _ contract.Compactor = (*shadowCompactor)(nil)

// Name implements contract.Compactor: the agent's compactor's, since that is the one doing the compaction.
func (s *shadowCompactor) Name() string { return s.inner.Name() }

// Compact implements contract.Compactor: it returns the agent's compactor's result untouched.
func (s *shadowCompactor) Compact(ctx context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
	res, err := s.inner.Compact(ctx, in)
	if err != nil || res == nil || ctx.Err() != nil {
		return res, err
	}
	var trace *compaction.DecisionTrace
	dec := s.h.decision()
	dec.Fallback = nothing{} // the digest's plan is `res`; the shadow run has no use for another
	dec.Observe = func(t *compaction.DecisionTrace) { trace = t }
	_, _ = dec.Compact(ctx, in)
	if trace != nil {
		// WithoutCancel: a compaction cancelled during the shadow decision is still recorded.
		s.h.record(context.WithoutCancel(ctx), trace, &shadowDefault{name: s.inner.Name(), in: in, res: res}, false)
	}
	return res, nil
}

// nothing is a compactor that finds nothing to do.
type nothing struct{}

// Name implements contract.Compactor.
func (nothing) Name() string { return "none" }

// Compact implements contract.Compactor.
func (nothing) Compact(context.Context, contract.CompactionInput) (*contract.CompactionResult, error) {
	return nil, nil
}

// shadowDefault is what the agent's compactor did, for the record of a shadow run.
type shadowDefault struct {
	name string
	in   contract.CompactionInput
	res  *contract.CompactionResult
}

// compactDetail is the Detail of a compact decision record: the decision model's plan and, in shadow
// mode, the plan the agent's compactor made.
type compactDetail struct {
	Decision *planDetail `json:"decision,omitempty"`
	Default  *planDetail `json:"default,omitempty"`
}

// planDetail describes one plan. Plan has a letter for each message: k, s or d.
type planDetail struct {
	Compactor   string `json:"compactor"`
	Plan        string `json:"plan"`
	Keep        int    `json:"keep"`
	Summarize   int    `json:"summarize"`
	Drop        int    `json:"drop"`
	Summaries   int    `json:"summaries"`
	TokensAfter int    `json:"tokensAfter"`
	// Units are the decision model's answers, by question ID; empty for another compactor.
	Units []unitDetail `json:"units,omitempty"`
	// FellBack says why the decision compactor handed over, when it did.
	FellBack string `json:"fellBack,omitempty"`
}

type unitDetail struct {
	ID          string  `json:"id"`
	At          int     `json:"at"`
	Choice      string  `json:"choice,omitempty"`
	Confidence  float64 `json:"confidence,omitempty"`
	Disposition string  `json:"disposition"`
}

func letters(plan []contract.Disposition) (s string, keep, sum, drop int) {
	var b strings.Builder
	for _, d := range plan {
		switch d {
		case contract.Summarize:
			b.WriteByte('s')
			sum++
		case contract.Drop:
			b.WriteByte('d')
			drop++
		default:
			b.WriteByte('k')
			keep++
		}
	}
	return b.String(), keep, sum, drop
}

// record writes the decision record of a compaction: the plan the decision model made, and with a
// shadow default what the agent's compactor made instead.
func (h *compactHook) record(ctx context.Context, t *compaction.DecisionTrace, def *shadowDefault, acting bool) {
	detail := compactDetail{}
	if t.Plan != nil {
		p := &planDetail{Compactor: "decision", TokensAfter: t.TokensAfter, FellBack: t.Fallback}
		p.Plan, p.Keep, p.Summarize, p.Drop = letters(t.Plan)
		for _, u := range t.Units {
			p.Units = append(p.Units, unitDetail{ID: u.ID, At: u.Indices[0], Choice: u.Choice, Confidence: u.Confidence, Disposition: string(u.Disposition)})
		}
		runs := 0
		for i, d := range t.Plan {
			if d == contract.Summarize && (i == 0 || t.Plan[i-1] != contract.Summarize) {
				runs++
			}
		}
		p.Summaries = runs
		detail.Decision = p
	}
	rec := decisionlog.Record{Hook: string(policy.HookCompact), Classification: t.Classification, Acted: acting && t.Fallback == "" && !t.Aborted}
	var mean float64
	var asked int
	for _, u := range t.Units {
		if u.Asked {
			mean += u.Confidence
			asked++
		}
	}
	if asked > 0 {
		rec.Probability = mean / float64(asked)
	}
	var reasons []string
	switch {
	case t.Aborted:
		// Cancelled mid-way (the classifier or a summary call): nothing was applied. A plan made
		// before the cancel stays in the detail, but it is not reported as one.
		rec.Action = "aborted"
		rec.Error = "the compaction was cancelled"
		reasons = append(reasons, "aborted: the compaction was cancelled before a plan was applied")
	case t.Fallback != "":
		rec.Action = "fallback"
		if detail.Decision == nil {
			detail.Decision = &planDetail{Compactor: "decision", FellBack: t.Fallback}
		}
		rec.Error = t.Fallback
		reasons = append(reasons, "no plan: "+t.Fallback)
	case detail.Decision == nil:
		// Neither a plan nor a fallback: should not happen, but never worth a panic.
		rec.Action = "fallback"
		rec.Error = "no plan"
		reasons = append(reasons, "no plan")
	default:
		rec.Action = "plan"
		p := detail.Decision
		reasons = append(reasons, fmt.Sprintf("keep %d, summarize %d, drop %d of %d messages in %d summaries; about %d tokens after, from %d",
			p.Keep, p.Summarize, p.Drop, len(t.Plan), p.Summaries, t.TokensAfter, t.TokensBefore))
	}
	if def != nil {
		dp := &planDetail{Compactor: def.name, TokensAfter: compaction.TokensAfter(def.in.EstimatedTokens, def.in.Messages, def.res)}
		dp.Plan, dp.Keep, dp.Summarize, dp.Drop = letters(def.res.Plan)
		dp.Summaries = len(def.res.Summaries)
		detail.Default = dp
		reasons = append(reasons, fmt.Sprintf("the %s compactor did: keep %d, summarize %d, drop %d in %d summaries; about %d tokens after",
			def.name, dp.Keep, dp.Summarize, dp.Drop, dp.Summaries, dp.TokensAfter))
		reasons[0] = "shadow: " + reasons[0]
	}
	rec.Reason = strings.Join(reasons, "; ")
	rec.Detail, _ = json.Marshal(detail)
	if t.Classification != nil {
		rec.LatencyMs = t.Classification.DurationMs
	}
	if _, err := h.d.Log.Record(ctx, &rec); err != nil {
		h.d.Logger.Warn("could not record a decision", "err", err)
	}
}
