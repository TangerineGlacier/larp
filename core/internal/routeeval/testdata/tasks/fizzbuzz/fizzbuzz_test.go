package task

import "testing"

func TestFizzBuzz(t *testing.T) {
	want := map[int]string{1: "1", 3: "Fizz", 5: "Buzz", 9: "Fizz", 10: "Buzz", 15: "FizzBuzz", 30: "FizzBuzz", 31: "31"}
	for n, w := range want {
		if got := FizzBuzz(n); got != w {
			t.Errorf("FizzBuzz(%d) = %q, want %q", n, got, w)
		}
	}
}
