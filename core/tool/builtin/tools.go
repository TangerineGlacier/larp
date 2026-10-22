package builtin

import "github.com/sreevatsansridhar/larp/core/contract"

// All returns the built-in tools in their canonical order.
func All(opts Options) []contract.Tool {
	return []contract.Tool{Read(), Write(opts), Edit(opts), Bash(), Grep(), Find(), Ls()}
}

// ReadOnly returns the built-in tools that never modify anything.
func ReadOnly() []contract.Tool {
	return []contract.Tool{Read(), Grep(), Find(), Ls()}
}
