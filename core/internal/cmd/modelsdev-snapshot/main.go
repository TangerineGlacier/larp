// Command modelsdev-snapshot regenerates core/catalog/modelsdev.json, the models.dev snapshot
// larp embeds for its first run and for when models.dev cannot be reached (D-101). It fetches
// models.dev (or reads a saved api.json given as its argument) and keeps the providers larp
// registers. Run it from core/:
//
//	go run ./internal/cmd/modelsdev-snapshot [api.json]
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/catalog"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "modelsdev-snapshot:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	var data []byte
	var err error
	if len(args) > 0 {
		data, err = os.ReadFile(args[0])
	} else {
		data, err = fetch()
	}
	if err != nil {
		return err
	}
	out, err := catalog.Snapshot(data, bifrostx.Providers())
	if err != nil {
		return err
	}
	return os.WriteFile("catalog/modelsdev.json", out, 0o644)
}

func fetch() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, catalog.DefaultURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "larp")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("models.dev: %s", resp.Status)
	}
	return io.ReadAll(resp.Body)
}
