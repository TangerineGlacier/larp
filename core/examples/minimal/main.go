// Command minimal wires the L.A.R.P. engine to a MockProvider and prints every event.
//
// It proves the engine works end to end; it is not the TUI. Each sprint adds a scenario
// (see docs/SPRINT_PLAN.md). Run it with:
//
//	go run ./examples/minimal
package main

import (
	"fmt"
	"os"

	"charm.land/lipgloss/v2"

	"github.com/sreevatsansridhar/larp/core/contract"
)

var (
	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#FAFAFA")).
			Background(lipgloss.Color("#7D56F4")).
			Padding(0, 1)
	dimStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#888888"))
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if _, err := lipgloss.Println(titleStyle.Render("L.A.R.P.") + " " + dimStyle.Render("core engine · contracts "+contract.ContractVersion)); err != nil {
		return err
	}
	_, err := lipgloss.Println(dimStyle.Render("The agent loop arrives in Sprint 1 (CORE-016)."))
	return err
}
