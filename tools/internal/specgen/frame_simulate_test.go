package specgen

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestFrameSimulateAPIs(t *testing.T) {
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
	for _, file := range []string{"../../../src/eth/execute.yaml", "../../../src/eth/transaction.yaml"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := generator.AddMethods(data); err != nil {
			t.Fatal(err)
		}
	}

	type testCase struct {
		name, schema string
		value        any
		valid        bool
	}
	var tests []testCase
	for _, variant := range []string{"success", "failure", "atomic rollback", "missing frame gas", "invalid return bytes", "malformed error"} {
		frame := object{"status": "0x1", "outcome": "succeeded", "gasUsed": "0x300", "executionGasUsed": "0x100", "stateGasUsed": "0x200", "logs": []any{}, "returnData": "0xabcd"}
		result := object{"status": "0x1", "gasUsed": "0x4000", "logs": []any{}, "returnData": "0xabcd", "payer": "0x3333333333333333333333333333333333333333", "frameResults": []any{frame}}
		valid := true
		switch variant {
		case "failure", "atomic rollback":
			result["status"], result["returnData"] = "0x0", "0xdead"
			result["error"] = object{"code": 3, "message": "execution reverted", "data": "0xdead"}
			frame["status"], frame["outcome"], frame["gasUsed"], frame["stateGasUsed"], frame["returnData"], frame["error"] = "0x0", "failed", "0x100", "0x0", "0xdead", result["error"]
			if variant == "atomic rollback" {
				result["frameResults"] = []any{
					object{"status": "0x1", "outcome": "rolledBack", "gasUsed": "0x100", "executionGasUsed": "0x100", "stateGasUsed": "0x0", "logs": []any{}, "returnData": "0xabcd"},
					frame,
					object{"status": "0x2", "outcome": "skipped", "gasUsed": "0x0", "executionGasUsed": "0x0", "stateGasUsed": "0x0", "logs": []any{}, "returnData": "0x"},
				}
			}
		case "missing frame gas":
			delete(frame, "stateGasUsed")
			valid = false
		case "invalid return bytes":
			frame["returnData"] = "not hex"
			valid = false
		case "malformed error":
			frame["error"] = object{"code": 123, "message": "unknown"}
			valid = false
		}
		tests = append(tests, testCase{variant, "CallResults", []any{result}, valid})
	}
	fullTx := readFrameFixture(t, "frame-mined")
	for _, raw := range generator.methods["eth_simulateV1"]["examples"].([]any) {
		example := raw.(object)
		tests = append(tests, testCase{example["name"].(string), "EthSimulateResult", example["result"].(object)["value"], true})
		for _, variant := range []string{"hash", "full", "nonce keys"} {
			data, err := json.Marshal(example["result"].(object)["value"])
			if err != nil {
				t.Fatal(err)
			}
			var blocks []any
			if err := json.Unmarshal(data, &blocks); err != nil {
				t.Fatal(err)
			}
			block := blocks[0].(map[string]any)
			var tx any = fullTx["hash"]
			if variant == "full" {
				tx = fullTx
			}
			if variant == "nonce keys" {
				keyed := readFrameFixture(t, "frame-mined")
				keyed["nonceKeys"] = []any{"0x1"}
				tx = keyed
			}
			block["transactions"] = []any{tx}
			block["calls"] = []any{object{"status": "0x1", "gasUsed": "0x4000", "logs": []any{}, "returnData": "0xabcd", "payer": fullTx["from"], "frameResults": []any{object{"status": "0x1", "outcome": "succeeded", "gasUsed": "0x100", "executionGasUsed": "0x100", "stateGasUsed": "0x0", "logs": []any{}, "returnData": "0xabcd"}}}}
			tests = append(tests, testCase{"frame block result " + variant, "EthSimulateResult", blocks, variant != "nonce keys"})
		}

	}
	generator.types["SimulateRequest"] = generator.methods["eth_simulateV1"]["params"].([]any)[0].(object)["schema"].(object)
	request := object{"blockStateCalls": []any{object{"calls": []any{object{"type": "0x6", "nonceKeys": []any{"0x1"}, "nonce": "0x0", "frames": []any{object{"mode": "0x1"}}}}}}}
	tests = append(tests, testCase{"keyed request", "SimulateRequest", request, false})
	// Recorded hegota-devnet-0 reth simulation: a signed proof frame, a transfer, and a reverting frame.
	// Its claim is converted to the hegota-devnet-1 encoding by prefixing k = m = 32, so its signature and hashes
	// refer to the original encoding, and each frame result gains the outcome reth does not return yet.
	recorded := readFrameFixture(t, "frame-simulate")
	tests = append(tests,
		testCase{"recorded request", "SimulateRequest", recorded["request"].([]any)[0], true},
		testCase{"recorded result", "EthSimulateResult", recorded["result"], true},
	)
	// A failed frame transaction keeps the logs of frames before the failure; other failed calls have none.
	call := recorded["result"].([]any)[0].(map[string]any)["calls"].([]any)[0].(map[string]any)
	plain := maps.Clone(call)
	delete(plain, "payer")
	delete(plain, "frameResults")
	tests = append(tests,
		testCase{"failed frame call with logs", "CallResults", []any{call}, true},
		testCase{"failed call with logs", "CallResults", []any{plain}, false},
	)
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
				if err := compiler.AddResource("simulate.json", root); err != nil {
					t.Fatal(err)
				}
				schema, err := compiler.Compile("simulate.json")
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
