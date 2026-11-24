package task

import (
	"sync"
	"testing"
)

func TestConcurrentTransfers(t *testing.T) {
	accounts := []*Account{NewAccount(1, 1000), NewAccount(2, 1000), NewAccount(3, 1000)}
	var wg sync.WaitGroup
	for g := 0; g < 30; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				from, to := accounts[(g+i)%3], accounts[(g+i+1+g%2)%3]
				if from != to {
					_ = Transfer(from, to, 7)
				}
			}
		}(g)
	}
	wg.Wait()
	total := 0
	for _, a := range accounts {
		if a.Balance() < 0 {
			t.Errorf("account %d is negative: %d", a.ID, a.Balance())
		}
		total += a.Balance()
	}
	if total != 3000 {
		t.Errorf("total %d, want 3000", total)
	}
	if err := Transfer(accounts[0], accounts[1], 1_000_000); err != ErrInsufficient {
		t.Errorf("overdraft: %v", err)
	}
}
