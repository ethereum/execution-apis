package testgen

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/rpc"
)

// Legacy trace fixtures use pre-Amsterdam blocks. Dedicated Amsterdam fixtures
// and the head-only trace_rawTransaction run after the fork.

// asTxInfo converts hivechain call-tree records to TxInfo.
func asTxInfo(txs []CallTreeTxInfo) []TxInfo {
	out := make([]TxInfo, len(txs))
	for i, tx := range txs {
		out[i] = TxInfo{TxHash: tx.TxHash, Sender: tx.Sender, Block: tx.Block, Index: tx.Index}
	}
	return out
}

// preAmsterdam returns the last listed transaction mined before Amsterdam.
func (c *Chain) preAmsterdam(txs []TxInfo) TxInfo {
	for i := len(txs) - 1; i >= 0; i-- {
		block := c.GetBlock(int(txs[i].Block))
		if c.config.AmsterdamTime == nil || block.Time() < *c.config.AmsterdamTime {
			return txs[i]
		}
	}
	panic("no transaction before Amsterdam")
}

// blockWithUncle returns the first block that includes an uncle, so its trace
// carries both reward records.
func (c *Chain) blockWithUncle() *types.Block {
	for _, block := range c.blocks {
		if len(block.Uncles()) > 0 {
			return block
		}
	}
	panic("no block with an uncle in chain")
}

// callArgs turns a mined transaction into the call object that replays it.
func callArgs(c *Chain, tx *types.Transaction) map[string]any {
	from, err := types.Sender(types.LatestSigner(c.config), tx)
	if err != nil {
		panic(err)
	}
	return map[string]any{
		"from":  from,
		"to":    tx.To(),
		"gas":   hexutil.Uint64(tx.Gas()),
		"value": (*hexutil.Big)(tx.Value()),
		"input": hexutil.Bytes(tx.Data()),
	}
}

// firstTxBefore returns the first transaction of the last block before fork
// that has any. Its nonce is the sender's nonce in the parent block's state.
func (c *Chain) firstTxBefore(fork string) (*types.Transaction, *types.Block) {
	for n := firstForkBlock(c, fork) - 1; n > 0; n-- {
		block := c.GetBlock(int(n))
		if txs := block.Transactions(); len(txs) > 0 {
			return txs[0], block
		}
	}
	panic("no transaction before " + fork)
}

func (c *Chain) transaction(info TxInfo) *types.Transaction {
	block := c.GetBlock(int(info.Block))
	for _, tx := range block.Transactions() {
		if tx.Hash() == info.TxHash {
			return tx
		}
	}
	panic(fmt.Sprintf("transaction %s not in block %d", info.TxHash, info.Block))
}

// traceCall calls a trace method and checks that it returned a non-empty result.
func traceCall(ctx context.Context, t *T, method string, args ...any) (json.RawMessage, error) {
	var result json.RawMessage
	if err := t.rpc.CallContext(ctx, &result, method, args...); err != nil {
		return nil, err
	}
	if len(result) == 0 || string(result) == "null" || string(result) == "[]" {
		return nil, fmt.Errorf("%s returned %s", method, result)
	}
	return result, nil
}

// traceNull calls a trace method that must answer null.
func traceNull(ctx context.Context, t *T, method string, args ...any) error {
	var result json.RawMessage
	if err := t.rpc.CallContext(ctx, &result, method, args...); err != nil {
		return err
	}
	if string(result) != "null" {
		return fmt.Errorf("%s returned %s, want null", method, result)
	}
	return nil
}

var unknownHash = common.HexToHash("0x0000000000000000000000000000000000000000000000000000000000000001")

