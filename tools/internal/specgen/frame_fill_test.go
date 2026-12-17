package specgen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestFrameFillAPIs(t *testing.T) {
	generator := New()
	files, err := filepath.Glob("../../../src/schemas/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := generator.AddSchemas(data); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"../../../src/eth/fill.yaml"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := generator.AddMethods(data); err != nil {
			t.Fatal(err)
		}
	}

	method := generator.methods["eth_fillTransaction"]
	fixture := readFrameFixture(t, "frame-fill")
	request := fixture["request"]
	result := fixture["result"]
	generator.types["FillRequest"] = method["params"].([]any)[0].(object)["schema"].(object)
	generator.types["FillResult"] = method["result"].(object)["schema"].(object)
	type testCase struct {
		name, schema string
		value        any
		valid        bool
	}
	tests := []testCase{{"partial request", "FillRequest", request, true}, {"filled envelope", "FillResult", result, true}}
	for _, variant := range []string{"omitted nonce keys", "nonce keys", "complete proof", "contract verifier placeholder", "leanSPHINCS claim", "invalid proof", "proof flags", "proof state gas", "missing chain", "missing nonce", "missing fee", "missing execution gas", "missing state gas", "missing tx"} {
		data, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		var response object
		if err := json.Unmarshal(data, &response); err != nil {
			t.Fatal(err)
		}
		tx := response["tx"].(map[string]any)
		// The recorded fill keeps the leading secp256k1 claim without its proof. Its claim is converted
		// to the hegota-devnet-1 encoding by prefixing k = m = 32.
		proof := tx["frames"].([]any)[0].(map[string]any)
		claim := proof["data"].(string)
		valid := false
		switch variant {
		case "omitted nonce keys":
			delete(tx, "nonceKeys")
			valid = true
		case "nonce keys":
			tx["nonceKeys"] = []any{"0x1"}
		case "complete proof":
			proof["data"] = claim + "01" + strings.Repeat("11", 64)
			valid = true
		case "contract verifier placeholder":
			// The signature hash commits only to a proof's length, so fill keeps zero bytes of the final length.
			proof["target"], proof["data"] = "0x2222222222222222222222222222222222222222", claim+strings.Repeat("00", 96)
			valid = true
		case "leanSPHINCS claim":
			proof["target"], proof["data"] = "0x00000000000000000000000000000000000081a3", "0x2828"+strings.Repeat("1", 80)+strings.Repeat("0", 80)
			valid = true
		case "invalid proof":
			proof["data"] = claim + "abcd"
		case "proof flags":
			proof["flags"] = "0x3"
		case "proof state gas":
			proof["stateGas"] = "0x1"
		case "missing chain":
			delete(tx, "chainId")
		case "missing nonce":
			delete(tx, "nonce")
		case "missing fee":
			delete(tx, "maxFee")
		case "missing execution gas":
			delete(proof, "executionGas")
		case "missing state gas":
			delete(proof, "stateGas")
		case "missing tx":
			delete(response, "tx")
		}
		tests = append(tests, testCase{variant, "FillResult", response, valid})
	}
	// Project recorded transaction envelopes to unsigned fill results.
	files, err = filepath.Glob("../../../tests/eth_getTransactionByHash/*.io")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(line, "<< ") {
				continue
			}
			var response object
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "<< ")), &response); err != nil {
				t.Fatal(err)
			}
			if value, ok := response["result"].(map[string]any); ok {
				for _, field := range []string{"blockHash", "blockNumber", "blockTimestamp", "transactionIndex", "hash", "from", "v", "r", "s", "yParity"} {
					delete(value, field)
				}
				tests = append(tests, testCase{filepath.Base(file), "FillResult", object{"tx": value}, true})
			}
		}
	}
	for _, expanded := range []bool{false, true} {
		mode := "referenced/"
		if expanded {
			mode = "expanded/"
		}
		for _, tc := range tests {
			t.Run(mode+tc.schema+"/"+tc.name, func(t *testing.T) {
				root := object{"components": object{"schemas": repo2object(generator.types)}, "$ref": "#/components/schemas/" + tc.schema}
				if expanded {
					var err error
					root, err = generator.expandSchema(generator.types[tc.schema], generator.types)
					if err != nil {
						t.Fatal(err)
					}
				}
				compiler := jsonschema.NewCompiler()
				compiler.DefaultDraft(jsonschema.Draft7)
				if err := compiler.AddResource("fill.json", root); err != nil {
					t.Fatal(err)
				}
				schema, err := compiler.Compile("fill.json")
				if err != nil {
					t.Fatal(err)
				}
				data, err := json.Marshal(tc.value)
				if err != nil {
					t.Fatal(err)
				}
				var value any
				if err := json.Unmarshal(data, &value); err != nil {
					t.Fatal(err)
				}
				err = schema.Validate(value)
				if (err == nil) != tc.valid {
					t.Fatalf("valid=%v, validation error: %v", tc.valid, err)
				}
			})
		}
	}
}
