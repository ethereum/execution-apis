package spec

import (
	"encoding/json"
	"strings"
	"testing"
)

// Check the wire shapes required by the partial-availability examples.
// Storage availability is a client precondition and cannot be inferred from
// a JSON response; these tests deliberately do not claim to validate it.
func TestBlobAvailabilityResponseShapes(t *testing.T) {
	s, err := Load("../../openrpc.json")
	if err != nil {
		t.Fatal("run make build before testing: ", err)
	}
	for _, tc := range []struct {
		name, result string
		valid        bool
	}{
		{"available-but-requested-cells-missing", `[{"blob_cells":[null],"proofs":[null]}]`, true},
		{"unavailable-blob", `[null]`, true},
		{"pool-unavailable", `null`, true},
		{"available-empty-selection", `[{"blob_cells":[],"proofs":[]}]`, true},
		{"null-arrays-are-not-missing-cells", `[{"blob_cells":null,"proofs":null}]`, false},
		{"missing-proofs-array", `[{"blob_cells":[null]}]`, false},
		{"missing-cells-array", `[{"proofs":[null]}]`, false},
		{"invalid-cell-encoding", `[{"blob_cells":["xyz"],"proofs":[null]}]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := NewChecker(s)
			c.SetCheckArgs(true)
			request := `{"jsonrpc":"2.0","id":1,"method":"engine_getBlobsV4","params":[["0x0100000000000000000000000000000000000000000000000000000000000001"],"0x00000000000000000000000000000001"]}`
			if tc.name == "available-empty-selection" {
				request = strings.Replace(request, "00000000000000000000000000000001\"]", "00000000000000000000000000000000\"]", 1)
			}
			if err := c.Request(json.RawMessage(request)); err != nil {
				t.Fatal(err)
			}
			err := c.Response(json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":` + tc.result + `}`))
			if (err == nil) != tc.valid {
				t.Errorf("unexpected validation result: %v", err)
			}
		})
	}
}
