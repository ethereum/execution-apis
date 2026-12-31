package testgen

import (
	"context"
	"fmt"

	"github.com/ethereum/go-ethereum/common/hexutil"
)

var SimulationBALLimits = MethodTests{"eth_simulateV1_bal_limits", simulationBALLimitTests()}

// The empty simulated block still has system-call accesses. Lowering its gas
// limit below one BAL item must not truncate those accesses or their hash.
// The draft proposal exempts simulation from the item cap in both modes.
func simulationBALLimitTests() []Test {
	var tests []Test
	for _, validation := range []bool{false, true} {
		for _, gasLimit := range []uint64{1004, 1999, 2000, 2001, 3999, 4000, 4001} {
			tests = append(tests, Test{
				Name:  fmt.Sprintf("validation-%t-gas-%d", validation, gasLimit),
				About: "System-call BAL stays complete across item-cap boundaries; validation toggles transaction checks, not the simulated BAL size cap",
				Run: func(ctx context.Context, t *T) error {
					var referenceHash string
					for _, limit := range []uint64{100_000, gasLimit} {
						params := map[string]interface{}{
							"validation": validation,
							"blockStateCalls": []interface{}{map[string]interface{}{
								"blockOverrides": map[string]interface{}{"gasLimit": hexutil.EncodeUint64(limit)},
								"calls":          []interface{}{},
							}},
						}
						var blocks []map[string]interface{}
						if err := t.rpc.CallContext(ctx, &blocks, "eth_simulateV1", params, "latest"); err != nil {
							return err
						}
						if len(blocks) != 1 {
							return fmt.Errorf("expected one block, got %d", len(blocks))
						}
						block := blocks[0]
						if block["gasLimit"] != hexutil.EncodeUint64(limit) {
							return fmt.Errorf("gas override was not applied")
						}
						hash, ok := block["blockAccessListHash"].(string)
						if !ok || hash == "0x1dcc4de8dec75d7aab85b567b6ccd41ad312451b948a7413f0a142fd40d49347" {
							return fmt.Errorf("expected a nonempty system-call BAL, got %v", block["blockAccessListHash"])
						}
						if referenceHash != "" && hash != referenceHash {
							return fmt.Errorf("BAL changed when only gas limit changed")
						}
						referenceHash = hash
					}
					return nil
				},
			})
		}
	}
	return tests
}
