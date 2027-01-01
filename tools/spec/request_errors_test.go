package spec

import (
	"encoding/json"
	"fmt"
	"testing"
)

func TestNegativeRequestEnvelope(t *testing.T) {
	s, err := LoadString("test", errorDataSpec)
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []string{"", `,"jsonrpc":null`, `,"jsonrpc":2`, `,"jsonrpc":"1.0"`, `,"jsonrpc":"3.0"`} {
		for _, id := range []string{`1`, `"request"`, `null`} {
			request := fmt.Sprintf(`{"id":%s,"method":"eth_call","params":[]%s}`, id, version)
			for _, code := range []int{-32600, -32601, -32602, -32000} {
				c := NewChecker(s)
				if err := c.Request(json.RawMessage(request)); err != nil {
					t.Fatal(err)
				}
				response := fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":%d,"message":"invalid"}}`, id, code)
				err := c.Response(json.RawMessage(response))
				if (err == nil) != (code == -32600) {
					t.Errorf("%s / %s: %v", request, response, err)
				}
			}
		}
	}
}

func TestUnknownMethodRequiresMethodNotFound(t *testing.T) {
	s, err := LoadString("test", errorDataSpec)
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{"eth_call ", "ETH_CALL", "eth_unknown"} {
		request := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":[]}`, method)
		for _, response := range []struct {
			body  string
			valid bool
		}{
			{`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"not found"}}`, true},
			{`{"jsonrpc":"2.0","id":1,"result":null}`, false},
			{`{"jsonrpc":"2.0","id":1,"result":null,"error":{"code":-32601,"message":"not found"}}`, false},
			{`{"jsonrpc":"2.0","id":null,"error":{"code":-32601,"message":"not found"}}`, false},
			{`{"jsonrpc":"1.0","id":1,"error":{"code":-32601,"message":"not found"}}`, false},
		} {
			c := NewChecker(s)
			if err := c.Request(json.RawMessage(request)); err != nil {
				t.Fatal(err)
			}
			err := c.Response(json.RawMessage(response.body))
			if (err == nil) != response.valid {
				t.Errorf("%s / %s: %v", request, response.body, err)
			}
		}
	}
}

func TestStrictRequestsStillRejectUnknownMethodsAndBadVersions(t *testing.T) {
	s, err := LoadString("test", errorDataSpec)
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range []string{
		`{"jsonrpc":"2.0","id":1,"method":"eth_unknown"}`,
		`{"id":1,"method":"eth_call"}`,
	} {
		c := NewChecker(s)
		c.SetCheckArgs(true)
		if c.Request(json.RawMessage(request)) == nil {
			t.Errorf("accepted %s", request)
		}
	}
	// A known, correctly formed method remains required to be implemented.
	c := NewChecker(s)
	if err := c.Request(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"eth_call","params":[]}`)); err != nil {
		t.Fatal(err)
	}
	if c.Response(json.RawMessage(`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"not found"}}`)) == nil {
		t.Fatal("accepted method-not-found for a known method")
	}
}

func TestEscapedVersionIsStillValid(t *testing.T) {
	s, err := LoadString("test", errorDataSpec)
	if err != nil {
		t.Fatal(err)
	}
	c := NewChecker(s)
	c.SetCheckArgs(true)
	if err := c.Request(json.RawMessage(`{"jsonrpc":"2\u002e0","id":1,"method":"eth_call","params":[]}`)); err != nil {
		t.Fatal(err)
	}
	if err := c.Response(json.RawMessage(`{"jsonrpc":"2.0","id":1,"result":"0x"}`)); err != nil {
		t.Fatal(err)
	}
}
