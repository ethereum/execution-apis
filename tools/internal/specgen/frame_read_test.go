package specgen

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestFrameReadAPIs(t *testing.T) {
	generator := New()
	files, err := filepath.Glob("../../../src/schemas/*.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := generator.AddSchemas(content); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"transaction.yaml", "block.yaml"} {
		content, err := os.ReadFile("../../../src/eth/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if err := generator.AddMethods(content); err != nil {
			t.Fatal(err)
		}
	}
	mined := readFrameFixture(t, "frame-mined")
	pending := readFrameFixture(t, "frame-pending")
	block := readFrameFixture(t, "frame-block")
	type testCase struct {
		name, method string
		value        any
		valid        bool
	}
	var tests []testCase
	for _, method := range []string{"eth_getTransactionByHash", "eth_getTransactionByBlockHashAndIndex", "eth_getTransactionByBlockNumberAndIndex"} {
		tests = append(tests, testCase{"mined", method, mined, true}, testCase{"not found", method, nil, true})
		if method != "eth_getTransactionByBlockHashAndIndex" {
			tests = append(tests, testCase{"pending", method, pending, method == "eth_getTransactionByHash"})
		}
		// The recorded transaction leads with a secp256k1 proof frame.
		claim := mined["frames"].([]any)[0].(map[string]any)["data"].(string)[:134]
		for _, variant := range []struct {
			name  string
			valid bool
		}{
			{"empty nonce keys", true},
			{"nonce keys", false},
			{"no proof frames", true},
			{"leanSPHINCS proof", true},
			{"contract verifier 0x81a2", true},
			{"contract verifier proof", true},
			{"claim", false},
			{"invalid proof", false},
			{"missing from", false},
			{"missing hash", false},
			{"malformed hash", false},
			{"omitted blobVersionedHashes", true},
		} {
			data, err := json.Marshal(mined)
			if err != nil {
				t.Fatal(err)
			}
			var value object
			if err := json.Unmarshal(data, &value); err != nil {
				t.Fatal(err)
			}
			frames := value["frames"].([]any)
			proof := frames[0].(map[string]any)
			switch variant.name {
			case "empty nonce keys":
				value["nonceKeys"] = []any{}
			case "nonce keys":
				value["nonceKeys"] = []any{"0x1", "0x2"}
			case "no proof frames":
				value["frames"] = frames[1:]
			case "leanSPHINCS proof":
				proof["target"], proof["data"] = "0x00000000000000000000000000000000000081a3", "0x2828"+strings.Repeat("1", 80)+strings.Repeat("0", 80)+strings.Repeat("1", 2*6772)
			case "contract verifier 0x81a2":
				proof["target"], proof["data"] = "0x00000000000000000000000000000000000081a2", claim+"abcd"
			case "contract verifier proof":
				proof["target"], proof["data"] = "0x2222222222222222222222222222222222222222", claim
			case "claim":
				proof["data"] = claim
			case "invalid proof":
				proof["data"] = claim + "abcd"
			case "missing from":
				delete(value, "from")
			case "missing hash":
				delete(value, "hash")
			case "malformed hash":
				value["hash"] = "0x1234"
			case "omitted blobVersionedHashes":
				delete(value, "blobVersionedHashes")
			}
			tests = append(tests, testCase{variant.name, method, value, variant.valid})
		}
		// Reuse recorded responses to cover every existing transaction variant.
		for _, file := range []string{"get-legacy-tx.io", "get-access-list.io", "get-dynamic-fee.io", "get-blob-tx.io", "get-setcode-tx.io"} {
			content, err := os.ReadFile("../../../tests/eth_getTransactionByHash/" + file)
			if err != nil {
				t.Fatal(err)
			}
			for _, line := range strings.Split(string(content), "\n") {
				if !strings.HasPrefix(line, "<< ") {
					continue
				}
				var response object
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "<< ")), &response); err != nil {
					t.Fatal(err)
				}
				tests = append(tests, testCase{file, method, response["result"], true})
			}
		}
	}
	for _, method := range []string{"eth_getBlockByHash", "eth_getBlockByNumber"} {
		tests = append(tests, testCase{"mixed full transactions", method, block, true}, testCase{"not found", method, nil, true})
		for _, variant := range []string{"hashes", "nonce keys", "claim", "mixed hash and object"} {
			data, err := json.Marshal(block)
			if err != nil {
				t.Fatal(err)
			}
			var value object
			if err := json.Unmarshal(data, &value); err != nil {
				t.Fatal(err)
			}
			txs := value["transactions"].([]any)
			switch variant {
			case "hashes":
				for i, tx := range txs {
					txs[i] = tx.(object)["hash"]
				}
			case "nonce keys":
				txs[1].(object)["nonceKeys"] = []any{"0x1"}
			case "claim":
				proof := txs[1].(object)["frames"].([]any)[0].(object)
				proof["data"] = proof["data"].(string)[:134]
			case "mixed hash and object":
				txs[0] = txs[0].(object)["hash"]
			}
			tests = append(tests, testCase{variant, method, value, variant == "hashes"})
		}
	}
	for _, expanded := range []bool{false, true} {
		mode := "referenced/"
		if expanded {
			mode = "expanded/"
		}
		for _, tc := range tests {
			t.Run(mode+tc.method+"/"+tc.name, func(t *testing.T) {
				method := generator.methods[tc.method]
				schema := method["result"].(object)["schema"].(object)
				var root object
				if expanded {
					var err error
					root, err = generator.expandSchema(schema, generator.types)
					if err != nil {
						t.Fatal(err)
					}
				} else {
					root = object{"components": object{"schemas": repo2object(generator.types)}, "allOf": []any{schema}}
				}
				compiler := jsonschema.NewCompiler()
				compiler.DefaultDraft(jsonschema.Draft7)
				if err := compiler.AddResource("frame-read.json", root); err != nil {
					t.Fatal(err)
				}
				compiled, err := compiler.Compile("frame-read.json")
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
				err = compiled.Validate(value)
				if (err == nil) != tc.valid {
					t.Fatalf("valid=%v, validation error: %v", tc.valid, err)
				}
			})
		}
	}
}

func readFrameFixture(t *testing.T, name string) object {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var value object
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}
