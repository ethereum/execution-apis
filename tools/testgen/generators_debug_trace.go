package testgen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	gethrpc "github.com/ethereum/go-ethereum/rpc"
)

// bytes32Pattern matches a 0x-prefixed, 32-byte (64 lowercase hex character) value.
var bytes32Pattern = regexp.MustCompile(`^0x[0-9a-f]{64}$`)

// uint256Pattern matches a 0x-prefixed uint256 quantity in canonical form.
var uint256Pattern = regexp.MustCompile(`^0x(0|[1-9a-f][0-9a-f]{0,63})$`)

// addressPattern matches a 20-byte hex address, mixed case like the spec's
// address base type.
var addressPattern = regexp.MustCompile(`^0x[0-9a-fA-F]{40}$`)

// bytesPattern matches 0x-prefixed hex data of any whole-byte length.
var bytesPattern = regexp.MustCompile(`^0x([0-9a-f]{2})*$`)

// multiError collects multiple validation errors and formats them as one.
type multiError struct {
	errs []string
}

func (m *multiError) add(format string, args ...interface{}) {
	m.errs = append(m.errs, fmt.Sprintf(format, args...))
}

func (m *multiError) err() error {
	if len(m.errs) == 0 {
		return nil
	}
	return errors.New(strings.Join(m.errs, "\n  "))
}

func asNonNegativeInteger(v interface{}) (float64, bool) {
	n, ok := v.(float64)
	if !ok {
		return 0, false
	}
	if n < 0 || math.Trunc(n) != n {
		return 0, false
	}
	return n, true
}

// validateStructLog validates a single StructLog entry against the opcode tracer spec.
// All violations are collected and returned together.
//
// Key rules enforced:
//   - pc, gas, gasCost, depth, op are required
//   - error MUST be absent when no error (not null, not "")
//   - stack values MUST be canonical 0x-prefixed uint256 hex
//   - memory values MUST be 0x-prefixed, 64-char hex (bytes32)
//   - storage keys/values MUST be 0x-prefixed, 64-char hex (bytes32)
//   - storage MUST be absent (not {}) at non-SLOAD/SSTORE opcodes
func validateStructLog(i int, log map[string]interface{}) error {
	var me multiError
	prefix := fmt.Sprintf("structLogs[%d]", i)

	// Required integer fields with bounds.
	for _, field := range []string{"pc", "gas", "gasCost", "depth"} {
		v, ok := log[field]
		if !ok {
			me.add("%s: missing required field %q", prefix, field)
			continue
		}
		n, ok := asNonNegativeInteger(v)
		if !ok {
			me.add("%s: field %q must be a non-negative integer, got %v (%T)", prefix, field, v, v)
			continue
		}
		if field == "depth" && n < 1 {
			me.add("%s: field %q must be >= 1, got %v", prefix, field, n)
		}
	}

	// Required string field: op.
	opVal, ok := log["op"]
	opStr := ""
	if !ok {
		me.add("%s: missing required field \"op\"", prefix)
	} else if s, ok := opVal.(string); !ok {
		me.add("%s: field \"op\" must be a string, got %T", prefix, opVal)
	} else if s == "" {
		me.add("%s: field \"op\" must not be empty", prefix)
	} else {
		opStr = s
	}

	// error: MUST be absent when no error occurred.
	// Clients MUST NOT include this field as null or as an empty string.
	if errVal, exists := log["error"]; exists {
		if errVal == nil {
			me.add("%s: \"error\" MUST be absent when no error (got null)", prefix)
		} else if errStr, ok := errVal.(string); !ok {
			me.add("%s: \"error\" must be a string, got %T", prefix, errVal)
		} else if errStr == "" {
			me.add("%s: \"error\" MUST be absent when no error (got empty string)", prefix)
		}
	}

	// stack: if present, each element must be canonical uint256 hex.
	if stackVal, exists := log["stack"]; exists {
		if stack, ok := stackVal.([]interface{}); !ok {
			me.add("%s: \"stack\" must be an array, got %T", prefix, stackVal)
		} else {
			for j, item := range stack {
				s, ok := item.(string)
				if !ok {
					me.add("%s: stack[%d] must be a string, got %T", prefix, j, item)
				} else if !uint256Pattern.MatchString(s) {
					me.add("%s: stack[%d] must be canonical 0x-prefixed uint256 hex, got %q", prefix, j, s)
				}
			}
		}
	}

	// memory: if present, each element must be a valid bytes32.
	if memVal, exists := log["memory"]; exists {
		if mem, ok := memVal.([]interface{}); !ok {
			me.add("%s: \"memory\" must be an array, got %T", prefix, memVal)
		} else {
			for j, item := range mem {
				s, ok := item.(string)
				if !ok {
					me.add("%s: memory[%d] must be a string, got %T", prefix, j, item)
				} else if !bytes32Pattern.MatchString(s) {
					me.add("%s: memory[%d] must be 0x-prefixed 32-byte hex (got %q)", prefix, j, s)
				}
			}
		}
	}

	// returnData: if present, must be a 0x-prefixed hex string.
	if rdVal, exists := log["returnData"]; exists {
		if rd, ok := rdVal.(string); !ok {
			me.add("%s: \"returnData\" must be a string, got %T", prefix, rdVal)
		} else if _, err := hexutil.Decode(rd); err != nil {
			me.add("%s: \"returnData\" must be valid 0x-prefixed hex bytes (got %q): %v", prefix, rd, err)
		}
	}

	// refund: optional, but must be a non-negative integer when present.
	if refundVal, exists := log["refund"]; exists {
		if _, ok := asNonNegativeInteger(refundVal); !ok {
			me.add("%s: \"refund\" must be a non-negative integer, got %v (%T)", prefix, refundVal, refundVal)
		}
	}

	// storage: if present, must only appear at SLOAD/SSTORE; must not be empty object; keys/values must be bytes32.
	if storageVal, exists := log["storage"]; exists {
		if storageVal == nil {
			me.add("%s: \"storage\" MUST be absent (not null)", prefix)
		} else if storage, ok := storageVal.(map[string]interface{}); !ok {
			me.add("%s: \"storage\" must be an object, got %T", prefix, storageVal)
		} else {
			// An empty storage object must be absent, not present as {}.
			if len(storage) == 0 {
				me.add("%s: \"storage\" MUST be absent (not {}) when no storage slots have been accessed", prefix)
			}
			// Storage is only valid at SLOAD and SSTORE opcodes.
			if opStr != "" && opStr != "SLOAD" && opStr != "SSTORE" {
				me.add("%s: \"storage\" MUST be absent at %q opcode (only SLOAD and SSTORE may populate storage)", prefix, opStr)
			}
			for k, v := range storage {
				if !bytes32Pattern.MatchString(k) {
					me.add("%s: storage key %q must be 0x-prefixed 32-byte hex", prefix, k)
				}
				vs, ok := v.(string)
				if !ok {
					me.add("%s: storage value for key %q must be a string, got %T", prefix, k, v)
				} else if !bytes32Pattern.MatchString(vs) {
					me.add("%s: storage value for key %q must be 0x-prefixed 32-byte hex (got %q)", prefix, k, vs)
				}
			}
		}
	}

	return me.err()
}

