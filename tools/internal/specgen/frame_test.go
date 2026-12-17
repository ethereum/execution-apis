package specgen

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestFrameComponents(t *testing.T) {
	generator := New()
	for _, file := range []string{"base-types.yaml", "transaction.yaml"} {
		content, err := os.ReadFile("../../../src/schemas/" + file)
		if err != nil {
			t.Fatal(err)
		}
		if err := generator.AddSchemas(content); err != nil {
			t.Fatal(err)
		}
	}
	generator.types["FrameTransactionInfo"] = object{
		"allOf": []any{
			object{"$ref": "#/components/schemas/Transaction8141Unsigned"},
			object{
				"type":       "object",
				"required":   []any{"hash"},
				"properties": object{"hash": object{"$ref": "#/components/schemas/hash32"}},
			},
		},
	}
	frame := `{"mode":"0x1","flags":"0x3","target":null,"executionGas":"0x10000","stateGas":"0x0","value":"0x0","data":"0x"}`
	// A proof frame's data is k || m || key || msg || proof; a zero msg of 32 or 40 bytes claims the signature hash.
	claim := "0x2020" + strings.Repeat("0", 24) + strings.Repeat("1", 40) + strings.Repeat("0", 64)
	leanClaim := "0x2828" + strings.Repeat("1", 80) + strings.Repeat("0", 80)
	proofFrame := func(verifier, data string) string {
		return `{"mode":"0x3","flags":"0x0","target":` + verifier + `,"executionGas":"0xc1c","stateGas":"0x0","value":"0x0","data":"` + data + `"}`
	}
	const secp256k1, leanSphincs = `"0x00000000000000000000000000000000000081a1"`, `"0x00000000000000000000000000000000000081a3"`
	contract := `"0x2222222222222222222222222222222222222222"`
	secpProof := claim + "00" + strings.Repeat("1", 128)
	proof := proofFrame(secp256k1, secpProof)
	envelope := `{"type":"0x6","chainId":"0x1","nonce":"0x0","nonceKeys":[],"from":"0x1111111111111111111111111111111111111111","frames":[` + proof + `,` + frame + `],"maxPriorityFeePerGas":"0x1","maxFee":"0x2","blobVersionedHashes":[]}`
	type testCase struct {
		name, schema, input string
		valid               bool
	}
	tests := []testCase{
		{"verify frame", "Frame", frame, true},
		{"default frame", "Frame", strings.ReplaceAll(frame, `"mode":"0x1"`, `"mode":"0x0"`), true},
		{"sender batch", "Frame", strings.ReplaceAll(strings.ReplaceAll(frame, `"mode":"0x1"`, `"mode":"0x2"`), `"flags":"0x3"`, `"flags":"0x4"`), true},
		{"empty target", "Frame", strings.ReplaceAll(frame, `null`, `"0x"`), false},
		{"invalid target", "Frame", strings.ReplaceAll(frame, `null`, `"0x1234"`), false},
		{"sender value", "Frame", strings.ReplaceAll(strings.ReplaceAll(frame, `"mode":"0x1"`, `"mode":"0x2"`), `"value":"0x0"`, `"value":"0x1"`), true},
		{"explicit target", "Frame", strings.ReplaceAll(frame, `null`, `"0x1111111111111111111111111111111111111111"`), true},
		{"zero budget", "Frame", strings.ReplaceAll(frame, `"0x10000"`, `"0x0"`), true},
		{"unknown mode", "Frame", strings.ReplaceAll(frame, `"mode":"0x1"`, `"mode":"0x4"`), false},
		{"numeric mode", "Frame", strings.ReplaceAll(frame, `"mode":"0x1"`, `"mode":1`), false},
		{"unknown flag", "Frame", strings.ReplaceAll(frame, `"flags":"0x3"`, `"flags":"0x8"`), false},
		{"batch approval", "Frame", strings.ReplaceAll(frame, `"flags":"0x3"`, `"flags":"0x5"`), false},
		{"missing target", "Frame", strings.ReplaceAll(frame, `"target":null,`, ``), true},
		{"missing budget", "Frame", strings.ReplaceAll(frame, `,"stateGas":"0x0"`, ``), false},
		{"quantity leading zero", "Frame", strings.ReplaceAll(frame, `"0x10000"`, `"0x00"`), false},
		{"unknown frame field", "Frame", strings.ReplaceAll(frame, `"data":"0x"`, `"data":"0x","to":null`), false},
		{"nested limits", "Frame", strings.ReplaceAll(frame, `"executionGas":"0x10000","stateGas":"0x0"`, `"limits":{"execution":"0x10000","state":"0x0"}`), false},
		{"malformed execution gas", "Frame", strings.ReplaceAll(frame, `"executionGas":"0x10000"`, `"executionGas":"10000"`), false},
		{"malformed state gas", "Frame", strings.ReplaceAll(frame, `"stateGas":"0x0"`, `"stateGas":0`), false},
		{"malformed calldata", "Frame", strings.ReplaceAll(frame, `"data":"0x"`, `"data":"0xzz"`), false},

		{"secp256k1 proof", "Frame", proof, true},
		{"secp256k1 claim", "Frame", proofFrame(secp256k1, claim), true},
		{"secp256k1 recovery id 1", "Frame", proofFrame(secp256k1, claim+"01"+strings.Repeat("1", 128)), true},
		{"secp256k1 recovery id 27", "Frame", proofFrame(secp256k1, claim+"1b"+strings.Repeat("1", 128)), false},
		{"short secp256k1 proof", "Frame", proofFrame(secp256k1, claim+"00"+strings.Repeat("1", 126)), false},
		{"long secp256k1 proof", "Frame", proofFrame(secp256k1, secpProof+"11"), false},
		{"unpadded secp256k1 key", "Frame", proofFrame(secp256k1, "0x2020"+strings.Repeat("1", 64)+strings.Repeat("0", 64)), false},
		{"secp256k1 40-byte msg", "Frame", proofFrame(secp256k1, "0x2028"+claim[6:]+strings.Repeat("0", 16)), false},
		{"secp256k1 zero key", "Frame", proofFrame(secp256k1, "0x2020"+strings.Repeat("0", 128)), false},
		{"checksummed verifier", "Frame", proofFrame(`"0x00000000000000000000000000000000000081A1"`, claim+"11"), false},
		{"leanSPHINCS proof", "Frame", proofFrame(leanSphincs, leanClaim+strings.Repeat("1", 2*6772)), true},
		{"leanSPHINCS claim", "Frame", proofFrame(leanSphincs, leanClaim), true},
		{"short leanSPHINCS proof", "Frame", proofFrame(leanSphincs, leanClaim+strings.Repeat("1", 2*6771)), false},
		{"long leanSPHINCS proof", "Frame", proofFrame(leanSphincs, leanClaim+strings.Repeat("1", 2*6773)), false},
		{"devnet-0 leanSPHINCS proof", "Frame", proofFrame(leanSphincs, leanClaim+strings.Repeat("1", 2*5646)), false},
		{"leanSPHINCS 32-byte msg", "Frame", proofFrame(leanSphincs, "0x2820"+strings.Repeat("1", 80)+strings.Repeat("0", 80)), false},
		{"leanSPHINCS zero key", "Frame", proofFrame(leanSphincs, "0x2828"+strings.Repeat("0", 160)), false},
		{"former P-256 verifier", "Frame", proofFrame(`"0x00000000000000000000000000000000000081a2"`, claim+"abcd"), true},
		{"contract verifier proof", "Frame", proofFrame(contract, claim+"abcd"), true},
		{"contract verifier empty proof", "Frame", proofFrame(contract, claim), true},
		{"contract verifier long claim", "Frame", proofFrame(contract, "0x4040"+strings.Repeat("1", 256)), true},
		{"contract verifier key too short", "Frame", proofFrame(contract, "0x1f20"+strings.Repeat("1", 126)), false},
		{"contract verifier msg too long", "Frame", proofFrame(contract, "0x2041"+strings.Repeat("1", 194)), false},
		{"sender verifier", "Frame", proofFrame(`null`, claim+"abcd"), true},
		{"omitted verifier", "Frame", strings.Replace(proofFrame(contract, claim), `"target":`+contract+`,`, ``, 1), true},
		{"explicit message", "Frame", proofFrame(secp256k1, claim[:70]+strings.Repeat("2", 64)+"00"+strings.Repeat("1", 128)), true},
		{"devnet-0 claim", "Frame", proofFrame(secp256k1, claim[6:]+"00"+strings.Repeat("1", 128)), false},
		{"short claim", "Frame", proofFrame(contract, claim[:132]), false},
		{"empty proof data", "Frame", proofFrame(contract, "0x"), false},
		{"proof flags", "Frame", strings.ReplaceAll(proof, `"flags":"0x0"`, `"flags":"0x1"`), false},
		{"proof batch", "Frame", strings.ReplaceAll(proof, `"flags":"0x0"`, `"flags":"0x4"`), false},
		{"proof value", "Frame", strings.ReplaceAll(proof, `"value":"0x0"`, `"value":"0x1"`), false},
		{"proof state gas", "Frame", strings.ReplaceAll(proof, `"stateGas":"0x0"`, `"stateGas":"0x1"`), false},

		{"complete envelope", "Transaction8141Unsigned", envelope, true},
		{"claim envelope", "Transaction8141Unsigned", strings.ReplaceAll(envelope, secpProof, claim), true},
		{"omitted empty lists", "Transaction8141Unsigned", strings.ReplaceAll(strings.ReplaceAll(envelope, `"nonceKeys":[],`, ``), `,"blobVersionedHashes":[]`, ``), true},
		{"composed lookup metadata", "FrameTransactionInfo", strings.Replace(envelope, `{`, `{"hash":"0x`+strings.Repeat("1", 64)+`",`, 1), true},
		{"missing lookup metadata", "FrameTransactionInfo", envelope, false},
		{"lookup metadata", "Transaction8141Unsigned", strings.Replace(envelope, `{`, `{"hash":"0x`+strings.Repeat("1", 64)+`","blockNumber":"0x1",`, 1), true},
		{"missing from", "Transaction8141Unsigned", strings.ReplaceAll(envelope, `"from":`, `"sender":`), false},
		{"short blob hash", "Transaction8141Unsigned", strings.ReplaceAll(envelope, `"blobVersionedHashes":[]`, `"blobVersionedHashes":["0x01"]`), false},
		{"nested fees", "Transaction8141Unsigned", strings.ReplaceAll(envelope, `"maxPriorityFeePerGas":"0x1","maxFee":"0x2"`, `"fees":{"maxFee":"0x2","maxPriorityFeePerGas":"0x1"}`), false},
		{"per-gas fee caps", "Transaction8141Unsigned", strings.ReplaceAll(envelope, `"maxFee":"0x2"`, `"maxFeePerGas":"0x2","maxFeePerBlobGas":"0x0"`), false},
		{"64 frames", "Transaction8141Unsigned", strings.ReplaceAll(envelope, frame, strings.TrimSuffix(strings.Repeat(frame+",", 63), ",")), true},
		{"byte type", "Transaction8141Unsigned", strings.ReplaceAll(envelope, `"type":"0x6"`, `"type":"0x06"`), false},
		{"blob envelope", "Transaction8141Unsigned", strings.ReplaceAll(envelope, `"blobVersionedHashes":[]`, `"blobVersionedHashes":["0x01`+strings.Repeat("0", 62)+`"]`), true},
		{"maximum nonce", "Transaction8141Unsigned", strings.ReplaceAll(envelope, `"nonce":"0x0"`, `"nonce":"0xffffffffffffffff"`), true},
		{"oversized nonce", "Transaction8141Unsigned", strings.ReplaceAll(envelope, `"nonce":"0x0"`, `"nonce":"0x10000000000000000"`), false},
		{"padded nonce", "Transaction8141Unsigned", strings.ReplaceAll(envelope, `"nonce":"0x0"`, `"nonce":"0x00"`), false},
		{"invalid proof frame", "Transaction8141Unsigned", strings.ReplaceAll(envelope, secpProof, claim+"11"), false},
	}
	// Keyed nonces (EIP-8250) are not active: nonceKeys is reserved and must be empty.
	for _, tc := range []struct {
		name, keys string
		valid      bool
	}{
		{"empty nonce keys", `[]`, true},
		{"zero nonce key", `["0x0"]`, false},
		{"nonce keys", `["0x1","0x10"]`, false},
		{"null nonce keys", `null`, false},
		{"scalar nonce key", `"0x1"`, false},
	} {
		input := strings.Replace(envelope, `"nonceKeys":[]`, `"nonceKeys":`+tc.keys, 1)
		for _, schema := range []string{"Transaction8141Unsigned", "Transaction8141", "TransactionSigned"} {
			tests = append(tests, testCase{tc.name, schema, input, tc.valid})
		}
	}
	// Submitted transactions carry every protocol verifier proof; fill results may carry claims only.
	for _, tc := range []struct {
		name, frame string
		signed      bool
	}{
		{"secp256k1 proof", proof, true},
		{"secp256k1 claim", proofFrame(secp256k1, claim), false},
		{"leanSPHINCS proof", proofFrame(leanSphincs, leanClaim+strings.Repeat("1", 2*6772)), true},
		{"leanSPHINCS claim", proofFrame(leanSphincs, leanClaim), false},
		{"contract verifier empty proof", proofFrame(contract, claim), true},
		{"sender verifier empty proof", proofFrame(`null`, claim), true},
	} {
		input := strings.Replace(envelope, proof, tc.frame, 1)
		tests = append(tests,
			testCase{"unsigned " + tc.name, "Transaction8141Unsigned", input, true},
			testCase{"signed " + tc.name, "Transaction8141", input, tc.signed},
			testCase{"signed " + tc.name, "TransactionSigned", input, tc.signed},
		)
	}
	for _, field := range []string{"chainId", "maxFee", "maxPriorityFeePerGas"} {
		var input map[string]any
		if err := json.Unmarshal([]byte(envelope), &input); err != nil {
			t.Fatal(err)
		}
		input["blobVersionedHashes"] = []string{"0x01" + strings.Repeat("0", 62)}
		for _, width := range []int{64, 65} {
			input[field] = "0x" + strings.Repeat("f", width)
			data, err := json.Marshal(input)
			if err != nil {
				t.Fatal(err)
			}
			tests = append(tests, testCase{field + " " + strconv.Itoa(width) + " hex digits", "Transaction8141Unsigned", string(data), true})
		}
	}
	for _, component := range []struct{ name, input string }{{"Frame", frame}, {"Frame", proof}, {"Transaction8141Unsigned", envelope}} {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(component.input), &fields); err != nil {
			t.Fatal(err)
		}
		for field, value := range fields {
			delete(fields, field)
			input, err := json.Marshal(fields)
			if err != nil {
				t.Fatal(err)
			}
			valid := component.name == "Frame" && field == "target" ||
				component.name == "Transaction8141Unsigned" && (field == "nonceKeys" || field == "blobVersionedHashes")
			tests = append(tests, testCase{component.name + " " + string(fields["mode"]) + " missing " + field, component.name, string(input), valid})
			fields[field] = value
		}
	}

	for _, expanded := range []bool{false, true} {
		for _, tc := range tests {
			mode := "referenced/"
			if expanded {
				mode = "expanded/"
			}
			t.Run(mode+tc.name, func(t *testing.T) {
				schema := generator.types[tc.schema]
				if expanded {
					var err error
					schema, err = generator.expandSchema(schema, generator.types)
					if err != nil {
						t.Fatal(err)
					}
				}
				compiler := jsonschema.NewCompiler()
				compiler.DefaultDraft(jsonschema.Draft7)
				root := object{"components": object{"schemas": repo2object(generator.types)}, "$ref": "#/components/schemas/" + tc.schema}
				if expanded {
					root = schema
				}
				if err := compiler.AddResource("frame.json", root); err != nil {
					t.Fatal(err)
				}
				compiled, err := compiler.Compile("frame.json")
				if err != nil {
					t.Fatal(err)
				}
				var input any
				if err := json.Unmarshal([]byte(tc.input), &input); err != nil {
					t.Fatal(err)
				}
				err = compiled.Validate(input)
				if (err == nil) != tc.valid {
					t.Fatalf("valid=%v, validation error: %v", tc.valid, err)
				}
			})
		}
	}
}
