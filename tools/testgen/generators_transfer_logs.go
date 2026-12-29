package testgen

import (
	"context"
	"fmt"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

var TransferLogTraceTests = MethodTests{"debug_traceCall_transfer_logs", transferLogTraceTests()}

func transferLogTraceTests() []Test {
	const sender = "0x1000000000000000000000000000000000000001"
	const parent = "0x1000000000000000000000000000000000000002"
	const child = "0x1000000000000000000000000000000000000003"
	// CALL(gas=65535, to=child, value=5, no input/output), POP.
	call := "6000600060006000600573" + child[2:] + "61fffff150"
	created := strings.ToLower(crypto.CreateAddress(common.HexToAddress(parent), 0).Hex())
	created2 := strings.ToLower(crypto.CreateAddress2(common.HexToAddress(parent), [32]byte{}, crypto.Keccak256([]byte{0})).Hex())
	var tests []Test
	for _, tc := range []struct {
		name, code, childCode, value, frame, from, to, position string
		wantLog                                                 bool
	}{
		{"transaction-value", "00", "00", "0x5", "root", sender, parent, "0x0", true},
		{"call-value", call + "00", "00", "0x0", "child", parent, child, "0x0", true},
		{"create-value", "6000600053600160006005f05000", "00", "0x0", "child", parent, created, "0x0", true},
		{"create2-value", "60006000536000600160006005f55000", "00", "0x0", "child", parent, created2, "0x0", true},
		{"selfdestruct-value", "73" + child[2:] + "ff", "00", "0x0", "root", parent, child, "0x0", true},
		{"selfdestruct-after-call", strings.Replace(call, "600573", "600073", 1) + "73" + child[2:] + "ff", "00", "0x0", "root", parent, child, "0x1", true},
		{"callee-revert", call + "00", "60006000fd", "0x0", "", "", "", "", false},
		{"parent-revert", call + "60006000fd", "00", "0x0", "", "", "", "", false},
		{"zero-value", "00", "00", "0x0", "", "", "", "", false},
	} {
		tests = append(tests, Test{
			Name: tc.name, About: "EIP-7708 transfer log placement: " + tc.name,
			SpecOnly: true, ValidationScript: callFrameCompareScript,
			Run: func(ctx context.Context, t *T) error {
				call := map[string]interface{}{"from": sender, "to": parent, "gas": "0x100000", "value": tc.value}
				cfg := callTracerCfgWith(map[string]interface{}{"withLog": true})
				cfg["stateOverrides"] = map[string]interface{}{
					sender: map[string]interface{}{"balance": "0x100000000000000000"},
					parent: map[string]interface{}{"balance": "0x5", "nonce": "0x0", "code": "0x" + tc.code},
					child:  map[string]interface{}{"code": "0x" + tc.childCode},
				}
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceCall", call, "latest", cfg); err != nil {
					return err
				}
				if err := validateCallFrame(result, callTracerOpts{withLog: true}); err != nil {
					return err
				}
				logs := transferTraceLogs(result)
				if !tc.wantLog {
					if tc.name == "parent-revert" {
						if result["error"] != "execution reverted" {
							return fmt.Errorf("parent did not reach REVERT")
						}
					} else if result["error"] != nil {
						return fmt.Errorf("unexpected root failure: %v", result["error"])
					}
					if tc.name == "callee-revert" || tc.name == "parent-revert" {
						calls, ok := result["calls"].([]interface{})
						if !ok || len(calls) != 1 {
							return fmt.Errorf("expected executed child call")
						}
						childFrame := calls[0].(map[string]interface{})
						if tc.name == "callee-revert" && childFrame["error"] != "execution reverted" {
							return fmt.Errorf("child did not reach REVERT")
						}
						if tc.name == "parent-revert" && childFrame["error"] != nil {
							return fmt.Errorf("child unexpectedly failed")
						}
					}
					if len(logs) != 0 {
						return fmt.Errorf("unexpected surviving logs: %v", logs)
					}
					return nil
				}
				if len(logs) != 1 {
					return fmt.Errorf("expected one transfer log, got %d", len(logs))
				}
				frame := result
				if tc.frame == "child" {
					calls, ok := result["calls"].([]interface{})
					if !ok || len(calls) != 1 {
						return fmt.Errorf("expected one child frame")
					}
					frame = calls[0].(map[string]interface{})
				}
				ownLogs, ok := frame["logs"].([]interface{})
				if !ok || len(ownLogs) != 1 {
					return fmt.Errorf("transfer log is not in %s frame", tc.frame)
				}
				log := ownLogs[0].(map[string]interface{})
				wantTopics := []interface{}{
					"0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef",
					"0x" + strings.Repeat("0", 24) + tc.from[2:],
					"0x" + strings.Repeat("0", 24) + tc.to[2:],
				}
				if fmt.Sprint(log["topics"]) != fmt.Sprint(wantTopics) ||
					log["address"] != "0xfffffffffffffffffffffffffffffffffffffffe" ||
					log["data"] != "0x"+strings.Repeat("0", 63)+"5" ||
					log["position"] != tc.position || log["index"] != "0x0" {
					return fmt.Errorf("unexpected transfer log: %v", log)
				}
				return nil
			},
		})
	}
	return tests
}

func transferTraceLogs(frame map[string]interface{}) []interface{} {
	logs, _ := frame["logs"].([]interface{})
	logs = append([]interface{}{}, logs...)
	calls, _ := frame["calls"].([]interface{})
	for _, child := range calls {
		logs = append(logs, transferTraceLogs(child.(map[string]interface{}))...)
	}
	return logs
}