var TraceBlock = MethodTests{
	"trace_block",
	[]Test{
		{
			Name:  "trace-block-rewards",
			About: "traces a proof-of-work block with an uncle; the records end with the block reward and then the uncle reward",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.blockWithUncle()
				_, err := traceCall(ctx, t, "trace_block", hexutil.EncodeUint64(block.NumberU64()))
				return err
			},
		},
		{
			Name:  "trace-block-call-tree",
			About: "traces a post-merge block containing a nested call tree; post-merge blocks have no reward records",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs))
				_, err := traceCall(ctx, t, "trace_block", hexutil.EncodeUint64(uint64(info.Block)))
				return err
			},
		},
		{
			Name:  "trace-block-unknown",
			About: "traces a block number past the head, which is unknown; the error is -32001",
			Run: func(ctx context.Context, t *T) error {
				var result json.RawMessage
				err := t.rpc.CallContext(ctx, &result, "trace_block", hexutil.EncodeUint64(t.chain.Head().NumberU64()+1000))
				var rpcErr rpc.Error
				if !errors.As(err, &rpcErr) || rpcErr.ErrorCode() != -32001 {
					return fmt.Errorf("unknown block: want error -32001, got %s, %v", result, err)
				}
				return nil
			},
		},
	},
}

var TraceTransaction = MethodTests{
	"trace_transaction",
	[]Test{
		{
			Name:  "trace-transaction-call-tree",
			About: "traces a transaction whose call fans out into nested calls; the frames are a preorder tree",
			Run: func(ctx context.Context, t *T) error {
				_, err := traceCall(ctx, t, "trace_transaction", t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs)).TxHash)
				return err
			},
		},
		{
			Name:  "trace-transaction-revert",
			About: "traces a transaction that reverts; the root frame reports the revert",
			Run: func(ctx context.Context, t *T) error {
				_, err := traceCall(ctx, t, "trace_transaction", t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallRevertTxs)).TxHash)
				return err
			},
		},
		{
			Name:  "trace-transaction-unknown",
			About: "traces an unknown transaction hash; the result is null",
			Run: func(ctx context.Context, t *T) error {
				return traceNull(ctx, t, "trace_transaction", unknownHash)
			},
		},
	},
}

var TraceGet = MethodTests{
	"trace_get",
	[]Test{
		{
			Name:  "trace-get-root",
			About: "gets the root frame of a call tree with an empty path",
			Run: func(ctx context.Context, t *T) error {
				_, err := traceCall(ctx, t, "trace_get", t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs)).TxHash, []hexutil.Uint64{})
				return err
			},
		},
		{
			Name:  "trace-get-child",
			About: "gets the first child frame of a call tree by its trace address",
			Run: func(ctx context.Context, t *T) error {
				_, err := traceCall(ctx, t, "trace_get", t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs)).TxHash, []hexutil.Uint64{0})
				return err
			},
		},
		{
			Name:  "trace-get-missing-path",
			About: "gets a trace address that the call tree does not have; the result is null",
			Run: func(ctx context.Context, t *T) error {
				return traceNull(ctx, t, "trace_get", t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs)).TxHash, []hexutil.Uint64{1000})
			},
		},
	},
}

var TraceReplayTransaction = MethodTests{
	"trace_replayTransaction",
	[]Test{
		{
			Name:  "trace-replay-call-tree",
			About: "replays a call tree transaction with trace and stateDiff",
			Run: func(ctx context.Context, t *T) error {
				_, err := traceCall(ctx, t, "trace_replayTransaction", t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs)).TxHash, []string{"trace", "stateDiff"})
				return err
			},
		},
		{
			Name:  "trace-replay-vm-trace",
			About: "replays a log-emitting transaction with vmTrace",
			Run: func(ctx context.Context, t *T) error {
				_, err := traceCall(ctx, t, "trace_replayTransaction", t.chain.preAmsterdam(t.chain.txinfo.DynamicFeeEmit).TxHash, []string{"vmTrace"})
				return err
			},
		},
		{
			Name:  "trace-replay-unknown",
			About: "replays an unknown transaction hash; the result is null",
			Run: func(ctx context.Context, t *T) error {
				return traceNull(ctx, t, "trace_replayTransaction", unknownHash, []string{"trace"})
			},
		},
	},
}