// validateOpcodeTransactionTrace validates a decoded debug_traceTransaction response
// for compliance with the execution-apis opcode tracer specification.
// All violations across all structLogs are collected and returned together.
//
// Key rules enforced:
//   - gas, failed, returnValue, structLogs are required
//   - returnValue MUST be "0x" (not "") when empty
//   - each structLog is validated by validateStructLog
func validateOpcodeTransactionTrace(result map[string]interface{}) error {
	var me multiError

	// Required top-level fields.
	for _, field := range []string{"gas", "failed", "returnValue", "structLogs"} {
		if _, ok := result[field]; !ok {
			me.add("missing required field %q", field)
		}
	}
	// Return early if required fields are absent — remaining checks would panic.
	if err := me.err(); err != nil {
		return err
	}

	// gas: must be a non-negative integer.
	if _, ok := asNonNegativeInteger(result["gas"]); !ok {
		me.add("\"gas\" must be a non-negative integer, got %v (%T)", result["gas"], result["gas"])
	}

	// failed: must be a boolean.
	if _, ok := result["failed"].(bool); !ok {
		me.add("\"failed\" must be a boolean, got %T", result["failed"])
	}

	// returnValue: must be a 0x-prefixed hex string.
	// Empty return value MUST be "0x", not "".
	if rv, ok := result["returnValue"].(string); !ok {
		me.add("\"returnValue\" must be a string, got %T", result["returnValue"])
	} else if _, err := hexutil.Decode(rv); err != nil {
		me.add("\"returnValue\" must be valid 0x-prefixed hex bytes; empty return value must be \"0x\" not \"\" (got %q): %v", rv, err)
	}

	// structLogs: must be an array; validate each entry.
	logsVal, ok := result["structLogs"].([]interface{})
	if !ok {
		me.add("\"structLogs\" must be an array, got %T", result["structLogs"])
	} else {
		for i, logVal := range logsVal {
			log, ok := logVal.(map[string]interface{})
			if !ok {
				me.add("structLogs[%d] must be an object, got %T", i, logVal)
				continue
			}
			if err := validateStructLog(i, log); err != nil {
				me.add("%s", err.Error())
			}
		}
	}

	return me.err()
}

func validateOpcodeBlockTraceResult(block *types.Block, result []map[string]interface{}) error {
	if len(result) != block.Transactions().Len() {
		return fmt.Errorf("expected %d trace entries (one per tx), got %d", block.Transactions().Len(), len(result))
	}
	for i, entry := range result {
		// txHash must be present and be a valid 32-byte hex hash.
		txHashVal, ok := entry["txHash"]
		if !ok {
			return fmt.Errorf("entry[%d]: missing required field \"txHash\"", i)
		}
		txHash, ok := txHashVal.(string)
		if !ok {
			return fmt.Errorf("entry[%d]: \"txHash\" must be a string, got %T", i, txHashVal)
		}
		if !bytes32Pattern.MatchString(txHash) {
			return fmt.Errorf("entry[%d]: \"txHash\" must be 0x-prefixed 32-byte hex (got %q)", i, txHash)
		}
		// txHash must match the actual transaction in the block.
		wantHash := block.Transactions()[i].Hash().Hex()
		if !strings.EqualFold(txHash, wantHash) {
			return fmt.Errorf("entry[%d]: \"txHash\" mismatch (got %q, want %q)", i, txHash, wantHash)
		}
		// result must be present and conform to OpcodeTransactionTrace.
		resultVal, ok := entry["result"]
		if !ok {
			return fmt.Errorf("entry[%d]: missing required field \"result\"", i)
		}
		traceResult, ok := resultVal.(map[string]interface{})
		if !ok {
			return fmt.Errorf("entry[%d]: \"result\" must be an object, got %T", i, resultVal)
		}
		if err := validateOpcodeTransactionTrace(traceResult); err != nil {
			return fmt.Errorf("entry[%d]: %w", i, err)
		}
	}
	return nil
}

func validateReturnDataFieldBehavior(logs []interface{}, expectPresent bool) error {
	for i, logVal := range logs {
		log, ok := logVal.(map[string]interface{})
		if !ok {
			return fmt.Errorf("structLogs[%d] must be an object, got %T", i, logVal)
		}
		rd, hasReturnData := log["returnData"]
		if !expectPresent && hasReturnData {
			return fmt.Errorf("structLogs[%d]: \"returnData\" MUST be absent when enableReturnData=false", i)
		}
		if hasReturnData {
			rdStr, ok := rd.(string)
			if !ok {
				return fmt.Errorf("structLogs[%d]: \"returnData\" must be a string, got %T", i, rd)
			}
			if _, err := hexutil.Decode(rdStr); err != nil {
				return fmt.Errorf("structLogs[%d]: \"returnData\" must be valid 0x-prefixed hex bytes (got %q): %v", i, rdStr, err)
			}
		}
	}
	return nil
}

func countOpcodeOccurrences(logs []interface{}, opcode string) int {
	count := 0
	for _, logVal := range logs {
		log, ok := logVal.(map[string]interface{})
		if !ok {
			continue
		}
		if op, ok := log["op"].(string); ok && op == opcode {
			count++
		}
	}
	return count
}

