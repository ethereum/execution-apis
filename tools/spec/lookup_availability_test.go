package spec

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestTransactionLookupAvailabilityErrors(t *testing.T) {
	s, err := Load("../../openrpc.json")
	if err != nil {
		t.Fatal("run make build before testing: ", err)
	}
	for _, method := range []string{"eth_getTransactionByHash", "eth_getTransactionReceipt"} {
		for _, code := range []int{4444, 4445, 4446} {
			t.Run(fmt.Sprintf("%s/%d", method, code), func(t *testing.T) {
				c := NewChecker(s)
				c.SetCheckArgs(true)
				request := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":["0x0000000000000000000000000000000000000000000000000000000000000001"]}`, method)
				if err := c.Request(json.RawMessage(request)); err != nil {
					t.Fatal(err)
				}
				response := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"error":{"code":%d,"message":"unavailable"}}`, code)
				err := c.Response(json.RawMessage(response))
				if (err == nil) != (code != 4446) {
					t.Errorf("unexpected validation result: %v", err)
				}
			})
		}
	}
}
