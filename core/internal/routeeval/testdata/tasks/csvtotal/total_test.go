package task

import (
	"strings"
	"testing"
)

func TestTotal(t *testing.T) {
	text := "name,amount,note\n\"Smith, J\",10.5,ok\nLee,4,\"a, b\"\n\n Kim ,0.5,\n"
	if got, err := Total(text, "amount"); err != nil || got != 15 {
		t.Errorf("Total = %v, %v; want 15", got, err)
	}
	if _, err := Total(text, "price"); err == nil {
		t.Error("missing column accepted")
	}
	_, err := Total("name,amount\na,1\nb,x\n", "amount")
	if err == nil || !strings.Contains(err.Error(), "3") {
		t.Errorf("bad number: %v (want an error naming line 3)", err)
	}
}
