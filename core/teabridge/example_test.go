package teabridge_test

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/sreevatsansridhar/larp/core/agent"
	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
	"github.com/sreevatsansridhar/larp/core/teabridge"
)

// model is the skeleton of a TUI: Init starts listening, Update handles one event and
// asks for the next.
type model struct {
	sub  *teabridge.Sub
	text strings.Builder
	done bool
}

func (m *model) Init() tea.Cmd { return m.sub.Next() }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case teabridge.EventMsg:
		switch e := msg.Event.(type) {
		case *contract.TextDelta:
			m.text.WriteString(e.Delta)
		case *contract.AgentEnd:
			m.done = true
		}
		return m, m.sub.Next()
	case teabridge.ClosedMsg:
		return m, nil
	}
	return m, nil
}

func (m *model) View() tea.View { return tea.NewView(m.text.String()) }

// A Bubble Tea program subscribes to the agent through teabridge. Here the program loop
// is replaced by calling the commands directly, as tea.Program would.
func ExampleSubscribe() {
	a, _ := agent.New(agent.Options{Provider: larptest.NewMockProvider(larptest.Turn().Text("Hello from the agent").Build())})
	defer a.Close()
	m := &model{sub: teabridge.Subscribe(a)}
	defer m.sub.Close()
	cmd := m.Init()
	_, _ = a.PromptText(context.Background(), "hi")
	for !m.done {
		_, cmd = m.Update(cmd())
	}
	fmt.Println(m.text.String())
	// Output: Hello from the agent
}
