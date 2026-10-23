package contract_test

import (
	"fmt"

	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
)

// A provider package registers itself in init (docs/contracts.md, "Registering
// providers"); a binary that blank-imports it can then open models by name.
func init() {
	contract.RegisterProvider("example", func(model string) (contract.Provider, error) {
		info := larptest.DefaultModel
		info.Provider, info.ID = "example", model
		return larptest.NewMockProvider().WithInfo(info), nil
	})
}

func ExampleOpenProvider() {
	p, err := contract.OpenProvider("example", "model-1")
	if err != nil {
		panic(err)
	}
	fmt.Println(p.Info().Provider, p.Info().ID)
	_, err = contract.OpenProvider("nobody", "x")
	fmt.Println(err != nil)
	// Output:
	// example model-1
	// true
}
