package testgen

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
)

// Genesis predeploys created by hivechain for callTracer testing; the callee
// addresses are hardcoded in the calltree contract.
const (
	calltreeAddr           = "0x9dcd17433742f4c0ca53122ab541d0ba67fc27d0"
	calltreeCallmeAddr     = "0x9dcd17433742f4c0ca53122ab541d0ba67fc27d1"
	calltreeCallrevertAddr = "0x9dcd17433742f4c0ca53122ab541d0ba67fc27d3"
)

var callFrameTypes = map[string]bool{
	"CALL": true, "CALLCODE": true, "DELEGATECALL": true, "STATICCALL": true,
	"CREATE": true, "CREATE2": true, "SELFDESTRUCT": true,
}

// expectedCallTreeTypes is the subcall sequence produced by one invocation of
// the hivechain calltree contract.
var expectedCallTreeTypes = []string{
	"CALL", "CALL", "STATICCALL", "STATICCALL", "DELEGATECALL", "CALLCODE", "CALL", "CREATE",
}

// checkFieldPattern reports a violation when obj[key] is present, non-null,
// and not a string matching pattern. Missing and null fields are reported by
// the callers' presence checks.
func checkFieldPattern(me *multiError, prefix string, obj map[string]interface{}, key string, pattern *regexp.Regexp) {
	if v, ok := obj[key]; ok && v != nil {
		s, isStr := v.(string)
		if !isStr || !pattern.MatchString(s) {
			me.add("%s: field %q must match %s, got %v", prefix, key, pattern, v)
		}
	}
}

// callTracerOpts describes the tracerConfig a trace was requested with, so the
// validator can enforce config-dependent presence rules.
type callTracerOpts struct {
	onlyTopCall bool
	withLog     bool
	amsterdam   bool // set by validateRootFrameAt from the root frame
}

// validateCallFrame validates a CallFrame tree against the callTracer spec.
// All violations are collected and returned together.
//
// Key rules enforced:
//   - type, from, gas, gasUsed, input are required; type is a known mnemonic
//   - absent fields MUST be omitted, never null
//   - to MUST be present except on failed CREATE/CREATE2, where it MUST be
//     omitted
//   - value MUST be absent for STATICCALL and present for all other frame
//     types
//   - error MUST be absent on success; revertReason only alongside error
//   - calls MUST be absent when empty or when onlyTopCall is set
//   - logs MUST be absent without withLog, and on failed frames and their
//     descendants
//   - from Amsterdam, every frame reports both gas dimensions and its entry
//     reservoir. Only the root reports gasRefund.
func validateCallFrame(frame map[string]interface{}, opts callTracerOpts) error {
	var me multiError
	validateRootFrameAt("frame", frame, opts, &me)
	return me.err()
}

var stateGasPattern = regexp.MustCompile(`^(0x0|-?0x[1-9a-f][0-9a-f]{0,63})$`)

// The root's regularGasUsed identifies Amsterdam even in block traces.
func validateRootFrameAt(path string, frame map[string]interface{}, opts callTracerOpts, me *multiError) {
	_, opts.amsterdam = frame["regularGasUsed"]
	checkFieldPattern(me, path, frame, "stateGasUsed", uint256Pattern)
	if err := checkGasDimensionPresence(frame, opts.amsterdam); err != nil {
		me.add("%s: %v", path, err)
	}
	validateCallFrameAt(path, frame, opts, false, me)
}

