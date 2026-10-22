package builtin

import "github.com/sreevatsansridhar/larp/core/contract"

// All returns the built-in tools in their canonical order.
func All(_ Options) []contract.Tool {
	return []contract.Tool{Read()}
}

// ReadOnly returns the built-in tools that never modify anything.
func ReadOnly() []contract.Tool {
	return []contract.Tool{Read()}
}