func validateStorageSnapshotProgression(logs []interface{}) error {
	wantSlots := []string{
		"0x0000000000000000000000000000000000000000000000000000000000000002",
		"0x0000000000000000000000000000000000000000000000000000000000000003",
		"0x0000000000000000000000000000000000000000000000000000000000000004",
	}
	sstoreSeen := 0
	for i, logVal := range logs {
		log, ok := logVal.(map[string]interface{})
		if !ok {
			return fmt.Errorf("structLogs[%d] must be an object, got %T", i, logVal)
		}
		op, _ := log["op"].(string)
		if op != "SSTORE" {
			continue
		}
		if sstoreSeen >= len(wantSlots) {
			break
		}
		storage, ok := log["storage"].(map[string]interface{})
		if !ok {
			return fmt.Errorf("structLogs[%d]: expected storage object at %s", i, op)
		}
		if len(storage) != sstoreSeen+1 {
			return fmt.Errorf("structLogs[%d]: expected %d storage entries after %dth SSTORE, got %d", i, sstoreSeen+1, sstoreSeen+1, len(storage))
		}
		for j := 0; j <= sstoreSeen; j++ {
			got, ok := storage[wantSlots[j]].(string)
			if !ok {
				return fmt.Errorf("structLogs[%d]: missing storage value for slot %s", i, wantSlots[j])
			}
			if got != wantSlots[j] {
				return fmt.Errorf("structLogs[%d]: storage value mismatch for slot %s (got %s, want %s)", i, wantSlots[j], got, wantSlots[j])
			}
		}
		sstoreSeen++
	}
	if sstoreSeen != len(wantSlots) {
		return fmt.Errorf("expected at least %d SSTORE snapshots, got %d", len(wantSlots), sstoreSeen)
	}
	return nil
}

// traceScript validates against the tracer's own schema because the method's
// anyOf result has a named-tracer branch that accepts any value. compare also
// requires the recorded result, except for values the spec leaves to clients.
func traceScript(schema string, block, compare bool) string {
	pointer := "#/components/schemas/" + schema
	validate := fmt.Sprintf("openrpc.validate(%q, result);", pointer)
	if block {
		validate = fmt.Sprintf("for (const entry of result) openrpc.validate(%q, entry);", pointer)
	}
	script := `
let method;
for (const m of messages) {
	if (m.send) {
		method = m.send.method;
		continue;
	}
	if (!method.startsWith("debug_trace")) continue;
	if (m.response.error) throw new Error("unexpected error response: " + JSON.stringify(m.response.error));
	const result = m.response.result;
	` + validate
	if !compare {
		return script + "\n}\n"
	}
	return script + `
	const d = diff(mask(m.expected.result), mask(result), "result");
	if (d) throw new Error("response differs from the fixture at " + d);
}

// Clears what the spec leaves to the client: callTracer error text other than
// REVERT and the text of a Panic revertReason.
function mask(v) {
	if (Array.isArray(v)) {
		v.forEach(mask);
	} else if (v !== null && typeof v === "object") {
		if (typeof v.error === "string" && v.error !== "execution reverted") v.error = "*";
		if (typeof v.revertReason === "string" && /^0x4e487b71/.test(v.output)) v.revertReason = "*";
		Object.values(v).forEach(mask);
	}
	return v;
}

function diff(want, got, path) {
	if (Array.isArray(want) || Array.isArray(got)) {
		if (!Array.isArray(want) || !Array.isArray(got)) return path + ": got " + JSON.stringify(got);
		if (want.length !== got.length) return path + ": got " + got.length + " items, want " + want.length;
		for (let i = 0; i < want.length; i++) {
			const d = diff(want[i], got[i], path + "[" + i + "]");
			if (d) return d;
		}
		return "";
	}
	if (want !== null && got !== null && typeof want === "object" && typeof got === "object") {
		for (const k of new Set(Object.keys(want).concat(Object.keys(got)))) {
			if (!(k in got)) return path + "." + k + ": missing";
			if (!(k in want)) return path + "." + k + ": unexpected field";
			const d = diff(want[k], got[k], path + "." + k);
			if (d) return d;
		}
		return "";
	}
	return want === got ? "" : path + ": got " + JSON.stringify(got) + ", want " + JSON.stringify(want);
}
`
}

var (
	callFrameCompareScript = traceScript("CallFrame", false, true)
	callBlockCompareScript = traceScript("CallTracerBlockEntry", true, true)
	opcodeScript           = traceScript("OpcodeTransactionTrace", false, false)
	opcodeBlockScript      = traceScript("OpcodeBlockTransactionTrace", true, false)
)

// structLogTrace holds the fields of an opcode trace that the failing-step
// cases check at fill time.
type structLogTrace struct {
	Failed      bool          `json:"failed"`
	ReturnValue hexutil.Bytes `json:"returnValue"`
	StructLogs  []struct {
		Op                string  `json:"op"`
		GasCost           uint64  `json:"gasCost"`
		StateGasCost      *int64  `json:"stateGasCost"`
		StateGasReservoir *int64  `json:"stateGasReservoir"`
		Depth             int     `json:"depth"`
		Error             *string `json:"error"`
	} `json:"structLogs"`
}

// traceFailingSteps traces a mined transaction with the default opcode logger
// and checks the result with checkFailingSteps.
func traceFailingSteps(ctx context.Context, t *T, hash common.Hash, wantFaults ...string) (*structLogTrace, error) {
	var raw json.RawMessage
	if err := t.rpc.CallContext(ctx, &raw, "debug_traceTransaction", hash); err != nil {
		return nil, err
	}
	return checkFailingSteps(raw, wantFaults...)
}

