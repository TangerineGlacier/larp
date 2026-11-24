package task

import "errors"

// Account holds a balance.
type Account struct {
	ID      int
	balance int
}

// NewAccount returns an account with an opening balance.
func NewAccount(id, balance int) *Account { return &Account{ID: id, balance: balance} }

// Balance returns the current balance.
func (a *Account) Balance() int { return a.balance }

// ErrInsufficient is returned when the source cannot cover a transfer.
var ErrInsufficient = errors.New("insufficient funds")

// Transfer moves amount from one account to another. It may be called concurrently, also
// with the same accounts in opposite directions.
func Transfer(from, to *Account, amount int) error {
	if from.balance < amount {
		return ErrInsufficient
	}
	from.balance -= amount
	to.balance += amount
	return nil
}