func validateCallFrameAt(prefix string, frame map[string]interface{}, opts callTracerOpts, parentFailed bool, me *multiError) {
	for _, key := range []string{"type", "from", "gas", "gasUsed", "input"} {
		if _, ok := frame[key]; !ok {
			me.add("%s: missing required field %q", prefix, key)
		}
	}
	for key, val := range frame {
		if val == nil {
			me.add("%s: field %q MUST be omitted, not null", prefix, key)
		}
	}

	frameType, _ := frame["type"].(string)
	if frameType != "" && !callFrameTypes[frameType] {
		me.add("%s: unknown frame type %q", prefix, frameType)
	}
	checkFieldPattern(me, prefix, frame, "from", addressPattern)
	checkFieldPattern(me, prefix, frame, "to", addressPattern)
	checkFieldPattern(me, prefix, frame, "gas", uint256Pattern)
	checkFieldPattern(me, prefix, frame, "gasUsed", uint256Pattern)
	checkFieldPattern(me, prefix, frame, "value", uint256Pattern)
	checkFieldPattern(me, prefix, frame, "input", bytesPattern)
	checkFieldPattern(me, prefix, frame, "output", bytesPattern)
	checkFieldPattern(me, prefix, frame, "regularGasUsed", uint256Pattern)
	checkFieldPattern(me, prefix, frame, "gasRefund", uint256Pattern)
	checkFieldPattern(me, prefix, frame, "stateGasReservoir", uint256Pattern)
	for _, key := range []string{"regularGasUsed", "stateGasUsed", "stateGasReservoir"} {
		if _, ok := frame[key]; ok != opts.amsterdam {
			if opts.amsterdam {
				me.add("%s: %q MUST be present on every frame from Amsterdam", prefix, key)
			} else {
				me.add("%s: %q MUST be omitted before Amsterdam", prefix, key)
			}
		}
	}

	errVal, hasError := frame["error"]
	if hasError {
		if s, ok := errVal.(string); !ok || s == "" {
			me.add("%s: \"error\" must be a non-empty string when present, got %v", prefix, errVal)
		}
	}
	if _, hasReason := frame["revertReason"]; hasReason && !hasError {
		me.add("%s: \"revertReason\" MUST only be present alongside \"error\"", prefix)
	}

	_, hasTo := frame["to"]
	createFailed := (frameType == "CREATE" || frameType == "CREATE2") && hasError
	if !hasTo && !createFailed {
		me.add("%s: \"to\" MUST be present except on failed CREATE/CREATE2", prefix)
	}
	if hasTo && createFailed {
		me.add("%s: \"to\" MUST be omitted on failed CREATE/CREATE2", prefix)
	}
	_, hasValue := frame["value"]
	switch frameType {
	case "STATICCALL":
		if hasValue {
			me.add("%s: \"value\" MUST be omitted for STATICCALL", prefix)
		}
	case "CALL", "CALLCODE", "DELEGATECALL", "CREATE", "CREATE2", "SELFDESTRUCT":
		if !hasValue {
			me.add("%s: \"value\" MUST be present for %s", prefix, frameType)
		}
	}

	failed := hasError || parentFailed
	if logsVal, hasLogs := frame["logs"]; hasLogs && logsVal != nil {
		switch {
		case !opts.withLog:
			me.add("%s: \"logs\" MUST be absent without withLog", prefix)
		case failed:
			me.add("%s: \"logs\" MUST be absent on failed frames and their descendants", prefix)
		}
		logs, ok := logsVal.([]interface{})
		if !ok {
			me.add("%s: \"logs\" must be an array, got %T", prefix, logsVal)
		} else {
			if len(logs) == 0 {
				me.add("%s: \"logs\" MUST be omitted when empty", prefix)
			}
			for i, l := range logs {
				log, ok := l.(map[string]interface{})
				if !ok {
					me.add("%s: logs[%d] must be an object, got %T", prefix, i, l)
					continue
				}
				validateCallLog(fmt.Sprintf("%s.logs[%d]", prefix, i), log, me)
			}
		}
	}

	callsVal, hasCalls := frame["calls"]
	if hasCalls && callsVal != nil {
		if opts.onlyTopCall {
			me.add("%s: \"calls\" MUST be absent when onlyTopCall is set", prefix)
		}
		calls, ok := callsVal.([]interface{})
		if !ok {
			me.add("%s: \"calls\" must be an array, got %T", prefix, callsVal)
			return
		}
		if len(calls) == 0 {
			me.add("%s: \"calls\" MUST be omitted when empty", prefix)
		}
		for i, c := range calls {
			sub, ok := c.(map[string]interface{})
			if !ok {
				me.add("%s: calls[%d] must be an object, got %T", prefix, i, c)
				continue
			}
			childPath := fmt.Sprintf("%s.calls[%d]", prefix, i)
			checkFieldPattern(me, childPath, sub, "stateGasUsed", stateGasPattern)
			if _, ok := sub["gasRefund"]; ok {
				me.add("%s: gasRefund MUST only be present on the root frame", childPath)
			}
			validateCallFrameAt(childPath, sub, opts, failed, me)
		}
	}
}