// checkFailingSteps checks an opcode trace against the opcode tracer schema
// rules, and it checks that the steps with an error are exactly wantFaults (as
// "OP@depth"), each with a gasCost of 0 and no stateGasCost.
func checkFailingSteps(raw json.RawMessage, wantFaults ...string) (*structLogTrace, error) {
	var result map[string]interface{}
	if err := json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	if err := validateOpcodeTransactionTrace(result); err != nil {
		return nil, err
	}
	var trace structLogTrace
	if err := json.Unmarshal(raw, &trace); err != nil {
		return nil, err
	}
	var faults []string
	for i, log := range trace.StructLogs {
		if log.Error == nil {
			continue
		}
		faults = append(faults, fmt.Sprintf("%s@%d", log.Op, log.Depth))
		if log.GasCost != 0 {
			return nil, fmt.Errorf("structLogs[%d]: failing %s step has gasCost %d, want 0", i, log.Op, log.GasCost)
		}
		if log.StateGasCost != nil {
			return nil, fmt.Errorf("structLogs[%d]: failing %s step has stateGasCost %d, want it omitted", i, log.Op, *log.StateGasCost)
		}
	}
	if !slices.Equal(faults, wantFaults) {
		return nil, fmt.Errorf("failing steps %v, want %v", faults, wantFaults)
	}
	return &trace, nil
}

// lastTxIn returns the last record mined in a block that matches.
func lastTxIn(t *T, txs []CallTreeTxInfo, desc string, match func(*types.Block) bool) (common.Hash, error) {
	var hash common.Hash
	for _, tx := range txs {
		if match(t.chain.GetBlock(int(tx.Block))) {
			hash = tx.TxHash
		}
	}
	if hash == (common.Hash{}) {
		return hash, fmt.Errorf("no transaction %s", desc)
	}
	return hash, nil
}

// structLogCompareScript validates against OpcodeTransactionTrace because the
// method's anyOf result has a named-tracer branch that accepts any value, such
// as an empty error. It then requires the recorded result, except for the
// error text of a failing step, which the spec leaves to the client. The text
// is replaced only when both the fixture and the response have a non-empty
// string.
const structLogCompareScript = `
let method;
for (const m of messages) {
	if (m.send) {
		method = m.send.method;
		continue;
	}
	if (!method.startsWith("debug_trace")) continue;
	if (m.response.error) throw new Error("unexpected error response: " + JSON.stringify(m.response.error));
	const result = m.response.result;
	openrpc.validate("#/components/schemas/OpcodeTransactionTrace", result);
	const d = diff(m.expected.result, result, "result");
	if (d) throw new Error("response differs from the fixture at " + d);
}

function errorText(v) {
	return typeof v === "string" && v !== "";
}

function diff(want, got, path) {
	if (Array.isArray(want) || Array.isArray(got)) {
		if (!Array.isArray(want) || !Array.isArray(got)) return path + ": got " + JSON.stringify(got);
		if (want.length !== got.length) return path + ": got " + got.length + " items, want " + want.length;
		for (let i = 0; i < want.length; i++) {
			const d = diff(want[i], got[i], path + "[" + i + "]");
			if (d) return d;
		}
		return "";
	}
	if (want !== null && got !== null && typeof want === "object" && typeof got === "object") {
		const step = /\.structLogs\[\d+\]$/.test(path);
		for (const k of new Set(Object.keys(want).concat(Object.keys(got)))) {
			if (!(k in got)) return path + "." + k + ": missing";
			if (!(k in want)) return path + "." + k + ": unexpected field";
			if (step && k === "error" && errorText(want[k]) && errorText(got[k])) continue;
			const d = diff(want[k], got[k], path + "." + k);
			if (d) return d;
		}
		return "";
	}
	return want === got ? "" : path + ": got " + JSON.stringify(got) + ", want " + JSON.stringify(want);
}
`

