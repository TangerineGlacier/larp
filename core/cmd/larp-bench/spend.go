package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// openRouterURL is OpenRouter's API root.
const openRouterURL = "https://openrouter.ai/api/v1"

// checkFree refuses OpenRouter models that cost money: only IDs ending in ":free" run, unless
// allowPaid. Routers such as openrouter/auto can pick a paid model, so they are refused too.
// Models of other providers are not checked.
func checkFree(model string, allowPaid bool) error {
	provider, id, _ := strings.Cut(model, "/")
	if provider != "openrouter" || allowPaid || strings.HasSuffix(id, ":free") {
		return nil
	}
	return fmt.Errorf(`%s is not a free model: larp-bench runs only OpenRouter models whose ID ends in ":free", unless -allow-paid is given`, model)
}

// openRouterSpend reads what the OpenRouter key in OPENROUTER_API_KEY has spent, so a run on
// free models can prove it spent nothing and stop as soon as it does.
type openRouterSpend struct{ url string }

// usage returns the key's total spend in US dollars.
func (s openRouterSpend) usage(ctx context.Context) (float64, error) {
	key := os.Getenv("OPENROUTER_API_KEY")
	if key == "" {
		return 0, errors.New("OPENROUTER_API_KEY is not set")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url+"/key", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("OpenRouter answered %s", resp.Status)
	}
	var body struct {
		Data struct {
			Usage *float64 `json:"usage"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return 0, err
	}
	if body.Data.Usage == nil {
		return 0, errors.New("OpenRouter did not report the key's usage")
	}
	return *body.Data.Usage, nil
}

// unchanged reports an error when the spend is no longer before.
func (s openRouterSpend) unchanged(ctx context.Context, before float64) error {
	now, err := s.usage(ctx)
	if err != nil {
		return fmt.Errorf("cannot check the OpenRouter spend: %w", err)
	}
	if now > before {
		return fmt.Errorf("OpenRouter spend rose from $%.4f to $%.4f during the run; stopped", before, now)
	}
	return nil
}
