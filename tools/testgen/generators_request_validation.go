package testgen

import (
	"encoding/json"
	"fmt"
)

// These requests deliberately bypass rpc.Client so the invalid input reaches
// the server unchanged. Error text is implementation-specific; validate the
// envelope, ID and code through a fixture script instead of matching the text.
var RequestValidation = MethodTests{Name: "request_validation", Tests: requestValidationCases()}

func requestValidationCases() []Test {
	var tests []Test
	add := func(name, raw string, code int) {
		tests = append(tests, Test{Name: "invalid-" + name, RawRequest: json.RawMessage(raw), ExpectedError: code,
			SpecOnly: true, ValidationScript: fmt.Sprintf(`
const request = messages[0].send;
const response = messages[1].response;
if (response.jsonrpc !== "2.0" || response.id !== request.id ||
    !response.error || response.error.code !== %d || "result" in response) {
  throw new Error("expected error %d with the original request ID");
}
`, code, code)})
	}
	for _, version := range []struct{ name, member string }{
		{"missing", ""}, {"null", `,"jsonrpc":null`}, {"number", `,"jsonrpc":2`},
		{"old", `,"jsonrpc":"1.0"`}, {"future", `,"jsonrpc":"3.0"`},
	} {
		add("version-"+version.name, `{"id":1,"method":"eth_blockNumber","params":[]`+version.member+`}`, -32600)
	}
	for _, method := range []struct{ name, value string }{
		{"trailing-space", "eth_blockNumber "}, {"case", "ETH_BLOCKNUMBER"},
	} {
		add("method-"+method.name, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":[]}`, method.value), -32601)
	}
	for _, tc := range []struct{ name, method, params string }{
		{"unprefixed-quantity", "eth_getTransactionByBlockNumberAndIndex", `["latest","1"]`},
		{"number-block", "eth_getTransactionByBlockNumberAndIndex", `[6,"0x0"]`},
		{"uppercase-tag", "eth_getBlockByNumber", `["LATEST",false]`},
		{"string-boolean", "eth_getBlockByNumber", `["latest","false"]`},
		{"short-hash", "eth_getBlockByHash", `["0x1",false]`},
		{"null-required-boolean", "eth_getBlockByNumber", `["latest",null]`},
		{"wrong-topics-type", "eth_getLogs", `[{"topics":""}]`},
	} {
		add(tc.name, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":%s}`, tc.method, tc.params), -32602)
	}
	return tests
}