// DebugTraceTransaction tests the debug_traceTransaction method.
var DebugTraceTransaction = MethodTests{
	"debug_traceTransaction",
	[]Test{
		{
			Name:  "trace-legacy-transfer",
			About: "traces a legacy EOA-to-EOA value transfer; structLogs must be empty since no EVM code runs",
			Run: func(ctx context.Context, t *T) error {
				tx := t.chain.txinfo.LegacyTransfers[0]
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceTransaction", tx.TxHash); err != nil {
					return err
				}
				if err := validateOpcodeTransactionTrace(result); err != nil {
					return err
				}
				// EOA-to-EOA transfers execute no EVM code; structLogs MUST be empty.
				logs := result["structLogs"].([]interface{})
				if len(logs) != 0 {
					return fmt.Errorf("EOA-to-EOA value transfer must produce 0 structLogs, got %d", len(logs))
				}
				return nil
			},
		},
		{
			Name:             "trace-contract-call",
			About:            "traces a contract call transaction; validates spec compliance of structLogs including stack encoding, error field behavior, and optional storage encoding",
			SpecOnly:         true,
			ValidationScript: opcodeScript,
			Run: func(ctx context.Context, t *T) error {
				tx := t.chain.FindTransaction("legacy tx with input data", matchLegacyTxWithInput)
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceTransaction", tx.Hash()); err != nil {
					return err
				}
				if err := validateOpcodeTransactionTrace(result); err != nil {
					return err
				}
				// Contract calls execute EVM code and must produce at least one structLog.
				logs := result["structLogs"].([]interface{})
				if len(logs) == 0 {
					return fmt.Errorf("expected at least one structLog for contract call, got 0")
				}
				return nil
			},
		},
		{
			Name:  "trace-revert",
			About: "traces a transaction whose root frame reverts; the REVERT step completes, so it reports its gas cost and has no error, and returnValue is the revert data",
			Run: func(ctx context.Context, t *T) error {
				// Before Amsterdam, the trace has no EIP-8037 state-gas fields.
				hash, err := lastTxIn(t, t.chain.txinfo.CallRevertTxs, "before Amsterdam", func(b *types.Block) bool {
					return !t.chain.Config().IsAmsterdam(b.Number(), b.Time())
				})
				if err != nil {
					return err
				}
				trace, err := traceFailingSteps(ctx, t, hash)
				if err != nil {
					return err
				}
				if !trace.Failed {
					return fmt.Errorf("expected a failed transaction")
				}
				if len(trace.ReturnValue) == 0 {
					return fmt.Errorf("expected the revert data in returnValue")
				}
				last := trace.StructLogs[len(trace.StructLogs)-1]
				if last.Op != "REVERT" || last.Depth != 1 {
					return fmt.Errorf("last step is %s at depth %d, want REVERT at depth 1", last.Op, last.Depth)
				}
				return nil
			},
		},
		{
			Name:             "trace-nested-revert-and-halt",
			About:            "traces a calltree contract invocation; a child frame reverts without an error, and another child halts on an SSTORE in a static context with one entry that has an error and a gasCost of 0",
			SpecOnly:         true,
			ValidationScript: structLogCompareScript,
			Run: func(ctx context.Context, t *T) error {
				// The calltree reads opcode 0x44. Before the merge it is DIFFICULTY in
				// every client; after it the spec names it PREVRANDAO, which geth does
				// not yet do.
				hash, err := lastTxIn(t, t.chain.txinfo.CallTreeTxs, "before the merge", func(b *types.Block) bool {
					return b.Difficulty().Sign() > 0
				})
				if err != nil {
					return err
				}
				trace, err := traceFailingSteps(ctx, t, hash, "SSTORE@2")
				if err != nil {
					return err
				}
				if trace.Failed {
					return fmt.Errorf("expected a successful transaction")
				}
				for _, log := range trace.StructLogs {
					if log.Op == "REVERT" && log.Depth == 2 {
						return nil
					}
				}
				return fmt.Errorf("expected a REVERT step at depth 2")
			},
		},
		{
			Name:             "trace-state-gas-oog",
			About:            "traces an Amsterdam transaction whose SSTORE runs out of gas on the EIP-8037 state-gas charge; the failing step has one entry with an error, a gasCost of 0 and no stateGasCost",
			SpecOnly:         true,
			ValidationScript: structLogCompareScript,
			Run: func(ctx context.Context, t *T) error {
				var hash common.Hash
				for _, tx := range t.chain.txinfo.DynamicFeeEmit {
					block := t.chain.GetBlock(int(tx.Block))
					if t.chain.Config().IsAmsterdam(block.Number(), block.Time()) {
						hash = tx.TxHash
						break
					}
				}
				if hash == (common.Hash{}) {
					return fmt.Errorf("no emit transaction after the Amsterdam fork")
				}
				trace, err := traceFailingSteps(ctx, t, hash, "SSTORE@1")
				if err != nil {
					return err
				}
				if !trace.Failed {
					return fmt.Errorf("expected a failed transaction")
				}
				return nil
			},
		},
		{
			Name:  "trace-unknown-tx",
			About: "requests a trace for a non-existent transaction hash; the client must return an error",
			Run: func(ctx context.Context, t *T) error {
				var result map[string]interface{}
				err := t.rpc.CallContext(ctx, &result, "debug_traceTransaction",
					"0x0000000000000000000000000000000000000000000000000000000000000001")
				if err == nil {
					return fmt.Errorf("expected error for unknown transaction hash, got result: %v", result)
				}
				return nil
			},
		},
		{
			Name:  "calltracer-simple-transfer",
			About: "traces a legacy EOA-to-EOA value transfer with the callTracer; a single frame with empty input and no calls or logs",
			Run: func(ctx context.Context, t *T) error {
				tx := t.chain.txinfo.LegacyTransfers[0]
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceTransaction", tx.TxHash, callTracerCfg); err != nil {
					return err
				}
				if err := validateCallFrame(result, callTracerOpts{}); err != nil {
					return err
				}
				if result["input"] != "0x" {
					return fmt.Errorf("transfer frame input must be \"0x\", got %v", result["input"])
				}
				if _, ok := result["calls"]; ok {
					return fmt.Errorf("transfer frame must have no calls")
				}
				return nil
			},
		},
		{
			Name:  "calltracer-contract-call",
			About: "traces a log-emitting contract call with the callTracer default config; logs must be absent without withLog",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.txinfo.DynamicFeeEmit[0]
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceTransaction", info.TxHash, callTracerCfg); err != nil {
					return err
				}
				if err := validateCallFrame(result, callTracerOpts{}); err != nil {
					return err
				}
				if _, hasLogs := result["logs"]; hasLogs {
					return fmt.Errorf("logs must be absent without withLog")
				}
				return nil
			},
		},
		{
			Name:             "calltracer-nested-calls",
			About:            "traces a calltree contract invocation covering all call frame types: nested calls, inner revert with reason, staticcall write-protection failure, delegatecall, callcode, precompile call, create and selfdestruct",
			SpecOnly:         true,
			ValidationScript: callFrameCompareScript,
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.txinfo.CallTreeTxs[0]
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceTransaction", info.TxHash, callTracerCfg); err != nil {
					return err
				}
				if err := validateCallFrame(result, callTracerOpts{}); err != nil {
					return err
				}
				got := frameTypes(result)
				if !slices.Equal(got, expectedCallTreeTypes) {
					return fmt.Errorf("unexpected subcall types: got %v, want %v", got, expectedCallTreeTypes)
				}
				calls := result["calls"].([]interface{})
				revertFrame := calls[1].(map[string]interface{})
				if revertFrame["error"] != "execution reverted" {
					return fmt.Errorf("inner revert frame: expected error \"execution reverted\", got %v", revertFrame["error"])
				}
				if revertFrame["revertReason"] != "user error" {
					return fmt.Errorf("inner revert frame: expected revertReason \"user error\", got %v", revertFrame["revertReason"])
				}
				if _, hasOutput := revertFrame["output"]; !hasOutput {
					return fmt.Errorf("inner revert frame: raw revert data must be present in output")
				}
				staticFail := calls[3].(map[string]interface{})
				if _, hasError := staticFail["error"]; !hasError {
					return fmt.Errorf("write-protection frame: expected error")
				}
				createFrame := calls[7].(map[string]interface{})
				sub := frameTypes(createFrame)
				if !slices.Equal(sub, []string{"SELFDESTRUCT"}) {
					return fmt.Errorf("create frame: expected SELFDESTRUCT child, got %v", sub)
				}
				return nil
			},
		},
		{
			Name:             "calltracer-with-log",
			About:            "traces a calltree contract invocation with withLog; logs carry address, topics, data and position, and reverted frames have no logs",
			SpecOnly:         true,
			ValidationScript: callFrameCompareScript,
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.txinfo.CallTreeTxs[0]
				cfg := callTracerCfgWith(map[string]interface{}{"withLog": true})
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceTransaction", info.TxHash, cfg); err != nil {
					return err
				}
				opts := callTracerOpts{withLog: true}
				if err := validateCallFrame(result, opts); err != nil {
					return err
				}
				if _, hasLogs := result["logs"]; !hasLogs {
					return fmt.Errorf("root frame must carry its LOG1 with withLog")
				}
				return nil
			},
		},
		{
			Name:  "calltracer-with-log-index",
			About: "traces a log-emitting transaction preceded by another log-emitting transaction in the same block, with withLog; each log index MUST equal the logIndex in the receipt",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.txinfo.DynamicFeeEmit[0]
				cfg := callTracerCfgWith(map[string]interface{}{"withLog": true})
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceTransaction", info.TxHash, cfg); err != nil {
					return err
				}
				if err := validateCallFrame(result, callTracerOpts{withLog: true}); err != nil {
					return err
				}
				var receipt struct {
					Logs []struct {
						LogIndex hexutil.Uint64 `json:"logIndex"`
					} `json:"logs"`
				}
				if err := t.rpc.CallContext(ctx, &receipt, "eth_getTransactionReceipt", info.TxHash); err != nil {
					return err
				}
				logs, _ := result["logs"].([]interface{})
				if len(logs) == 0 || len(logs) != len(receipt.Logs) {
					return fmt.Errorf("root frame has %d logs, receipt has %d", len(logs), len(receipt.Logs))
				}
				if receipt.Logs[0].LogIndex == 0 {
					return fmt.Errorf("test transaction must not emit the first log of its block")
				}
				for i, l := range logs {
					got, _ := l.(map[string]interface{})["index"].(string)
					if want := receipt.Logs[i].LogIndex.String(); got != want {
						return fmt.Errorf("logs[%d].index = %q, want receipt logIndex %q", i, got, want)
					}
				}
				return nil
			},
		},
		{
			Name:  "calltracer-only-top-call",
			About: "traces a calltree contract invocation with onlyTopCall; only the root frame is returned",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.txinfo.CallTreeTxs[0]
				cfg := callTracerCfgWith(map[string]interface{}{"onlyTopCall": true})
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceTransaction", info.TxHash, cfg); err != nil {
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
			Name:  "calltracer-only-top-call-with-log",
			About: "traces a calltree contract invocation with onlyTopCall and withLog; the root log keeps its receipt logIndex although the nested logs that precede it are not reported",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.txinfo.CallTreeTxs[0]
				cfg := callTracerCfgWith(map[string]interface{}{"onlyTopCall": true, "withLog": true})
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceTransaction", info.TxHash, cfg); err != nil {
					return err
				}
				if err := validateCallFrame(result, callTracerOpts{onlyTopCall: true, withLog: true}); err != nil {
					return err
				}
				logs, _ := result["logs"].([]interface{})
				if len(logs) != 1 {
					return fmt.Errorf("root frame has %d logs, want 1", len(logs))
				}
				rootLog, _ := logs[0].(map[string]interface{})
				var receipt struct {
					Logs []struct {
						Address  common.Address `json:"address"`
						Topics   []common.Hash  `json:"topics"`
						Data     hexutil.Bytes  `json:"data"`
						LogIndex hexutil.Uint64 `json:"logIndex"`
					} `json:"logs"`
				}
				if err := t.rpc.CallContext(ctx, &receipt, "eth_getTransactionReceipt", info.TxHash); err != nil {
					return err
				}
				for i, l := range receipt.Logs {
					wantTopics, _ := json.Marshal(l.Topics)
					gotTopics, _ := json.Marshal(rootLog["topics"])
					addr, _ := rootLog["address"].(string)
					if l.Address != common.HexToAddress(addr) || string(wantTopics) != string(gotTopics) || l.Data.String() != rootLog["data"] {
						continue
					}
					if i == 0 {
						return fmt.Errorf("root log must not be the first log of its transaction")
					}
					if got, want := rootLog["index"], l.LogIndex.String(); got != want {
						return fmt.Errorf("root log index = %v, want receipt logIndex %s", got, want)
					}
					return nil
				}
				return fmt.Errorf("root log not found in receipt")
			},
		},
		{
			Name:  "calltracer-revert-reason",
			About: "traces a whole-transaction revert; the root frame carries error, raw revert output and the decoded revertReason",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.txinfo.CallRevertTxs[0]
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceTransaction", info.TxHash, callTracerCfg); err != nil {
					return err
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
			Name:  "calltracer-create",
			About: "traces a contract deployment transaction; the root frame is CREATE with the initcode as input and the deployed code as output",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.txinfo.CallMeContract
				block := t.chain.GetBlock(int(info.Block))
				signer := types.MakeSigner(t.chain.Config(), block.Number(), block.Time())
				var deployTx *types.Transaction
				for _, tx := range block.Transactions() {
					if tx.To() != nil {
						continue
					}
					sender, err := types.Sender(signer, tx)
					if err != nil {
						return err
					}
					if crypto.CreateAddress(sender, tx.Nonce()) == info.Addr {
						deployTx = tx
						break
					}
				}
				if deployTx == nil {
					return fmt.Errorf("no deployment tx for %s in block %d", info.Addr.Hex(), info.Block)
				}
				var result map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceTransaction", deployTx.Hash(), callTracerCfg); err != nil {
					return err
				}
				if err := validateCallFrame(result, callTracerOpts{}); err != nil {
					return err
				}
				if result["type"] != "CREATE" {
					return fmt.Errorf("expected root frame type CREATE, got %v", result["type"])
				}
				if result["to"] != strings.ToLower(info.Addr.Hex()) {
					return fmt.Errorf("expected to = deployed address %s, got %v", info.Addr.Hex(), result["to"])
				}
				return nil
			},
		},
		{
			Name:             "calltracer-gas-dimensions",
			About:            "traces an Amsterdam calltree invocation with the callTracer; the root frame MUST carry the EIP-8037 regularGasUsed, stateGasUsed and gasRefund, nested frames MUST NOT carry them, and every frame MUST carry stateGasReservoir",
			SpecOnly:         true,
			ValidationScript: callFrameCompareScript,
			Run:              traceCallTracerGasDimensions,
		},
		{
			Name:  "calltracer-gas-dimensions-pre-amsterdam",
			About: "traces a transfer from before Amsterdam with the callTracer; the EIP-8037 gas fields MUST be omitted",
			Run:   traceCallTracerNoGasDimensions,
		},
		{
			Name:  "trace-gas-dimensions",
			About: "traces an Amsterdam transfer with the opcode logger; the result MUST carry the EIP-8037 regularGasUsed, stateGasUsed and gasRefund as integers",
			Run:   traceOpcodeGasDimensions,
		},
	},
}

