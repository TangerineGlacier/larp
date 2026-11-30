package rpc_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/rpc"
)

// Serve speaks the JSON-lines protocol (docs/rpc.md) on any reader and writer; larp-rpc
// runs it on stdin and stdout.
func ExampleServe() {
	dir, _ := os.MkdirTemp("", "larp-rpc-example-*")
	defer os.RemoveAll(dir)
	in := strings.NewReader(`{"id":"1","type":"get_state"}` + "\n" + `{"id":"2","type":"shutdown"}` + "\n")
	outR, outW := io.Pipe()
	go func() {
		_ = rpc.Serve(context.Background(), in, outW, rpc.Options{Provider: larptest.NewMockProvider(), CWD: dir})
		_ = outW.Close()
	}()
	sc := bufio.NewScanner(outR)
	for sc.Scan() {
		line, _ := contract.UnmarshalRPCOutLine(sc.Bytes())
		switch {
		case line.Ready != nil:
			fmt.Println("ready", line.Ready.ContractVersion)
		case line.Response != nil:
			fmt.Println("response", line.Response.ID, line.Response.Command, line.Response.Success)
		}
	}
	// Output:
	// ready 2.1.0
	// response 1 get_state true
	// response 2 shutdown true
}