func validateCallLog(prefix string, log map[string]interface{}, me *multiError) {
	for _, key := range []string{"address", "topics", "data", "position", "index"} {
		if _, ok := log[key]; !ok {
			me.add("%s: missing required field %q", prefix, key)
		}
	}
	checkFieldPattern(me, prefix, log, "address", addressPattern)
	checkFieldPattern(me, prefix, log, "data", bytesPattern)
	checkFieldPattern(me, prefix, log, "position", uint256Pattern)
	checkFieldPattern(me, prefix, log, "index", uint256Pattern)
	if topicsVal, ok := log["topics"]; ok && topicsVal != nil {
		topics, isArr := topicsVal.([]interface{})
		if !isArr {
			me.add("%s: \"topics\" must be an array, got %T", prefix, topicsVal)
			return
		}
		for i, tv := range topics {
			s, isStr := tv.(string)
			if !isStr || !bytes32Pattern.MatchString(s) {
				me.add("%s: topics[%d] must be a 32-byte hash, got %v", prefix, i, tv)
			}
		}
	}
}

// validateCallTracerBlockEntries validates a callTracer block trace response.
func validateCallTracerBlockEntries(result []interface{}, opts callTracerOpts) error {
	var me multiError
	for i, e := range result {
		prefix := fmt.Sprintf("entry[%d]", i)
		entry, ok := e.(map[string]interface{})
		if !ok {
			me.add("%s: must be an object, got %T", prefix, e)
			continue
		}
		if _, ok := entry["txHash"].(string); !ok {
			me.add("%s: missing required field \"txHash\"", prefix)
		}
		resVal, hasResult := entry["result"]
		_, hasError := entry["error"]
		if !hasResult && !hasError {
			me.add("%s: one of \"result\" or \"error\" must be present", prefix)
			continue
		}
		if hasResult {
			frame, ok := resVal.(map[string]interface{})
			if !ok {
				me.add("%s: \"result\" must be an object, got %T", prefix, resVal)
				continue
			}
			validateRootFrameAt(prefix+".result", frame, opts, &me)
		}
	}
	return me.err()
}

// frameTypes returns the type of every direct subcall of a frame.
func frameTypes(frame map[string]interface{}) []string {
	calls, _ := frame["calls"].([]interface{})
	var out []string
	for _, c := range calls {
		if sub, ok := c.(map[string]interface{}); ok {
			t, _ := sub["type"].(string)
			out = append(out, t)
		}
	}
	return out
}

var callTracerCfg = map[string]interface{}{"tracer": "callTracer"}

func callTracerCfgWith(tracerConfig map[string]interface{}) map[string]interface{} {
	return map[string]interface{}{"tracer": "callTracer", "tracerConfig": tracerConfig}
}

// lastBlockBeforeAmsterdam keeps fixtures off the Amsterdam blocks, whose
// EIP-8037 tracer fields this spec does not define yet.
func lastBlockBeforeAmsterdam(c *Chain) *types.Block {
	return c.GetBlock(int(firstForkBlock(c, "Amsterdam")) - 1)
}

