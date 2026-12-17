package specgen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestFrameCallAPIs(t *testing.T) {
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
	for _, file := range []string{"../../../src/eth/execute.yaml", "../../../src/eth/fill.yaml", "../../../src/eth/sign.yaml", "../../../src/eth/submit.yaml"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := generator.AddMethods(data); err != nil {
			t.Fatal(err)
		}
	}

	for _, method := range []string{"eth_call", "eth_estimateGas", "eth_createAccessList", "eth_fillTransaction", "eth_signTransaction", "eth_sendTransaction"} {
		generator.types[method] = generator.methods[method]["params"].([]any)[0].(object)["schema"].(object)
	}
	type testCase struct {
		name, schema string
		value        any
		valid        bool
	}
	// Clients validate method-specific proof rules, field compatibility, and signed-envelope completeness.
	claim := "0x2020" + strings.Repeat("0", 24) + "1111111111111111111111111111111111111111" + strings.Repeat("0", 64)
	var tests []testCase
	for _, variant := range []string{"defaults", "empty nonce keys", "nonce keys", "unknown nonce sequence", "signature list", "null fields", "empty target", "zero limits", "claim", "leanSPHINCS claim", "contract verifier 0x81a2", "complete proof", "contract verifier proof", "proof without data", "proof flags", "invalid proof", "complete envelope", "signed incomplete envelope", "signed incomplete frame", "missing execution limit", "missing state limit", "missing both limits", "empty frames", "outer input", "other type with frames"} {
		frame := object{"mode": "0x1", "executionGas": "0x10000", "stateGas": "0x10000"}
		proof := object{"mode": "0x3", "target": "0x00000000000000000000000000000000000081a1", "data": claim}
		request := object{"type": "0x6", "from": "0x1111111111111111111111111111111111111111", "frames": []any{frame}}
		valid := true
		switch variant {
		case "empty nonce keys":
			request["nonceKeys"] = []any{}
		case "nonce keys":
			request["nonceKeys"], valid = []any{"0x1"}, false
		case "unknown nonce sequence":
			request["nonceSeq"], valid = "0x0", false
		case "signature list":
			request["signatures"], valid = []any{}, false
		case "null fields":
			frame["target"] = nil
		case "empty target":
			frame["target"] = "0x"
			valid = false
		case "zero limits":
			frame["executionGas"], frame["stateGas"] = "0x0", "0x0"
		case "claim", "leanSPHINCS claim", "contract verifier 0x81a2", "complete proof", "contract verifier proof", "proof without data", "proof flags", "invalid proof":
			request["frames"] = []any{proof, frame}
			switch variant {
			case "leanSPHINCS claim":
				proof["target"], proof["data"] = "0x00000000000000000000000000000000000081a3", "0x2828"+strings.Repeat("1", 80)+strings.Repeat("0", 80)
			case "contract verifier 0x81a2":
				// P-256 is not a protocol verifier, so 0x81a2 is an ordinary contract verifier.
				proof["target"], proof["data"] = "0x00000000000000000000000000000000000081a2", claim+"abcd"
			case "complete proof":
				// Structurally valid proof bytes; cryptographic validity requires a client.
				proof["data"], proof["executionGas"] = claim+"00"+strings.Repeat("11", 64), "0xc1c"
			case "contract verifier proof":
				proof["target"], proof["data"] = "0x2222222222222222222222222222222222222222", claim+"abcd"
			case "proof without data":
				delete(proof, "data")
				valid = false
			case "proof flags":
				proof["flags"], valid = "0x3", false
			case "invalid proof":
				proof["data"], valid = claim+"abcd", false
			}
		case "complete envelope", "signed incomplete envelope", "signed incomplete frame":
			request["frames"] = []any{proof, frame}
			proof["data"] = claim + "00" + strings.Repeat("11", 64)
			proof["flags"], proof["executionGas"], proof["stateGas"], proof["value"] = "0x0", "0xc1c", "0x0", "0x0"
			request["chainId"], request["nonce"], request["nonceKeys"] = "0x1", "0x0", []any{}
			request["maxPriorityFeePerGas"], request["maxFee"] = "0x0", "0x0"
			request["blobVersionedHashes"] = []any{}
			frame["flags"], frame["target"], frame["value"], frame["data"] = "0x3", nil, "0x0", "0x"
			if variant == "signed incomplete envelope" {
				delete(request, "nonce")
			}
			if variant == "signed incomplete frame" {
				delete(frame, "data")
			}
		case "missing execution limit":
			delete(frame, "executionGas")
		case "missing state limit":
			delete(frame, "stateGas")
		case "missing both limits":
			delete(frame, "executionGas")
			delete(frame, "stateGas")
		case "empty frames":
			request["frames"] = []any{}
			valid = false
		case "outer input":
			request["input"] = "0x"
		case "other type with frames":
			request["type"] = "0x2"
		}
		tests = append(tests, testCase{variant, "eth_call", request, valid})
		for _, method := range []string{"eth_estimateGas", "eth_createAccessList", "eth_fillTransaction", "eth_signTransaction", "eth_sendTransaction"} {
			tests = append(tests, testCase{variant, method, request, valid})
		}
		if variant == "complete envelope" {
			data, err := json.Marshal(request)
			if err != nil {
				t.Fatal(err)
			}
			var unsigned object
			if err := json.Unmarshal(data, &unsigned); err != nil {
				t.Fatal(err)
			}
			unsigned["frames"].([]any)[0].(map[string]any)["data"] = claim
			tests = append(tests, testCase{"complete envelope with claim", "eth_call", unsigned, true}, testCase{"claim is not signed", "Transaction8141", unsigned, false}, testCase{"complete envelope is signed", "Transaction8141", request, true})
		}
	}
	// Recorded hegota-devnet-0 reth request: a claim without its proof, filled by the node.
	// Its claim is converted to the hegota-devnet-1 encoding by prefixing k = m = 32.
	tests = append(tests, testCase{"recorded fill request", "eth_fillTransaction", readFrameFixture(t, "frame-fill")["request"], true})
	for _, field := range []string{"executionGas", "stateGas"} {
		frame := object{"mode": "0x1", "flags": "0x3", "target": nil, "executionGas": "0x10000", "stateGas": "0x10000", "value": "0x0", "data": "0x"}
		delete(frame, field)
		tests = append(tests, testCase{"complete frame missing " + field, "Frame", frame, false})
	}
	tests = append(tests, testCase{"frame type without frames", "eth_call", object{"type": "0x6"}, true})
	for _, method := range []string{"eth_call", "eth_estimateGas", "eth_createAccessList", "eth_fillTransaction", "eth_signTransaction", "eth_sendTransaction"} {
		tests = append(tests, testCase{"legacy request", method, object{"to": "0x1111111111111111111111111111111111111111", "input": "0x"}, true})
	}
	files, err = filepath.Glob("../../../tests/eth_call/*.io")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			if !strings.HasPrefix(line, ">> ") {
				continue
			}
			var request object
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, ">> ")), &request); err != nil {
				t.Fatal(err)
			}
			if request["method"] == "eth_call" {
				tests = append(tests, testCase{filepath.Base(file), "eth_call", request["params"].([]any)[0], true})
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
				if err := compiler.AddResource("call.json", root); err != nil {
					t.Fatal(err)
				}
				schema, err := compiler.Compile("call.json")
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
