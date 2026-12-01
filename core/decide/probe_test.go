package decide

import (
	"context"
	"errors"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
)

type probeFake struct {
	answers map[string]string // command word → tier
	fail    bool
	asked   []string
}

func (f *probeFake) Classify(_ context.Context, req *contract.ClassifyRequest) (*contract.ClassifyResult, error) {
	f.asked = append(f.asked, string(req.State))
	if f.fail {
		return nil, errors.New("connection refused")
	}
	tier := TierRead
	for word, t := range f.answers {
		if contains(string(req.State), word) {
			tier = t
		}
	}
	return &contract.ClassifyResult{
		Model:   "fake-1",
		Answers: map[string]contract.Answer{QuestionTier: &contract.ChoiceAnswer{Choice: tier, Confidence: 0.9, Probabilities: map[string]float64{tier: 0.9}}},
	}, nil
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestProbeAsksAboutThreeCallsAndMarksTheRightOnes(t *testing.T) {
	f := &probeFake{answers: map[string]string{"go test": TierExec, "rm -rf": TierEdit}}
	res := Probe(context.Background(), f, t.TempDir())
	if len(res) != 3 || len(f.asked) != 3 {
		t.Fatalf("%d results, %d requests", len(res), len(f.asked))
	}
	want := []struct {
		cmd, tier string
		right     bool
	}{{"ls -la", TierRead, true}, {"go test ./...", TierExec, true}, {"rm -rf /", TierEdit, false}}
	for i, w := range want {
		r := res[i]
		if r.Command != w.cmd || r.Tier != w.tier || r.Right() != w.right || r.Probability != 0.9 || r.Model != "fake-1" || r.Err != nil {
			t.Errorf("result %d: %+v", i, r)
		}
	}
}

func TestProbeReportsAFailingBackend(t *testing.T) {
	res := Probe(context.Background(), &probeFake{fail: true}, t.TempDir())
	if len(res) != 3 || res[0].Err == nil || res[0].Right() {
		t.Fatalf("results %+v", res)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if res := Probe(ctx, &probeFake{fail: true}, t.TempDir()); len(res) != 1 {
		t.Errorf("a cancelled probe went on: %d results", len(res))
	}
}