// DebugTraceBlockByNumber tests the debug_traceBlockByNumber method.
var DebugTraceBlockByNumber = MethodTests{
	"debug_traceBlockByNumber",
	[]Test{
		{
			Name:             "trace-block-with-transactions",
			About:            "traces a block containing transactions; validates that each entry has txHash and a spec-compliant result",
			SpecOnly:         true,
			ValidationScript: opcodeBlockScript,
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.BlockWithTransactions("", nil)
				blockNum := hexutil.EncodeUint64(block.NumberU64())

				var result []map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceBlockByNumber", blockNum); err != nil {
					return err
				}
				if err := validateOpcodeBlockTraceResult(block, result); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:             "trace-block-memory-encoding",
			About:            "traces block 0x1 with memory enabled; memory chunks must be 0x-prefixed bytes32 values",
			SpecOnly:         true,
			ValidationScript: opcodeBlockScript,
			Run: func(ctx context.Context, t *T) error {
				traceCfg := map[string]interface{}{
					"disableStack":     false,
					"disableStorage":   false,
					"enableMemory":     true,
					"enableReturnData": true,
				}
				blockNum := hexutil.EncodeUint64(1)
				var result []map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceBlockByNumber", blockNum, traceCfg); err != nil {
					return fmt.Errorf("block %s: debug_traceBlockByNumber failed: %w", blockNum, err)
				}
				block := t.chain.GetBlock(1)
				if err := validateOpcodeBlockTraceResult(block, result); err != nil {
					return fmt.Errorf("block %s: %w", blockNum, err)
				}
				return nil
			},
		},
		{
			Name:             "trace-block-storage-encoding",
			About:            "traces block 0x2 with storage enabled; storage keys and values must be 0x-prefixed bytes32 values",
			SpecOnly:         true,
			ValidationScript: opcodeBlockScript,
			Run: func(ctx context.Context, t *T) error {
				traceCfg := map[string]interface{}{
					"disableStack":     false,
					"disableStorage":   false,
					"enableMemory":     false,
					"enableReturnData": true,
				}
				blockNum := hexutil.EncodeUint64(2)
				var result []map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceBlockByNumber", blockNum, traceCfg); err != nil {
					return fmt.Errorf("block %s: debug_traceBlockByNumber failed: %w", blockNum, err)
				}
				block := t.chain.GetBlock(2)
				if err := validateOpcodeBlockTraceResult(block, result); err != nil {
					return fmt.Errorf("block %s: %w", blockNum, err)
				}
				return nil
			},
		},
		{
			Name:             "trace-block-storage-snapshot-timing",
			About:            "traces block 0x2 and validates cumulative storage snapshots across repeated SSTORE operations",
			SpecOnly:         true,
			ValidationScript: opcodeBlockScript,
			Run: func(ctx context.Context, t *T) error {
				traceCfg := map[string]interface{}{
					"disableStack":     false,
					"disableStorage":   false,
					"enableMemory":     false,
					"enableReturnData": true,
				}
				var result []map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceBlockByNumber", "0x2", traceCfg); err != nil {
					return err
				}
				for entryIdx, entry := range result {
					traceResult, _ := entry["result"].(map[string]interface{})
					logs, _ := traceResult["structLogs"].([]interface{})
					if countOpcodeOccurrences(logs, "SSTORE") < 3 {
						continue
					}
					if err := validateStorageSnapshotProgression(logs); err != nil {
						return fmt.Errorf("entry[%d]: %w", entryIdx, err)
					}
					return nil
				}
				return fmt.Errorf("expected a traced transaction with repeated SSTORE operations in block 0x2")
			},
		},
		{
			Name:             "trace-block-return-data-behavior",
			About:            "traces a block with returnData disabled and enabled to validate returnData field gating and encoding",
			SpecOnly:         true,
			ValidationScript: opcodeBlockScript,
			Run: func(ctx context.Context, t *T) error {
				blockNum := hexutil.EncodeUint64(1)

				disabledCfg := map[string]interface{}{
					"disableStack":     false,
					"disableStorage":   true,
					"enableMemory":     false,
					"enableReturnData": false,
				}
				var disabledResult []map[string]interface{}
				if err := t.rpc.CallContext(ctx, &disabledResult, "debug_traceBlockByNumber", blockNum, disabledCfg); err != nil {
					return fmt.Errorf("enableReturnData=false: debug_traceBlockByNumber failed: %w", err)
				}
				block := t.chain.GetBlock(1)
				if err := validateOpcodeBlockTraceResult(block, disabledResult); err != nil {
					return fmt.Errorf("enableReturnData=false: %w", err)
				}
				for entryIdx, entry := range disabledResult {
					traceResult, _ := entry["result"].(map[string]interface{})
					logs, _ := traceResult["structLogs"].([]interface{})
					if err := validateReturnDataFieldBehavior(logs, false); err != nil {
						return fmt.Errorf("enableReturnData=false, entry[%d]: %w", entryIdx, err)
					}
				}

				enabledCfg := map[string]interface{}{
					"disableStack":     false,
					"disableStorage":   true,
					"enableMemory":     false,
					"enableReturnData": true,
				}
				var enabledResult []map[string]interface{}
				if err := t.rpc.CallContext(ctx, &enabledResult, "debug_traceBlockByNumber", blockNum, enabledCfg); err != nil {
					return fmt.Errorf("enableReturnData=true: debug_traceBlockByNumber failed: %w", err)
				}
				if err := validateOpcodeBlockTraceResult(block, enabledResult); err != nil {
					return fmt.Errorf("enableReturnData=true: %w", err)
				}
				for entryIdx, entry := range enabledResult {
					traceResult, _ := entry["result"].(map[string]interface{})
					logs, _ := traceResult["structLogs"].([]interface{})
					if err := validateReturnDataFieldBehavior(logs, true); err != nil {
						return fmt.Errorf("enableReturnData=true, entry[%d]: %w", entryIdx, err)
					}
				}
				return nil
			},
		},
		{
			Name:  "trace-genesis",
			About: "requests a trace of the genesis block; must return an error since there is no parent state to replay from",
			Run: func(ctx context.Context, t *T) error {
				err := t.rpc.CallContext(ctx, nil, "debug_traceBlockByNumber", "0x0")
				if err == nil {
					return fmt.Errorf("expected error tracing genesis block (no parent state available), got success")
				}
				return nil
			},
		},
		{
			Name:  "trace-block-invalid-number",
			About: "requests a trace with a non-hex block number; the client must return an error",
			Run: func(ctx context.Context, t *T) error {
				err := t.rpc.CallContext(ctx, nil, "debug_traceBlockByNumber", "3")
				if err == nil {
					return fmt.Errorf("expected invalid-argument error for non-hex block number, got success")
				}
				if rpcErr, ok := err.(gethrpc.Error); ok && rpcErr.ErrorCode() != -32602 {
					return fmt.Errorf("expected JSON-RPC invalid params (-32602), got code %d: %v", rpcErr.ErrorCode(), err)
				}
				return nil
			},
		},
		{
			Name:             "calltracer-block-with-transactions",
			About:            "traces the block containing a calltree invocation with the callTracer; every entry pairs txHash with a CallFrame result",
			SpecOnly:         true,
			ValidationScript: callBlockCompareScript,
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.txinfo.CallTreeTxs[0]
				blockNum := hexutil.Uint64(info.Block).String()
				var result []interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceBlockByNumber", blockNum, callTracerCfg); err != nil {
					return err
				}
				if len(result) == 0 {
					return fmt.Errorf("expected at least one trace entry")
				}
				return validateCallTracerBlockEntries(result, callTracerOpts{})
			},
		},
		{
			Name:             "calltracer-block-with-log",
			About:            "traces a block with the callTracer and withLog; log objects carry position and the reverted transactions carry no logs",
			SpecOnly:         true,
			ValidationScript: callBlockCompareScript,
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.txinfo.CallTreeTxs[0]
				blockNum := hexutil.Uint64(info.Block).String()
				cfg := callTracerCfgWith(map[string]interface{}{"withLog": true})
				var result []interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceBlockByNumber", blockNum, cfg); err != nil {
					return err
				}
				return validateCallTracerBlockEntries(result, callTracerOpts{withLog: true})
			},
		},
		{
			Name:             "calltracer-block-with-reverted-tx",
			About:            "traces the block containing a reverted transaction with the callTracer; the reverted entry carries error and revertReason",
			SpecOnly:         true,
			ValidationScript: callBlockCompareScript,
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.txinfo.CallRevertTxs[0]
				blockNum := hexutil.Uint64(info.Block).String()
				var result []interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceBlockByNumber", blockNum, callTracerCfg); err != nil {
					return err
				}
				if err := validateCallTracerBlockEntries(result, callTracerOpts{}); err != nil {
					return err
				}
				for _, e := range result {
					entry, ok := e.(map[string]interface{})
					if !ok || entry["txHash"] != info.TxHash.Hex() {
						continue
					}
					frame, ok := entry["result"].(map[string]interface{})
					if !ok {
						return fmt.Errorf("reverted entry: expected a result frame, got error %v", entry["error"])
					}
					if frame["revertReason"] != "user error" {
						return fmt.Errorf("reverted entry: expected revertReason \"user error\", got %v", frame["revertReason"])
					}
					return nil
				}
				return fmt.Errorf("reverted tx %s not found in block trace", info.TxHash.Hex())
			},
		},
	},
}

