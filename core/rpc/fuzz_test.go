package rpc

import (
	"bufio"
	"context"
	"io"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

// FuzzServeLine: any input line gets exactly one response (blank lines none), every
// output line decodes, and the server still answers and shuts down afterwards.
func FuzzServeLine(f *testing.F) {
	for _, s := range []string{
		`{"id":"1","type":"get_state"}`, `{"id":"1","type":"prompt","message":"hi"}`, `{not json`,
		`{"id":"1","type":"branch","entryId":"x"}`, `{"id":"1","type":"set_model","model":"/"}`,
		`{"type":"prompt"}`, `{"id":"1","type":"steer","message":[{"type":"image","mimeType":"image/png","data":"!"}]}`,
		`{"id":"1","type":"compact"}`, `[]`, `"str"`, `{"id":7,"type":"abort"}`, " ",
		`{"id":"1","type":"shutdown"}`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		if strings.ContainsAny(line, "\n\r") {
			return // one line per input
		}
		cwd := t.TempDir()
		in := strings.NewReader(line + "\n" + `{"id":"__state","type":"get_state"}` + "\n" + `{"id":"__bye","type":"shutdown"}` + "\n")
		outR, outW := io.Pipe()
		done := make(chan error, 1)
		go func() {
			done <- Serve(context.Background(), in, outW, Options{Provider: larptest.NewMockProvider(), CWD: cwd})
			_ = outW.Close()
		}()
		responses := 0
		var sawState, sawBye, shutdown bool
		sc := bufio.NewScanner(outR)
		sc.Buffer(nil, 1<<24)
		for sc.Scan() {
			ol, err := contract.UnmarshalRPCOutLine(sc.Bytes())
			if err != nil {
				t.Fatalf("server wrote an undecodable line: %v\n%s", err, sc.Bytes())
			}
			if r := ol.Response; r != nil {
				switch r.ID {
				case "__state":
					sawState = r.Success
				case "__bye":
					sawBye = r.Success
				default:
					responses++
					shutdown = shutdown || (r.Success && r.Command == contract.RPCShutdown)
				}
			}
		}
		if err := <-done; err != nil {
			t.Fatalf("Serve: %v", err)
		}
		want := 1
		if strings.TrimSpace(line) == "" {
			want = 0
		}
		if responses != want && !strings.Contains(line, `"__`) {
			t.Fatalf("%d responses to %q", responses, line)
		}
		if !shutdown && (!sawState || !sawBye) {
			t.Fatalf("server stopped answering after %q", line)
		}
	})
}