var TraceReplayBlockTransactions = MethodTests{
	"trace_replayBlockTransactions",
	[]Test{
		{
			Name:  "trace-replay-block",
			About: "replays every transaction of a post-merge block in order with trace and stateDiff",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs))
				_, err := traceCall(ctx, t, "trace_replayBlockTransactions", hexutil.EncodeUint64(uint64(info.Block)), []string{"trace", "stateDiff"})
				return err
			},
		},
	},
}

var TraceFilter = MethodTests{
	"trace_filter",
	[]Test{
		{
			Name:  "trace-filter-range",
			About: "filters a range of proof-of-work blocks, including their reward records",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.blockWithUncle().NumberU64()
				_, err := traceCall(ctx, t, "trace_filter", map[string]any{
					"fromBlock": hexutil.EncodeUint64(block),
					"toBlock":   hexutil.EncodeUint64(block + 2),
				})
				return err
			},
		},
		{
			Name:  "trace-filter-to-address",
			About: "filters a range for frames calling the call tree's target",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs))
				tx := t.chain.transaction(info)
				_, err := traceCall(ctx, t, "trace_filter", map[string]any{
					"fromBlock": hexutil.EncodeUint64(uint64(info.Block) - 5),
					"toBlock":   hexutil.EncodeUint64(uint64(info.Block)),
					"toAddress": []common.Address{*tx.To()},
				})
				return err
			},
		},
		{
			Name:  "trace-filter-block-hash",
			About: "selects one block by hash with the blockHash member",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs))
				_, err := traceCall(ctx, t, "trace_filter", map[string]any{"blockHash": t.chain.GetBlock(int(info.Block)).Hash()})
				return err
			},
		},
		{
			Name:  "trace-filter-page",
			About: "pages through a range with after and count",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.blockWithUncle().NumberU64()
				_, err := traceCall(ctx, t, "trace_filter", map[string]any{
					"fromBlock": hexutil.EncodeUint64(block),
					"toBlock":   hexutil.EncodeUint64(block + 2),
					"after":     1,
					"count":     2,
				})
				return err
			},
		},
	},
}

// traceCallHalt runs initcode directly so the fixture needs no state overrides.
func traceCallHalt(name, about, code string, gas uint64) Test {
	return Test{
		Name:  "trace-call-halt-" + name,
		About: about,
		Run: func(ctx context.Context, t *T) error {
			args := map[string]any{
				"input": hexutil.Bytes(hexutil.MustDecode(code)),
				"gas":   hexutil.Uint64(gas),
			}
			block := hexutil.Uint64(lastBlockBeforeAmsterdam(t.chain).NumberU64())
			_, err := traceCall(ctx, t, "trace_call", args, []string{"trace", "vmTrace"}, block)
			return err
		},
	}
}

