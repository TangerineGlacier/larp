package kvstore

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// The log is a text file of records, one per line:
//
//	set <key> <value>
//	del <key>
//
// Keys and values are written with strconv.Quote, so they may hold spaces, quotes and newlines.

// record is one log line.
type record struct {
	op    string // "set" or "del"
	key   string
	value string
}

// encode writes r as one line.
func (r record) encode(w io.Writer) error {
	var err error
	switch r.op {
	case "set":
		_, err = fmt.Fprintf(w, "set %s %s\n", strconv.Quote(r.key), strconv.Quote(r.value))
	case "del":
		_, err = fmt.Fprintf(w, "del %s\n", strconv.Quote(r.key))
	default:
		err = fmt.Errorf("kvstore: unknown op %q", r.op)
	}
	return err
}

// decode parses one line.
func decode(line string) (record, error) {
	op, rest, _ := strings.Cut(line, " ")
	fields := strings.Fields(rest)
	switch op {
	case "set":
		if len(fields) != 2 {
			return record{}, fmt.Errorf("kvstore: bad set record %q", line)
		}
		k, err := strconv.Unquote(fields[0])
		if err != nil {
			return record{}, fmt.Errorf("kvstore: bad key in %q: %w", line, err)
		}
		v, err := strconv.Unquote(fields[1])
		if err != nil {
			return record{}, fmt.Errorf("kvstore: bad value in %q: %w", line, err)
		}
		return record{op: op, key: k, value: v}, nil
	case "del":
		if len(fields) != 1 {
			return record{}, fmt.Errorf("kvstore: bad del record %q", line)
		}
		k, err := strconv.Unquote(fields[0])
		if err != nil {
			return record{}, fmt.Errorf("kvstore: bad key in %q: %w", line, err)
		}
		return record{op: op, key: k}, nil
	}
	return record{}, fmt.Errorf("kvstore: unknown record %q", line)
}

// readLog calls fn for each record of r, in order.
func readLog(r io.Reader, fn func(record)) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	n := 0
	for sc.Scan() {
		n++
		line := sc.Text()
		if line == "" {
			continue
		}
		rec, err := decode(line)
		if err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		fn(rec)
	}
	return sc.Err()
}