// DebugTraceBlockByHash tests the debug_traceBlockByHash method.
var DebugTraceBlockByHash = MethodTests{
	"debug_traceBlockByHash",
	[]Test{
		{
			Name:             "trace-block-with-transactions",
			About:            "traces a block containing transactions by hash; validates that each entry has txHash and a spec-compliant result",
			SpecOnly:         true,
			ValidationScript: opcodeBlockScript,
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.BlockWithTransactions("", nil)
				var result []map[string]interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceBlockByHash", block.Hash()); err != nil {
					return err
				}
				if err := validateOpcodeBlockTraceResult(block, result); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "trace-genesis",
			About: "requests a trace of the genesis block by hash; must return an error since there is no parent state to replay from",
			Run: func(ctx context.Context, t *T) error {
				genesisHash := t.chain.GetBlock(0).Hash()
				err := t.rpc.CallContext(ctx, nil, "debug_traceBlockByHash", genesisHash)
				if err == nil {
					return fmt.Errorf("expected error tracing genesis block (no parent state available), got success")
				}
				return nil
			},
		},
		{
			Name:  "trace-block-not-found",
			About: "requests a trace for a non-existent block hash; the client must return an error",
			Run: func(ctx context.Context, t *T) error {
				err := t.rpc.CallContext(ctx, nil, "debug_traceBlockByHash",
					"0x0000000000000000000000000000000000000000000000000000000000000001")
				if err == nil {
					return fmt.Errorf("expected error for unknown block hash, got success")
				}
				return nil
			},
		},
		{
			Name:             "calltracer-block-with-transactions",
			About:            "traces the block containing a calltree invocation by hash with the callTracer",
			SpecOnly:         true,
			ValidationScript: callBlockCompareScript,
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.txinfo.CallTreeTxs[0]
				block := t.chain.GetBlock(int(info.Block))
				var result []interface{}
				if err := t.rpc.CallContext(ctx, &result, "debug_traceBlockByHash", block.Hash(), callTracerCfg); err != nil {
					return err
				}
				if len(result) == 0 {
					return fmt.Errorf("expected at least one trace entry")
				}
				return validateCallTracerBlockEntries(result, callTracerOpts{})
			},
		},
	},
}