var TraceCall = MethodTests{
	"trace_call",
	[]Test{
		// One nonzero byte and one initcode word leave 1 gas for a 2-gas opcode.
		traceCallHalt("out-of-gas", "CALLDATASIZE needs 2 gas with 1 left and reports cost 0",
			"0x36", params.TxGasContractCreation+params.TxDataNonZeroGasEIP2028+params.InitCodeWordGas+1),
		traceCallHalt("memory-out-of-gas", "MLOAD at offset 0xffffffff runs out of gas expanding memory and reports cost 0",
			"0x63ffffffff51", 100_000),
		traceCallHalt("sstore-sentry", "PUSH0 PUSH0 leaves 2296 gas for a no-op SSTORE that fails the sentry check and reports cost 0",
			"0x5f5f55", params.TxGasContractCreation+3*params.TxDataNonZeroGasEIP2028+params.InitCodeWordGas+2300),
		// trace-call-halt-jump-destination.io stays a standalone fixture until
		// the pinned geth reports 0 instead of 8 for a JUMP to an invalid destination.
		{
			Name:  "trace-call-call-tree",
			About: "simulates a mined call tree transaction as an unpriced call on its parent block",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs))
				args := callArgs(t.chain, t.chain.transaction(info))
				_, err := traceCall(ctx, t, "trace_call", args, []string{"trace"}, hexutil.EncodeUint64(uint64(info.Block)-1))
				return err
			},
		},
		{
			Name:  "trace-call-state-diff",
			About: "simulates a value transfer to a fresh account with stateDiff; the account is born with the value",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs))
				from := t.chain.transaction(info)
				args := callArgs(t.chain, from)
				args["to"] = common.HexToAddress("0x00000000000000000000000000000000000c0de1")
				args["input"] = hexutil.Bytes{}
				args["value"] = (*hexutil.Big)(big.NewInt(params.GWei))
				_, err := traceCall(ctx, t, "trace_call", args, []string{"trace", "stateDiff"}, hexutil.EncodeUint64(uint64(info.Block)-1))
				return err
			},
		},
		{
			Name:  "trace-call-create",
			About: "simulates a creation whose initcode returns one byte of code",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs))
				args := callArgs(t.chain, t.chain.transaction(info))
				delete(args, "to")
				// PUSH1 0xfe PUSH1 0 MSTORE8 PUSH1 1 PUSH1 0 RETURN
				args["input"] = hexutil.Bytes(hexutil.MustDecode("0x60fe60005360016000f3"))
				args["value"] = (*hexutil.Big)(new(big.Int))
				_, err := traceCall(ctx, t, "trace_call", args, []string{"trace"}, hexutil.EncodeUint64(uint64(info.Block)-1))
				return err
			},
		},
		{
			Name:  "trace-call-create-vm-trace",
			About: "simulates a creation whose initcode runs CREATE, with vmTrace; the CREATE cost includes the gas given to the child",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs))
				args := callArgs(t.chain, t.chain.transaction(info))
				delete(args, "to")
				// PUSH10 <child initcode> PUSH1 0 MSTORE PUSH1 10 PUSH1 22 PUSH1 0 CREATE POP STOP,
				// where the child initcode is PUSH1 0xfe PUSH1 0 MSTORE8 PUSH1 1 PUSH1 0 RETURN.
				args["input"] = hexutil.Bytes(hexutil.MustDecode("0x6960fe60005360016000f3600052600a60166000f05000"))
				args["value"] = (*hexutil.Big)(new(big.Int))
				_, err := traceCall(ctx, t, "trace_call", args, []string{"vmTrace"}, hexutil.EncodeUint64(uint64(info.Block)-1))
				return err
			},
		},
		{
			Name:  "trace-call-amsterdam-state-gas",
			About: "reports execution gas and state gas separately for an Amsterdam storage write",
			Run: func(ctx context.Context, t *T) error {
				// Stay below the execution gas cap, which unsigned calls may lift.
				args := map[string]any{
					"to":    common.HexToAddress("0x7dcd17433742f4c0ca53122ab541d0ba67fc27df"),
					"input": hexutil.Bytes{1},
					"gas":   hexutil.Uint64(1_000_000),
				}
				head := hexutil.EncodeUint64(t.chain.Head().NumberU64())
				_, err := traceCall(ctx, t, "trace_call", args, []string{"trace", "vmTrace"}, head)
				return err
			},
		},
		{
			Name:  "trace-call-amsterdam-create-state-gas",
			About: "reports the account-creation state gas of an Amsterdam CREATE as the stateGasCost of its step, and the code deposit as state gas of the created frame",
			Run: func(ctx context.Context, t *T) error {
				args := map[string]any{
					// The initcode of trace-call-create-vm-trace: it runs CREATE, and the child returns one byte of code.
					"input": hexutil.Bytes(hexutil.MustDecode("0x6960fe60005360016000f3600052600a60166000f05000")),
					"gas":   hexutil.Uint64(600_000),
				}
				head := hexutil.EncodeUint64(t.chain.Head().NumberU64())
				_, err := traceCall(ctx, t, "trace_call", args, []string{"trace", "vmTrace"}, head)
				return err
			},
		},
	},
}