var DebugTraceCall = MethodTests{
	"debug_traceCall",
	append([]Test{
		{
			Name:             "trace-call-opcode-default",
			About:            "traces a simple call with the default opcode tracer",
			SpecOnly:         true,
			ValidationScript: opcodeScript,
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				call := map[string]interface{}{
					"from":  sender,
					"to":    calltreeCallmeAddr,
					"input": "0xff01",
					"gas":   "0x100000",
				}
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceCall", call, "latest"); err != nil {
					return err
				}
				return validateOpcodeTransactionTrace(result)
			},
		},
		{
			Name:             "trace-call-omitted-block",
			About:            "traces a call with the block parameter omitted; the trace runs at the latest block",
			SpecOnly:         true,
			ValidationScript: opcodeScript,
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				call := map[string]interface{}{
					"from":  sender,
					"to":    calltreeCallmeAddr,
					"input": "0xff01",
					"gas":   "0x100000",
				}
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceCall", call); err != nil {
					return err
				}
				return validateOpcodeTransactionTrace(result)
			},
		},
		{
			Name:             "calltracer-nested",
			About:            "traces a call to the calltree contract with the callTracer at the last block before Amsterdam; the frame tree must contain CALL, STATICCALL, DELEGATECALL, CALLCODE, CREATE and SELFDESTRUCT frames",
			SpecOnly:         true,
			ValidationScript: callFrameCompareScript,
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				block := hexutil.Uint64(lastBlockBeforeAmsterdam(t.chain).NumberU64())
				call := map[string]interface{}{
					"from": sender,
					"to":   calltreeAddr,
					"gas":  "0x100000",
				}
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceCall", call, block, callTracerCfg); err != nil {
					return err
				}
				if err := validateCallFrame(result, callTracerOpts{}); err != nil {
					return err
				}
				got := frameTypes(result)
				if !slices.Equal(got, expectedCallTreeTypes) {
					return fmt.Errorf("unexpected subcall types: got %v, want %v", got, expectedCallTreeTypes)
				}
				return nil
			},
		},
		{
			Name:  "calltracer-revert",
			About: "traces a call that reverts with Error(string) at the last block before Amsterdam; the revert MUST be reported in the frame, not as a JSON-RPC error",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				block := hexutil.Uint64(lastBlockBeforeAmsterdam(t.chain).NumberU64())
				call := map[string]interface{}{
					"from":  sender,
					"to":    calltreeCallrevertAddr,
					"input": "0x0000000000000000000000000000000000000000000000000000000000000001",
					"gas":   "0x100000",
				}
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceCall", call, block, callTracerCfg); err != nil {
					return fmt.Errorf("reverted call must not produce a JSON-RPC error, got: %v", err)
				}
				if err := validateCallFrame(result, callTracerOpts{}); err != nil {
					return err
				}
				if result["error"] != "execution reverted" {
					return fmt.Errorf("expected error \"execution reverted\", got %v", result["error"])
				}
				if result["revertReason"] != "user error" {
					return fmt.Errorf("expected revertReason \"user error\", got %v", result["revertReason"])
				}
				return nil
			},
		},
		{
			Name:  "calltracer-only-top-call",
			About: "traces a call to the calltree contract with onlyTopCall at the last block before Amsterdam; only the root frame is returned",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				block := hexutil.Uint64(lastBlockBeforeAmsterdam(t.chain).NumberU64())
				call := map[string]interface{}{
					"from": sender,
					"to":   calltreeAddr,
					"gas":  "0x100000",
				}
				cfg := callTracerCfgWith(map[string]interface{}{"onlyTopCall": true})
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceCall", call, block, cfg); err != nil {
					return err
				}
				opts := callTracerOpts{onlyTopCall: true}
				if err := validateCallFrame(result, opts); err != nil {
					return err
				}
				if _, hasCalls := result["calls"]; hasCalls {
					return fmt.Errorf("calls must be absent with onlyTopCall")
				}
				return nil
			},
		},
		{
			Name:  "calltracer-state-override",
			About: "traces a call with stateOverrides replacing the callee code at the last block before Amsterdam; the trace reflects the overridden code",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				block := hexutil.Uint64(lastBlockBeforeAmsterdam(t.chain).NumberU64())
				overrideTarget := "0x00000000000000000000000000000000000000c0"
				callmeAccount, ok := t.chain.state[common.HexToAddress(calltreeCallmeAddr)]
				if !ok || len(callmeAccount.Code) == 0 {
					return fmt.Errorf("callme predeploy %s missing from chain state", calltreeCallmeAddr)
				}
				callmeCode := callmeAccount.Code
				call := map[string]interface{}{
					"from":  sender,
					"to":    overrideTarget,
					"input": "0xff01",
					"gas":   "0x100000",
				}
				cfg := map[string]interface{}{
					"tracer": "callTracer",
					"stateOverrides": map[string]interface{}{
						overrideTarget: map[string]interface{}{
							"code":  callmeCode,
							"state": map[string]interface{}{},
						},
					},
				}
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceCall", call, block, cfg); err != nil {
					return err
				}
				if err := validateCallFrame(result, callTracerOpts{}); err != nil {
					return err
				}
				if result["output"] != "0xffee" {
					return fmt.Errorf("expected overridden code output 0xffee, got %v", result["output"])
				}
				return nil
			},
		},
		{
			Name:             "calltracer-nested-state-gas-spill",
			About:            "traces two calls that set and clear a slot. The first pays state gas from gas_left. The second reports negative stateGasUsed.",
			SpecOnly:         true,
			ValidationScript: callFrameCompareScript,
			Run: func(ctx context.Context, t *T) error {
				if !t.chain.Config().IsAmsterdam(t.chain.Head().Number(), t.chain.Head().Time()) {
					return fmt.Errorf("head block is not at or after Amsterdam")
				}
				sender, _ := t.chain.GetSender(0)
				const (
					parent = "0x00000000000000000000000000000000000000c1"
					child  = "0x00000000000000000000000000000000000000c2"
				)
				// The gas limit is below the EIP-7825 cap, so the state-gas
				// reservoir is empty and the child's SSTORE draws its state gas
				// from gas_left.
				call := map[string]interface{}{
					"from": sender,
					"to":   parent,
					"gas":  "0x100000",
				}
				cfg := map[string]interface{}{
					"tracer": "callTracer",
					"stateOverrides": map[string]interface{}{
						// Call the same child twice.
						parent: map[string]interface{}{"code": "0x5f5f5f5f5f60c25af1505f5f5f5f5f60c25af15000", "state": map[string]interface{}{}},
						// SSTORE(1, ISZERO(SLOAD(1))) STOP
						child: map[string]interface{}{"code": "0x6001541560015500", "state": map[string]interface{}{}},
					},
				}
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceCall", call, "latest", cfg); err != nil {
					return err
				}
				if err := validateCallFrame(result, callTracerOpts{}); err != nil {
					return err
				}
				calls, _ := result["calls"].([]interface{})
				if len(calls) != 2 {
					return fmt.Errorf("expected two nested calls, got %d", len(calls))
				}
				set, clear := calls[0].(map[string]interface{}), calls[1].(map[string]interface{})
				if set["error"] != nil || clear["error"] != nil {
					return fmt.Errorf("nested calls failed: set %v, clear %v", set["error"], clear["error"])
				}
				charge, err := hexField(set, "stateGasUsed")
				if err != nil {
					return err
				}
				if charge == 0 || clear["stateGasUsed"] != "-"+hexutil.EncodeUint64(charge) {
					return fmt.Errorf("expected opposite state gas charges, got %v and %v", set["stateGasUsed"], clear["stateGasUsed"])
				}
				return nil
			},
		},
		{
			Name:             "calltracer-failed-frame-logs",
			About:            "traces a call with withLog and stateOverrides at the last block before Amsterdam; a child frame logs, makes a logging call that succeeds, then halts on INVALID, so neither log is reported, and the root log after it takes index 0",
			SpecOnly:         true,
			ValidationScript: callFrameCompareScript,
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				block := hexutil.Uint64(lastBlockBeforeAmsterdam(t.chain).NumberU64())
				const (
					rootAddr       = "0x00000000000000000000000000000000000000c1"
					failingAddr    = "0x00000000000000000000000000000000000000c2"
					grandchildAddr = "0x00000000000000000000000000000000000000c3"
				)
				grandchildCode := "0x60006000a000"
				failingCode := "0x60006000a0" + "6000600060006000600073" + grandchildAddr[2:] + "5af150" + "fe"
				rootCode := "0x6000600060006000600073" + failingAddr[2:] + "62010000f150" + "60006000a000"
				call := map[string]interface{}{
					"from": sender,
					"to":   rootAddr,
					"gas":  "0x100000",
				}
				cfg := callTracerCfgWith(map[string]interface{}{"withLog": true})
				cfg["stateOverrides"] = map[string]interface{}{
					rootAddr:       map[string]interface{}{"code": rootCode},
					failingAddr:    map[string]interface{}{"code": failingCode},
					grandchildAddr: map[string]interface{}{"code": grandchildCode},
				}
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceCall", call, block, cfg); err != nil {
					return err
				}
				if err := validateCallFrame(result, callTracerOpts{withLog: true}); err != nil {
					return err
				}
				logs, _ := result["logs"].([]interface{})
				if len(logs) != 1 {
					return fmt.Errorf("root frame must carry exactly its own log, got %v", result["logs"])
				}
				if index := logs[0].(map[string]interface{})["index"]; index != "0x0" {
					return fmt.Errorf("root log index must be 0x0, got %v", index)
				}
				calls, _ := result["calls"].([]interface{})
				if len(calls) != 1 {
					return fmt.Errorf("root frame must have one call, got %d", len(calls))
				}
				failing := calls[0].(map[string]interface{})
				if _, ok := failing["error"]; !ok {
					return fmt.Errorf("child frame must fail")
				}
				grandchildren, _ := failing["calls"].([]interface{})
				if len(grandchildren) != 1 {
					return fmt.Errorf("failing frame must have one call, got %d", len(grandchildren))
				}
				if _, ok := grandchildren[0].(map[string]interface{})["error"]; ok {
					return fmt.Errorf("grandchild frame must succeed")
				}
				return nil
			},
		},
		stateGasRefillTest(),
		{
			Name:  "calltracer-block-param-hash",
			About: "traces a call with the block given by the hash of the last block before Amsterdam",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				call := map[string]interface{}{
					"from":  sender,
					"to":    calltreeCallmeAddr,
					"input": "0xff01",
					"gas":   "0x100000",
				}
				var result map[string]interface{}
				hash := lastBlockBeforeAmsterdam(t.chain).Hash()
				if err := t.rpc.CallContext(ctx, &result, "debug_traceCall", call, hash, callTracerCfg); err != nil {
					return err
				}
				if err := validateCallFrame(result, callTracerOpts{}); err != nil {
					return err
				}
				if result["output"] != "0xffee" {
					return fmt.Errorf("expected output 0xffee, got %v", result["output"])
				}
				return nil
			},
		},
		{
			Name:  "calltracer-invalid-block",
			About: "traces a call at a non-existent block; an error is expected",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				call := map[string]interface{}{
					"from": sender,
					"to":   calltreeCallmeAddr,
					"gas":  "0x100000",
				}
				err := t.rpc.CallContext(ctx, nil, "debug_traceCall", call, "0xfffffffff", callTracerCfg)
				if err == nil {
					return fmt.Errorf("expected error for non-existent block")
				}
				return nil
			},
		},
		{
			Name:  "trace-call-block-override-withdrawals-32602",
			About: "traces a call with a withdrawals block override; the client rejects it with -32602",
			Run: func(ctx context.Context, t *T) error {
				return traceCallRejectsBlockOverride(ctx, t, map[string]interface{}{
					"withdrawals": []map[string]interface{}{{"index": "0x0", "validatorIndex": "0x0", "address": calltreeCallmeAddr, "amount": "0x1"}},
				})
			},
		},
		{
			Name:  "trace-call-block-override-empty-withdrawals-32602",
			About: "traces a call with an empty withdrawals block override; the client rejects it with -32602",
			Run: func(ctx context.Context, t *T) error {
				return traceCallRejectsBlockOverride(ctx, t, map[string]interface{}{"withdrawals": []interface{}{}})
			},
		},
	}, append(forkTraceTests(), haltTraceTests()...)...),
}

// traceCallRejectsBlockOverride fails the fill unless the reference client
// answers with -32602, so a stale geth pin cannot record -32000.
func traceCallRejectsBlockOverride(ctx context.Context, t *T, overrides map[string]interface{}) error {
	sender, _ := t.chain.GetSender(0)
	call := map[string]interface{}{
		"from":  sender,
		"to":    calltreeCallmeAddr,
		"input": "0xff01",
		"gas":   "0x100000",
	}
	cfg := map[string]interface{}{"tracer": "callTracer", "blockOverrides": overrides}
	hash := lastBlockBeforeAmsterdam(t.chain).Hash()
	err := t.rpc.CallContext(ctx, nil, "debug_traceCall", call, hash, cfg)
	var rpcErr rpc.Error
	if !errors.As(err, &rpcErr) || rpcErr.ErrorCode() != -32602 {
		return fmt.Errorf("expected error -32602, got %v", err)
	}
	return nil
}
