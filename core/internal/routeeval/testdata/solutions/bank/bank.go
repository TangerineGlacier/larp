package task

import (
	"errors"
	"sync"
)

// Account holds a balance.
type Account struct {
	ID      int
	mu      sync.Mutex
	balance int
}

// NewAccount returns an account with an opening balance.
func NewAccount(id, balance int) *Account { return &Account{ID: id, balance: balance} }

// Balance returns the current balance.
func (a *Account) Balance() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.balance
}

// ErrInsufficient is returned when the source cannot cover a transfer.
var ErrInsufficient = errors.New("insufficient funds")

// Transfer moves amount from one account to another. It may be called concurrently, also
// with the same accounts in opposite directions.
func Transfer(from, to *Account, amount int) error {
	first, second := from, to
	if second.ID < first.ID {
		first, second = second, first
	}
	first.mu.Lock()
	defer first.mu.Unlock()
	second.mu.Lock()
	defer second.mu.Unlock()
	if from.balance < amount {
		return ErrInsufficient
	}
	from.balance -= amount
	to.balance += amount
	return nil
}