var TraceCallMany = MethodTests{
	"trace_callMany",
	[]Test{
		{
			Name:  "trace-call-many-sequence",
			About: "simulates two calls in sequence; the second runs on the state the first left",
			Run: func(ctx context.Context, t *T) error {
				info := t.chain.preAmsterdam(asTxInfo(t.chain.txinfo.CallTreeTxs))
				call := callArgs(t.chain, t.chain.transaction(info))
				transfer := callArgs(t.chain, t.chain.transaction(info))
				transfer["to"] = common.HexToAddress("0x00000000000000000000000000000000000c0de2")
				transfer["input"] = hexutil.Bytes{}
				transfer["value"] = (*hexutil.Big)(big.NewInt(params.GWei))
				calls := []any{[]any{call, []string{"trace"}}, []any{transfer, []string{"trace", "stateDiff"}}}
				_, err := traceCall(ctx, t, "trace_callMany", calls, hexutil.EncodeUint64(uint64(info.Block)-1))
				return err
			},
		},
		{
			Name:  "trace-call-many-selfdestruct-storage",
			About: "before Cancun, deploys a contract with two nonzero slots, then writes one, reads the other and self-destructs it; the deleted account reports storage {}",
			Run: func(ctx context.Context, t *T) error {
				tx, block := t.chain.firstTxBefore("Cancun")
				sender, err := types.Sender(types.LatestSigner(t.chain.config), tx)
				if err != nil {
					return err
				}
				// Initcode: slot 0 = 0x2a, slot 1 = 0x2b, then return the 11-byte runtime
				// that follows it. Runtime: slot 0 = 7, SLOAD slot 1, SELFDESTRUCT to the caller.
				deploy := map[string]any{
					"from":  sender,
					"gas":   hexutil.Uint64(200_000),
					"input": hexutil.Bytes(hexutil.MustDecode("0x602a600055602b600155600b8060156000396000f360076000556001545033ff")),
				}
				destroy := map[string]any{
					"from": sender,
					"to":   crypto.CreateAddress(sender, tx.Nonce()),
					"gas":  hexutil.Uint64(100_000),
				}
				calls := []any{[]any{deploy, []string{"trace", "stateDiff"}}, []any{destroy, []string{"trace", "stateDiff"}}}
				_, err = traceCall(ctx, t, "trace_callMany", calls, hexutil.EncodeUint64(block.NumberU64()-1))
				return err
			},
		},
	},
}

var TraceRawTransaction = MethodTests{
	"trace_rawTransaction",
	[]Test{
		{
			Name:  "trace-raw-transfer",
			About: "traces a signed value transfer at the head without submitting it",
			Run: func(ctx context.Context, t *T) error {
				// The last prefunded account by address without code. No other test
				// sends from it, so its nonce is the same on every head the commits
				// leave. The recipient exists, so no account is created at the head.
				var sender common.Address
				for i := len(t.chain.senders) - 1; i >= 0; i-- {
					if sender, _ = t.chain.GetSender(i); len(t.chain.state[sender].Code) == 0 {
						break
					}
				}
				recipient, _ := t.chain.GetSender(0)
				// The committed blocks may move the base fee; three times the static
				// head's covers them, and keeps the signed bytes deterministic.
				head := t.chain.Head()
				tx := t.chain.MustSignTx(sender, &types.DynamicFeeTx{
					ChainID:   t.chain.config.ChainID,
					Nonce:     t.chain.state[sender].Nonce,
					GasTipCap: big.NewInt(params.GWei),
					GasFeeCap: new(big.Int).Add(new(big.Int).Mul(head.BaseFee(), big.NewInt(3)), big.NewInt(params.GWei)),
					Gas:       21000,
					To:        &recipient,
					Value:     big.NewInt(params.GWei),
				})
				raw, err := tx.MarshalBinary()
				if err != nil {
					return err
				}
				// Only the trace: a stateDiff would include the fee recipient of a head
				// that the last commit test builds from the mempool nondeterministically.
				_, err = traceCall(ctx, t, "trace_rawTransaction", hexutil.Bytes(raw), []string{"trace"})
				return err
			},
		},
	},
}
