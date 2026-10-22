package rpc

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/session"
)

func TestErrorMapping(t *testing.T) {
	e := errf(contract.RPCErrBusy, "busy %d", 1)
	if e.Error() != "busy 1" {
		t.Error(e.Error())
	}
	var re *rpcErr
	if !errors.As(notFound(fmt.Errorf("wrap: %w", session.ErrNotFound)), &re) || re.code != contract.RPCErrNotFound {
		t.Errorf("not found: %+v", re)
	}
	if !errors.As(notFound(errors.New("would leave tool calls unanswered")), &re) || re.code != contract.RPCErrInvalidParams {
		t.Errorf("other error: %+v", re)
	}
}

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestWriteFailuresAreLoggedNotFatal(t *testing.T) {
	var logs bytes.Buffer
	var out bytes.Buffer
	s := &server{out: bufio.NewWriter(&out), log: slog.New(slog.NewTextHandler(&logs, nil))}
	s.ok("1", "get_state", func() {}) // cannot be encoded
	if !strings.Contains(out.String(), `"code":"internal"`) || !strings.Contains(out.String(), "encode response") {
		t.Errorf("unencodable data: %s", out.String())
	}
	s.write(func() {})
	if !strings.Contains(logs.String(), "encode line") {
		t.Errorf("logs: %s", logs.String())
	}
	s.out = bufio.NewWriterSize(failWriter{}, 16)
	s.write(map[string]string{"x": "y"})
	if !strings.Contains(logs.String(), "write line") {
		t.Errorf("logs: %s", logs.String())
	}
}
