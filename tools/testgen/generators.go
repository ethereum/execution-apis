package testgen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/txpool"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/crypto/kzg4844"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/ethclient/gethclient"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/holiman/uint256"
	"golang.org/x/exp/maps"
)

var (
	emitContract = common.HexToAddress("0x7dcd17433742f4c0ca53122ab541d0ba67fc27df")
	nonAccount   = common.HexToAddress("0xc1cadaffffffffffffffffffffffffffffffffff")

	ethTransferLogAddress = params.SystemAddress
)

type T struct {
	eth   *ethclient.Client
	geth  *gethclient.Client
	rpc   *rpc.Client
	chain *Chain
	test  *Test
}

func NewT(test *Test, client *rpc.Client, chain *Chain) *T {
	eth := ethclient.NewClient(client)
	geth := gethclient.New(client)
	return &T{eth, geth, client, chain, test}
}

// SetValidationScript adds a script into the current test.
//
// While it is possible to set a script statically when declaring a Test
// struct, some tests want to interpolate chain-related values into the
// script, hence this method.
func (t *T) SetValidationScript(source string) {
	t.test.ValidationScript = source
}

// MethodTests is a collection of tests for a certain JSON-RPC method.
type MethodTests struct {
	Name  string
	Tests []Test
}

// Test is a wrapper for a function that performs an interaction with the
// client.
type Test struct {
	Name  string
	About string

	// If SpecOnly is true, the client response doesn't have to match exactly and is
	// checked for spec validity only.
	SpecOnly bool

	// ValidationScript is JavaScript code that validates the response from the server.
	// This is useful for SpecOnly tests where the schema alone cannot fully verify that
	// the response matches the input. There is no need for a script on regular
	// (SpecOnly==false) tests since their responses are compared literally.
	ValidationScript string

	// ExpectErrorCode, if non-zero, is written to the fixture in place of the error
	// code returned by the client. It is used for errors where the reference client
	// doesn't return the code defined by the spec yet.
	ExpectErrorCode int

	// Run performs the method invocations.
	Run func(context.Context, *T) error
}

// AllMethods is a slice of all JSON-RPC methods with tests.
var AllMethods = []MethodTests{
	EthBlockNumber,
	EthGetBlockByNumber,
	EthGetBlockByHash,
	EthGetHeaderByNumber,
	EthGetHeaderByHash,
	EthGetProof,
	EthChainID,
	EthGetBalance,
	EthGetCode,
	EthGetStorage,
	EthGetStorageValues,
	EthCall,
	EthSimulateV1,
	EthEstimateGas,
	EthCreateAccessList,
	EthGetBlockTransactionCountByNumber,
	EthGetBlockTransactionCountByHash,
	EthGetTransactionByBlockHashAndIndex,
	EthGetTransactionByBlockNumberAndIndex,
	EthGetTransactionCount,
	EthGetTransactionByHash,
	EthGetTransactionReceipt,
	EthGetBlockReceipts,
	EthSendRawTransaction,
	EthSyncing,
	EthFeeHistory,
	EthGetLogs,
	DebugGetRawHeader,
	DebugGetRawBlock,
	DebugGetRawReceipts,
	DebugGetRawTransaction,
	DebugTraceTransaction,
	DebugTraceBlockByNumber,
	DebugTraceBlockByHash,
	DebugTraceCall,
	EthBaseFee,
	EthBlobBaseFee,
	EthConfig,
	EthCapabilities,
	NetVersion,
	NetListening,
	NetPeerCount,
	TestingBuildBlockV1,

	// testing_commitBlockV1 must come before txpool_* so that fill order matches
	// hive's lexical replay order (testing_buildBlockV1, testing_commitBlockV1,
	// txpool_*). It advances the canonical head, so it must also come after every
	// read-only test that assumes the static chain head.
	TestingCommitBlockV1,

	TxpoolStatus,
	TxpoolContent,
	TxpoolContentFrom,

	EthGasPrice,
	EthMaxPriorityFeePerGas,

	// -- uncle APIs are not required anymore after the merge
	// EthGetUncleByBlockNumberAndIndex,
}

// EthBlockNumber stores a list of all tests against the method.
var EthBlockNumber = MethodTests{
	"eth_blockNumber",
	[]Test{
		{
			Name:  "simple-test",
			About: "retrieves the client's current block number",
			Run: func(ctx context.Context, t *T) error {
				got, err := t.eth.BlockNumber(ctx)
				if err != nil {
					return err
				} else if want := t.chain.Head().NumberU64(); got != want {
					return fmt.Errorf("unexpect current block number (got: %d, want: %d)", got, want)
				}
				return nil
			},
		},
	},
}

// EthChainID stores a list of all tests against the method.
var EthChainID = MethodTests{
	"eth_chainId",
	[]Test{
		{
			Name:  "get-chain-id",
			About: "retrieves the client's current chain id",
			Run: func(ctx context.Context, t *T) error {
				got, err := t.eth.ChainID(ctx)
				if err != nil {
					return err
				} else if want := t.chain.Config().ChainID.Uint64(); got.Uint64() != want {
					return fmt.Errorf("unexpect chain id (got: %d, want: %d)", got, want)
				}
				return nil
			},
		},
	},
}

// EthGetCode stores a list of all tests against the method.
var EthGetCode = MethodTests{
	"eth_getCode",
	[]Test{
		{
			Name:  "get-code",
			About: "requests code of an existing contract",
			Run: func(ctx context.Context, t *T) error {
				var got hexutil.Bytes
				err := t.rpc.CallContext(ctx, &got, "eth_getCode", emitContract, "latest")
				if err != nil {
					return err
				}
				want := t.chain.state[emitContract].Code
				if !bytes.Equal(got, want) {
					return fmt.Errorf("unexpected code (got: %s, want %s)", got, want)
				}
				return nil
			},
		},
		{
			Name: "get-code-eip7702-delegation",
			About: `requests code of an account that has an EIP-7702 delegation. the server is expected to return
the delegation designator.`,
			Run: func(ctx context.Context, t *T) error {
				account := t.chain.txinfo.EIP7702.Account
				var got hexutil.Bytes
				err := t.rpc.CallContext(ctx, &got, "eth_getCode", account, "latest")
				if err != nil {
					return err
				}
				want := t.chain.state[account].Code
				if !bytes.Equal(got, want) {
					return fmt.Errorf("unexpected code (got: %s, want %s)", got, want)
				}
				return nil
			},
		},
		{
			Name:  "get-code-unknown-account",
			About: "requests code of a non-existent account",
			Run: func(ctx context.Context, t *T) error {
				var got hexutil.Bytes
				err := t.rpc.CallContext(ctx, &got, "eth_getCode", nonAccount, "latest")
				if err != nil {
					return err
				}
				if len(got) > 0 {
					return fmt.Errorf("account %v has non-empty code", nonAccount)
				}
				return nil
			},
		},
		{
			Name:  "get-code-default-block",
			About: "requests code of an existing contract with the block parameter omitted, which defaults to latest",
			Run: func(ctx context.Context, t *T) error {
				var got hexutil.Bytes
				err := t.rpc.CallContext(ctx, &got, "eth_getCode", emitContract)
				if err != nil {
					return err
				}
				want := t.chain.state[emitContract].Code
				if !bytes.Equal(got, want) {
					return fmt.Errorf("unexpected code (got: %s, want %s)", got, want)
				}
				return nil
			},
		},
	},
}

// EthGetStorage stores a list of all tests against the method.
var EthGetStorage = MethodTests{
	"eth_getStorageAt",
	[]Test{
		{
			Name:  "get-storage",
			About: "gets storage of a contract",
			Run: func(ctx context.Context, t *T) error {
				addr := emitContract
				key := common.Hash{}
				got, err := t.eth.StorageAt(ctx, addr, key, nil)
				if err != nil {
					return err
				}
				want := t.chain.Storage(addr, key)
				if !bytes.Equal(got, want) {
					return fmt.Errorf("unexpected storage value (got: %s, want %s)", got, want)
				}
				// Check for any non-zero byte in the value.
				// If it's all-zero, the slot doesn't really exist, indicating a problem with the test itself.
				nz := slices.ContainsFunc(got, func(b byte) bool { return b != 0 })
				if !nz {
					return fmt.Errorf("requested storage slot is zero")
				}
				return nil
			},
		},
		{
			Name:  "get-storage-unknown-account",
			About: "gets storage of a non-existent account",
			Run: func(ctx context.Context, t *T) error {
				key := common.Hash{1}
				got, err := t.eth.StorageAt(ctx, nonAccount, key, nil)
				if err != nil {
					return err
				}
				nz := slices.ContainsFunc(got, func(b byte) bool { return b != 0 })
				if nz {
					return fmt.Errorf("storage is non-empty")
				}
				return nil
			},
		},
		{
			Name:  "get-storage-invalid-key-too-large",
			About: "requests an invalid storage key",
			Run: func(ctx context.Context, t *T) error {
				err := t.rpc.CallContext(ctx, nil, "eth_getStorageAt", "0xaa00000000000000000000000000000000000000", "0x00000000000000000000000000000000000000000000000000000000000000000", "latest")
				if err == nil {
					return fmt.Errorf("expected error")
				}
				return nil
			},
		},
		{
			Name:  "get-storage-invalid-key",
			About: "requests an invalid storage key",
			Run: func(ctx context.Context, t *T) error {
				err := t.rpc.CallContext(ctx, nil, "eth_getStorageAt", "0xaa00000000000000000000000000000000000000", "0xasdf", "latest")
				if err == nil {
					return fmt.Errorf("expected error")
				}
				return nil
			},
		},
		{
			Name:  "get-storage-default-block",
			About: "gets storage of a contract with the block parameter omitted, which defaults to latest",
			Run: func(ctx context.Context, t *T) error {
				addr := emitContract
				key := common.Hash{}
				var got hexutil.Bytes
				if err := t.rpc.CallContext(ctx, &got, "eth_getStorageAt", addr, key); err != nil {
					return err
				}
				want := t.chain.Storage(addr, key)
				if !bytes.Equal(got, want) {
					return fmt.Errorf("unexpected storage value (got: %s, want %s)", got, want)
				}
				nz := slices.ContainsFunc(got, func(b byte) bool { return b != 0 })
				if !nz {
					return fmt.Errorf("requested storage slot is zero")
				}
				return nil
			},
		},
	},
}

// EthGetStorageValues stores a list of all tests against the method.
var EthGetStorageValues = MethodTests{
	"eth_getStorageValues",
	[]Test{
		{
			Name:  "get-storage-values",
			About: "gets storage values for a contract",
			Run: func(ctx context.Context, t *T) error {
				addr := emitContract
				key := common.Hash{}
				requests := map[common.Address][]common.Hash{
					addr: {key},
				}
				var result map[common.Address][]hexutil.Bytes
				err := t.rpc.CallContext(ctx, &result, "eth_getStorageValues", requests, "latest")
				if err != nil {
					return err
				}
				if len(result) != 1 {
					return fmt.Errorf("expected 1 address in result, got %d", len(result))
				}
				values, ok := result[addr]
				if !ok {
					return fmt.Errorf("missing address in result")
				}
				if len(values) != 1 {
					return fmt.Errorf("expected 1 value, got %d", len(values))
				}
				if len(values[0]) != 32 {
					return fmt.Errorf("expected 32 byte value, got %d", len(values[0]))
				}
				return nil
			},
		},
		{
			Name:  "get-storage-values-multiple-addresses",
			About: "gets storage values for slots across multiple addresses",
			Run: func(ctx context.Context, t *T) error {
				requests := map[common.Address][]common.Hash{
					emitContract: {common.Hash{}},
					nonAccount:   {common.Hash{1}},
				}
				var result map[common.Address][]hexutil.Bytes
				err := t.rpc.CallContext(ctx, &result, "eth_getStorageValues", requests, "latest")
				if err != nil {
					return err
				}
				if len(result) != 2 {
					return fmt.Errorf("expected 2 addresses in result, got %d", len(result))
				}
				for addr, keys := range requests {
					values, ok := result[addr]
					if !ok {
						return fmt.Errorf("missing address %s in result", addr)
					}
					if len(values) != len(keys) {
						return fmt.Errorf("expected %d values for %s, got %d", len(keys), addr, len(values))
					}
				}
				return nil
			},
		},
		{
			Name:  "get-storage-values-unknown-account",
			About: "gets storage values for a non-existent account",
			Run: func(ctx context.Context, t *T) error {
				requests := map[common.Address][]common.Hash{
					nonAccount: {common.Hash{1}},
				}
				var result map[common.Address][]hexutil.Bytes
				err := t.rpc.CallContext(ctx, &result, "eth_getStorageValues", requests, "latest")
				if err != nil {
					return err
				}
				if len(result) != 1 {
					return fmt.Errorf("expected 1 address in result, got %d", len(result))
				}
				values, ok := result[nonAccount]
				if !ok {
					return fmt.Errorf("missing address in result")
				}
				if len(values) != 1 {
					return fmt.Errorf("expected 1 value, got %d", len(values))
				}
				return nil
			},
		},
		{
			Name:  "get-storage-values-empty-request",
			About: "requests with an empty map",
			Run: func(ctx context.Context, t *T) error {
				requests := map[common.Address][]common.Hash{}
				err := t.rpc.CallContext(ctx, nil, "eth_getStorageValues", requests, "latest")
				if err == nil {
					return fmt.Errorf("expected error for empty request")
				}
				return nil
			},
		},
		{
			Name:  "get-storage-values-empty-key-list",
			About: "requests an address with an empty list of storage keys",
			Run: func(ctx context.Context, t *T) error {
				requests := map[common.Address][]common.Hash{
					emitContract: {},
				}
				err := t.rpc.CallContext(ctx, nil, "eth_getStorageValues", requests, "latest")
				if err == nil {
					return fmt.Errorf("expected error for request without storage keys")
				}
				return nil
			},
		},
		{
			Name:  "get-storage-values-mixed-empty-key-list",
			About: "requests one address with a storage key and another with an empty list of storage keys; the empty list is answered with an empty list",
			Run: func(ctx context.Context, t *T) error {
				requests := map[common.Address][]common.Hash{
					emitContract: {common.Hash{}},
					nonAccount:   {},
				}
				var result map[common.Address][]hexutil.Bytes
				err := t.rpc.CallContext(ctx, &result, "eth_getStorageValues", requests, "latest")
				if err != nil {
					return err
				}
				if len(result) != 2 {
					return fmt.Errorf("expected 2 addresses in result, got %d", len(result))
				}
				for addr, keys := range requests {
					values, ok := result[addr]
					if !ok {
						return fmt.Errorf("missing address %s in result", addr)
					}
					if len(values) != len(keys) {
						return fmt.Errorf("expected %d values for %s, got %d", len(keys), addr, len(values))
					}
				}
				return nil
			},
		},
		{
			Name:  "get-storage-values-default-block",
			About: "gets storage values with the block parameter omitted, which defaults to latest",
			Run: func(ctx context.Context, t *T) error {
				addr := emitContract
				key := common.Hash{}
				requests := map[common.Address][]common.Hash{
					addr: {key},
				}
				var result map[common.Address][]hexutil.Bytes
				if err := t.rpc.CallContext(ctx, &result, "eth_getStorageValues", requests); err != nil {
					return err
				}
				values, ok := result[addr]
				if !ok {
					return fmt.Errorf("missing address in result")
				}
				if len(values) != 1 || len(values[0]) != 32 {
					return fmt.Errorf("unexpected result for %s: %v", addr, values)
				}
				return nil
			},
		},
	},
}

// EthGetBlockByHash stores a list of all tests against the method.
var EthGetBlockByHash = MethodTests{
	"eth_getBlockByHash",
	[]Test{
		{
			Name:  "get-block-by-hash",
			About: "gets block 1",
			Run: func(ctx context.Context, t *T) error {
				want := t.chain.GetBlock(1).Header()
				got, err := t.eth.BlockByHash(ctx, want.Hash())
				if err != nil {
					return err
				}
				if got.Hash() != want.Hash() {
					return fmt.Errorf("unexpected block (got: %s, want: %s)", got.Hash(), want.Hash())
				}
				return nil
			},
		},
		{
			Name:  "get-block-by-empty-hash",
			About: "gets block empty hash",
			Run: func(ctx context.Context, t *T) error {
				_, err := t.eth.BlockByHash(ctx, common.Hash{})
				if !errors.Is(err, ethereum.NotFound) {
					return errors.New("expected not found error")
				}
				return nil
			},
		},
		{
			Name:  "get-block-by-notfound-hash",
			About: "gets block not found hash",
			Run: func(ctx context.Context, t *T) error {
				_, err := t.eth.BlockByHash(ctx, common.HexToHash("deadbeef"))
				if !errors.Is(err, ethereum.NotFound) {
					return errors.New("expected not found error")
				}
				return nil
			},
		},
	},
}

// EthGetHeaderByHash stores a list of all tests against the method.
var EthGetHeaderByHash = MethodTests{
	"eth_getHeaderByHash",
	[]Test{
		{
			Name:  "get-header-by-hash",
			About: "gets header of block 1",
			Run: func(ctx context.Context, t *T) error {
				want := t.chain.GetBlock(1).Header()
				var raw json.RawMessage
				if err := t.rpc.CallContext(ctx, &raw, "eth_getHeaderByHash", want.Hash()); err != nil {
					return err
				}
				if string(raw) == "null" {
					return errors.New("header not found")
				}
				var got types.Header
				if err := json.Unmarshal(raw, &got); err != nil {
					return err
				}
				if got.Hash() != want.Hash() {
					return fmt.Errorf("unexpected header (got: %s, want: %s)", got.Hash(), want.Hash())
				}
				var wire struct {
					Hash common.Hash `json:"hash"`
				}
				if err := json.Unmarshal(raw, &wire); err != nil {
					return err
				}
				if wire.Hash != want.Hash() {
					return fmt.Errorf("hash field mismatch (got: %s, want: %s)", wire.Hash, want.Hash())
				}
				return nil
			},
		},
		{
			Name:  "get-header-by-empty-hash",
			About: "gets header for the zero hash",
			Run: func(ctx context.Context, t *T) error {
				var got *types.Header
				if err := t.rpc.CallContext(ctx, &got, "eth_getHeaderByHash", common.Hash{}); err != nil {
					return err
				}
				if got != nil {
					return errors.New("expected null response")
				}
				return nil
			},
		},
		{
			Name:  "get-header-by-notfound-hash",
			About: "gets header for a hash that does not exist",
			Run: func(ctx context.Context, t *T) error {
				var got *types.Header
				if err := t.rpc.CallContext(ctx, &got, "eth_getHeaderByHash", common.HexToHash("deadbeef")); err != nil {
					return err
				}
				if got != nil {
					return errors.New("expected null response")
				}
				return nil
			},
		},
	},
}

// EthChainID stores a list of all tests against the method.
var EthGetBalance = MethodTests{
	"eth_getBalance",
	[]Test{
		{
			Name:  "get-balance",
			About: "retrieves the an account balance",
			Run: func(ctx context.Context, t *T) error {
				addr := emitContract
				got, err := t.eth.BalanceAt(ctx, addr, nil)
				if err != nil {
					return err
				}
				want := t.chain.Balance(addr)
				if got.Cmp(want) != 0 {
					return fmt.Errorf("unexpect balance (got: %d, want: %d)", got, want)
				}
				return nil
			},
		},
		{
			Name:  "get-balance-unknown-account",
			About: "requests the balance of a non-existent account",
			Run: func(ctx context.Context, t *T) error {
				got, err := t.eth.BalanceAt(ctx, nonAccount, nil)
				if err != nil {
					return err
				}
				if got.Sign() > 0 {
					return fmt.Errorf("account %v has non-zero balance", nonAccount)
				}
				return nil
			},
		},
		{
			Name:  "get-balance-blockhash",
			About: "retrieves the an account's balance at a specific blockhash",
			Run: func(ctx context.Context, t *T) error {
				var (
					block = t.chain.GetBlock(int(t.chain.Head().NumberU64()) - 10)
					addr  = emitContract
					got   hexutil.Big
				)
				if err := t.rpc.CallContext(ctx, &got, "eth_getBalance", addr, block.Hash()); err != nil {
					return err
				}
				// We can't really check the result here because there is no state, but the
				// balance shouldn't be zero.
				if got.ToInt().Sign() <= 0 {
					return errors.New("invalid historical balance, should be > zero")
				}
				return nil
			},
		},
		{
			Name:  "get-balance-block-number-object",
			About: "retrieves an account balance at a block number given as an EIP-1898 object",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.GetBlock(int(t.chain.Head().NumberU64()) - 10)
				var got hexutil.Big
				ref := map[string]any{"blockNumber": hexutil.Uint64(block.NumberU64())}
				if err := t.rpc.CallContext(ctx, &got, "eth_getBalance", emitContract, ref); err != nil {
					return err
				}
				if got.ToInt().Sign() <= 0 {
					return errors.New("invalid historical balance, should be > zero")
				}
				return nil
			},
		},
		{
			Name:  "get-balance-block-hash-object",
			About: "retrieves an account balance at a block hash given as an EIP-1898 object",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.GetBlock(int(t.chain.Head().NumberU64()) - 10)
				var got hexutil.Big
				ref := map[string]any{"blockHash": block.Hash()}
				if err := t.rpc.CallContext(ctx, &got, "eth_getBalance", emitContract, ref); err != nil {
					return err
				}
				if got.ToInt().Sign() <= 0 {
					return errors.New("invalid historical balance, should be > zero")
				}
				return nil
			},
		},
		{
			Name:  "get-balance-block-hash-object-require-canonical",
			About: "retrieves an account balance at a canonical block hash with requireCanonical set",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.GetBlock(int(t.chain.Head().NumberU64()) - 10)
				var got hexutil.Big
				ref := map[string]any{"blockHash": block.Hash(), "requireCanonical": true}
				if err := t.rpc.CallContext(ctx, &got, "eth_getBalance", emitContract, ref); err != nil {
					return err
				}
				if got.ToInt().Sign() <= 0 {
					return errors.New("invalid historical balance, should be > zero")
				}
				return nil
			},
		},
		{
			Name:  "get-balance-default-block",
			About: "retrieves an account balance with the block parameter omitted, which defaults to latest",
			Run: func(ctx context.Context, t *T) error {
				addr := emitContract
				var got hexutil.Big
				if err := t.rpc.CallContext(ctx, &got, "eth_getBalance", addr); err != nil {
					return err
				}
				want := t.chain.Balance(addr)
				if got.ToInt().Cmp(want) != 0 {
					return fmt.Errorf("unexpect balance (got: %d, want: %d)", got.ToInt(), want)
				}
				return nil
			},
		},
	},
}

// EthGetBlockByNumber stores a list of all tests against the method.
var EthGetBlockByNumber = MethodTests{
	"eth_getBlockByNumber",
	[]Test{
		{
			Name:  "get-genesis",
			About: "gets block number zero",
			Run: func(ctx context.Context, t *T) error {
				block, err := t.eth.BlockByNumber(ctx, big.NewInt(0))
				if err != nil {
					return err
				}
				if n := block.Number().Uint64(); n != 0 {
					return fmt.Errorf("expected block 0, got block %d", n)
				}
				return nil
			},
		},
		{
			Name:  "get-latest",
			About: "gets the block with tag \"latest\"",
			Run: func(ctx context.Context, t *T) error {
				block, err := t.eth.BlockByNumber(ctx, nil)
				if err != nil {
					return err
				}
				head := t.chain.Head().NumberU64()
				if n := block.Number().Uint64(); n != head {
					return fmt.Errorf("expected block %d, got block %d", head, n)
				}
				return nil
			},
		},
		{
			Name:  "get-safe",
			About: "get the block with tag \"safe\"",
			Run: func(ctx context.Context, t *T) error {
				block, err := t.eth.BlockByNumber(ctx, big.NewInt(int64(rpc.SafeBlockNumber)))
				if err != nil {
					return err
				}
				head := t.chain.Head().NumberU64()
				if n := block.Number().Uint64(); n != head {
					return fmt.Errorf("expected block %d, got block %d", head, n)
				}
				return nil
			},
		},
		{
			Name:  "get-finalized",
			About: "get the block with tag \"finalized\"",
			Run: func(ctx context.Context, t *T) error {
				block, err := t.eth.BlockByNumber(ctx, big.NewInt(int64(rpc.FinalizedBlockNumber)))
				if err != nil {
					return err
				}
				head := t.chain.Head().NumberU64()
				if n := block.Number().Uint64(); n != head {
					return fmt.Errorf("expected block %d, got block %d", head, n)
				}
				return nil
			},
		},
		{
			Name:  "get-block-london-fork",
			About: "requests a block at the London fork",
			Run: func(ctx context.Context, t *T) error {
				hdr, err := t.eth.HeaderByNumber(ctx, t.chain.config.LondonBlock)
				if err != nil {
					return err
				}
				if hdr.BaseFee == nil {
					return fmt.Errorf("missing basefee in block")
				}
				return nil
			},
		},
		{
			Name:  "get-block-merge-fork",
			About: "requests a block at the merge (Paris) fork",
			Run: func(ctx context.Context, t *T) error {
				hdr, err := t.eth.HeaderByNumber(ctx, t.chain.config.MergeNetsplitBlock)
				if err != nil {
					return err
				}
				if hdr.Difficulty.Sign() > 0 {
					return fmt.Errorf("block difficulty > 0")
				}
				return nil
			},
		},
		{
			Name:  "get-block-shanghai-fork",
			About: "requests a block at the Shanghai fork",
			Run: func(ctx context.Context, t *T) error {
				blocknum := t.chain.BlockAtTime(*t.chain.config.ShanghaiTime).Number()
				hdr, err := t.eth.HeaderByNumber(ctx, blocknum)
				if err != nil {
					return err
				}
				if hdr.WithdrawalsHash == nil {
					return fmt.Errorf("block has no withdrawalsHash")
				}
				return nil
			},
		},
		{
			Name:  "get-block-cancun-fork",
			About: "requests a block at the Cancun fork",
			Run: func(ctx context.Context, t *T) error {
				blocknum := t.chain.BlockAtTime(*t.chain.config.CancunTime).Number()
				b, err := t.eth.HeaderByNumber(ctx, blocknum)
				if err != nil {
					return err
				}
				if b.BlobGasUsed == nil {
					return fmt.Errorf("block has no blobGasUsed")
				}
				return nil
			},
		},
		{
			Name:  "get-block-prague-fork",
			About: "requests a block at the Prague fork",
			Run: func(ctx context.Context, t *T) error {
				blocknum := t.chain.txinfo.EIP7002.Block
				hdr, err := t.eth.HeaderByNumber(ctx, big.NewInt(int64(blocknum)))
				if err != nil {
					return err
				}
				if hdr.RequestsHash == nil || *hdr.RequestsHash == types.EmptyRequestsHash {
					return fmt.Errorf("block hash empty or missing requestsHash")
				}
				return nil
			},
		},
		{
			Name:  "get-block-notfound",
			About: "requests a block number that does not exist",
			Run: func(ctx context.Context, t *T) error {
				_, err := t.eth.BlockByNumber(ctx, big.NewInt(1000))
				if !errors.Is(err, ethereum.NotFound) {
					return errors.New("get a non-existent block should return null")
				}
				return nil
			},
		},
	},
}

// EthGetHeaderByNumber stores a list of all tests against the method.
var EthGetHeaderByNumber = MethodTests{
	"eth_getHeaderByNumber",
	[]Test{
		{
			Name:  "get-genesis",
			About: "gets header of block number zero",
			Run: func(ctx context.Context, t *T) error {
				got, err := getHeaderByNumber(ctx, t, hexutil.Uint64(0))
				if err != nil {
					return err
				}
				if n := got.Number.Uint64(); n != 0 {
					return fmt.Errorf("expected header 0, got header %d", n)
				}
				return nil
			},
		},
		{
			Name:  "get-latest",
			About: "gets the header with tag \"latest\"",
			Run: func(ctx context.Context, t *T) error {
				got, err := getHeaderByNumber(ctx, t, "latest")
				if err != nil {
					return err
				}
				head := t.chain.Head().NumberU64()
				if n := got.Number.Uint64(); n != head {
					return fmt.Errorf("expected header %d, got header %d", head, n)
				}
				return nil
			},
		},
		{
			Name:  "get-safe",
			About: "get the header with tag \"safe\"",
			Run: func(ctx context.Context, t *T) error {
				got, err := getHeaderByNumber(ctx, t, "safe")
				if err != nil {
					return err
				}
				head := t.chain.Head().NumberU64()
				if n := got.Number.Uint64(); n != head {
					return fmt.Errorf("expected header %d, got header %d", head, n)
				}
				return nil
			},
		},
		{
			Name:  "get-finalized",
			About: "get the header with tag \"finalized\"",
			Run: func(ctx context.Context, t *T) error {
				got, err := getHeaderByNumber(ctx, t, "finalized")
				if err != nil {
					return err
				}
				head := t.chain.Head().NumberU64()
				if n := got.Number.Uint64(); n != head {
					return fmt.Errorf("expected header %d, got header %d", head, n)
				}
				return nil
			},
		},
		{
			Name:  "get-header-london-fork",
			About: "requests a header at the London fork",
			Run: func(ctx context.Context, t *T) error {
				got, err := getHeaderByNumber(ctx, t, (*hexutil.Big)(t.chain.config.LondonBlock))
				if err != nil {
					return err
				}
				if got.BaseFee == nil {
					return fmt.Errorf("missing basefee in header")
				}
				return nil
			},
		},
		{
			Name:  "get-header-merge-fork",
			About: "requests a header at the merge (Paris) fork",
			Run: func(ctx context.Context, t *T) error {
				got, err := getHeaderByNumber(ctx, t, (*hexutil.Big)(t.chain.config.MergeNetsplitBlock))
				if err != nil {
					return err
				}
				if got.Difficulty.Sign() > 0 {
					return fmt.Errorf("header difficulty > 0")
				}
				return nil
			},
		},
		{
			Name:  "get-header-shanghai-fork",
			About: "requests a header at the Shanghai fork",
			Run: func(ctx context.Context, t *T) error {
				blocknum := t.chain.BlockAtTime(*t.chain.config.ShanghaiTime).Number()
				got, err := getHeaderByNumber(ctx, t, (*hexutil.Big)(blocknum))
				if err != nil {
					return err
				}
				if got.WithdrawalsHash == nil {
					return fmt.Errorf("header has no withdrawalsHash")
				}
				return nil
			},
		},
		{
			Name:  "get-header-cancun-fork",
			About: "requests a header at the Cancun fork",
			Run: func(ctx context.Context, t *T) error {
				blocknum := t.chain.BlockAtTime(*t.chain.config.CancunTime).Number()
				got, err := getHeaderByNumber(ctx, t, (*hexutil.Big)(blocknum))
				if err != nil {
					return err
				}
				if got.BlobGasUsed == nil {
					return fmt.Errorf("header has no blobGasUsed")
				}
				return nil
			},
		},
		{
			Name:  "get-header-prague-fork",
			About: "requests a header at the Prague fork",
			Run: func(ctx context.Context, t *T) error {
				blocknum := t.chain.txinfo.EIP7002.Block
				got, err := getHeaderByNumber(ctx, t, hexutil.Uint64(blocknum))
				if err != nil {
					return err
				}
				if got.RequestsHash == nil || *got.RequestsHash == types.EmptyRequestsHash {
					return fmt.Errorf("header hash empty or missing requestsHash")
				}
				return nil
			},
		},
		{
			Name:  "get-header-notfound",
			About: "requests a header number that does not exist",
			Run: func(ctx context.Context, t *T) error {
				var got *types.Header
				if err := t.rpc.CallContext(ctx, &got, "eth_getHeaderByNumber", hexutil.Uint64(1000)); err != nil {
					return err
				}
				if got != nil {
					return errors.New("expected null response")
				}
				return nil
			},
		},
	},
}

func getHeaderByNumber(ctx context.Context, t *T, block any) (*types.Header, error) {
	var got *types.Header
	if err := t.rpc.CallContext(ctx, &got, "eth_getHeaderByNumber", block); err != nil {
		return nil, err
	}
	if got == nil {
		return nil, errors.New("header not found")
	}
	return got, nil
}

// EthCall stores a list of all tests against the method.
var EthCall = MethodTests{
	"eth_call",
	[]Test{
		{
			Name: "call-unfunded-sender",
			About: `Performs a call with a zero-value transfer from an unfunded sender with all gas fee
fields omitted. The request must not fail merely because the sender cannot afford the client's fee defaults.`,
			Run: func(ctx context.Context, t *T) error {
				msg := map[string]any{
					"from": common.Address{0xaa},
					"to":   common.Address{0xbb},
				}
				var result hexutil.Bytes
				if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, "latest"); err != nil {
					return err
				}
				if len(result) != 0 {
					return fmt.Errorf("unexpected return data: %x", result)
				}
				return nil
			},
		},
		{
			Name:  "call-contract",
			About: "performs a basic contract call with default settings",
			Run: func(ctx context.Context, t *T) error {
				msg := ethereum.CallMsg{
					To: &t.chain.txinfo.CallMeContract.Addr,
					// This is the expected input that makes the call pass.
					// See https://github.com/ethereum/hive/blob/master/cmd/hivechain/contracts/callme.eas
					Data: []byte{0xff, 0x01},
				}
				result, err := t.eth.CallContract(ctx, msg, nil)
				if err != nil {
					return err
				}
				want := []byte{0xff, 0xee}
				if !bytes.Equal(result, want) {
					return fmt.Errorf("unexpected return value (got: %#x, want: %#x)", result, want)
				}
				return nil
			},
		},
		{
			Name: "call-block-hash-object",
			About: `Performs a call at a block hash given as an EIP-1898 object.
Calls the callenv contract, whose echoed block number makes the result differ per
block, so a client that ignored the block parameter would not match.`,
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.GetBlock(int(t.chain.Head().NumberU64()) - 10)
				msg := map[string]any{"to": t.chain.txinfo.CallEnvContract.Addr}
				var result hexutil.Bytes
				ref := map[string]any{"blockHash": block.Hash()}
				if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, ref); err != nil {
					return err
				}
				if len(result) == 0 {
					return fmt.Errorf("empty call result")
				}
				return nil
			},
		},
		{
			Name: "call-callenv",
			About: `Performs a call to the callenv contract, which echoes the EVM transaction environment.
See https://github.com/ethereum/hive/tree/master/cmd/hivechain/contracts/callenv.eas for the output structure.`,
			Run: func(ctx context.Context, t *T) error {
				msg := ethereum.CallMsg{
					To: &t.chain.txinfo.CallEnvContract.Addr,
				}
				result, err := t.eth.CallContract(ctx, msg, nil)
				if err != nil {
					return err
				}
				if len(result) == 0 {
					return fmt.Errorf("empty call result")
				}
				return nil
			},
		},
		{
			Name: "call-callenv-options-eip1559",
			About: `Performs a call to the callenv contract, which echoes the EVM transaction environment.
This call uses EIP1559 transaction options.
See https://github.com/ethereum/hive/tree/master/cmd/hivechain/contracts/callenv.eas for the output structure.`,
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(1)
				basefee := t.chain.Head().BaseFee()
				basefee.Add(basefee, big.NewInt(1))
				msg := ethereum.CallMsg{
					From:      sender,
					To:        &t.chain.txinfo.CallEnvContract.Addr,
					Gas:       60000,
					GasFeeCap: basefee,
					GasTipCap: big.NewInt(11),
					Value:     big.NewInt(23),
					Data:      []byte{0x33, 0x34, 0x35},
				}
				result, err := t.eth.CallContract(ctx, msg, nil)
				if err != nil {
					return err
				}
				if len(result) == 0 {
					return fmt.Errorf("empty call result")
				}
				return nil
			},
		},
		{
			Name:  "call-eip7702-delegation",
			About: `Performs a call to an account that has an EIP-7702 code delegation.`,
			Run: func(ctx context.Context, t *T) error {
				msg := ethereum.CallMsg{
					To:  &t.chain.txinfo.EIP7702.Account,
					Gas: 100000,
				}
				result, err := t.eth.CallContract(ctx, msg, nil)
				if err != nil {
					return err
				}
				if len(result) == 0 {
					return fmt.Errorf("empty call result")
				}
				expectedOutput := slices.Concat(
					make([]byte, 12),
					t.chain.txinfo.EIP7702.Account[:],
					[]byte("invoked"),
					make([]byte, 25),
				)
				if !bytes.Equal(result, expectedOutput) {
					return fmt.Errorf("wrong return value: %x", result)
				}
				return nil
			},
		},
		{
			Name:  "call-revert-abi-panic",
			About: "calls a contract that reverts with an ABI-encoded Panic(uint) value",
			Run: func(ctx context.Context, t *T) error {
				msg := ethereum.CallMsg{
					To:   &t.chain.txinfo.CallRevertContract.Addr,
					Gas:  100000,
					Data: []byte{0}, // triggers panic(uint) revert
				}
				got, err := t.eth.CallContract(ctx, msg, nil)
				if len(got) != 0 {
					return fmt.Errorf("unexpected return value (got: %s, want: nil)", hexutil.Bytes(got))
				}
				if err == nil {
					return fmt.Errorf("expected error for reverting call")
				}
				return nil
			},
		},
		{
			Name:  "call-revert-abi-error",
			About: "calls a contract that reverts with an ABI-encoded Error(string) value",
			Run: func(ctx context.Context, t *T) error {
				msg := ethereum.CallMsg{
					To:   &t.chain.txinfo.CallRevertContract.Addr,
					Gas:  100000,
					Data: []byte{1}, // triggers error(string) revert
				}
				got, err := t.eth.CallContract(ctx, msg, nil)
				if len(got) != 0 {
					return fmt.Errorf("unexpected return value (got: %s, want: nil)", hexutil.Bytes(got))
				}
				if err == nil {
					return fmt.Errorf("expected error for reverting call")
				}
				return nil
			},
		},
		gasScheduleTest(
			"call-gas-schedule-berlin",
			"at the Berlin fork block. KZG, BLS12 and P256VERIFY are not yet precompiles, so calls to them cost the same as a call to a missing account.",
			func(c *Chain) *types.Block { return c.GetBlock(int(c.Config().BerlinBlock.Int64())) },
			gasSchedule{
				SloadCold: params.ColdSloadCostEIP2929, SloadWarm: params.WarmStorageReadCostEIP2929,
				Balance: params.ColdAccountAccessCostEIP2929, Sstore: params.SstoreSetGasEIP2200,
				CallMissing: params.ColdAccountAccessCostEIP2929, Modexp: params.WarmStorageReadCostEIP2929 + 200,
				KZG: params.ColdAccountAccessCostEIP2929, BLS: params.ColdAccountAccessCostEIP2929, P256: params.ColdAccountAccessCostEIP2929,
			},
		),
		gasScheduleTest(
			"call-gas-schedule-before-prague",
			"at the last block before Prague. The KZG precompile fails on empty input and consumes the call gas; BLS12 and P256VERIFY are not yet precompiles.",
			func(c *Chain) *types.Block {
				return c.GetBlock(int(c.BlockAtTime(*c.Config().PragueTime).NumberU64()) - 1)
			},
			gasSchedule{
				SloadCold: params.ColdSloadCostEIP2929, SloadWarm: params.WarmStorageReadCostEIP2929,
				Balance: params.ColdAccountAccessCostEIP2929, Sstore: params.SstoreSetGasEIP2200,
				CallMissing: params.ColdAccountAccessCostEIP2929, Modexp: params.WarmStorageReadCostEIP2929 + 200,
				KZG: params.WarmStorageReadCostEIP2929 + gasScheduleCallGas, BLS: params.ColdAccountAccessCostEIP2929, P256: params.ColdAccountAccessCostEIP2929,
			},
		),
		gasScheduleTest(
			"call-gas-schedule-before-amsterdam",
			"at the last block before Amsterdam. All precompiles are active, MODEXP has the Osaka minimum cost, and SSTORE has no Amsterdam state gas.",
			func(c *Chain) *types.Block {
				return c.GetBlock(int(c.BlockAtTime(*c.Config().AmsterdamTime).NumberU64()) - 1)
			},
			gasSchedule{
				SloadCold: params.ColdSloadCostEIP2929, SloadWarm: params.WarmStorageReadCostEIP2929,
				Balance: params.ColdAccountAccessCostEIP2929, Sstore: params.SstoreSetGasEIP2200,
				CallMissing: params.ColdAccountAccessCostEIP2929, Modexp: params.WarmStorageReadCostEIP2929 + 500,
				KZG: params.WarmStorageReadCostEIP2929 + gasScheduleCallGas, BLS: params.WarmStorageReadCostEIP2929 + gasScheduleCallGas,
				P256: params.WarmStorageReadCostEIP2929 + params.P256VerifyGas,
			},
		),
		{
			Name:  "call-fork-inactive-access-list",
			About: "calls with an empty access list on a block before Berlin. The request is invalid because EIP-2930 is not active.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":       sender,
					"to":         common.Address{0x01},
					"accessList": types.AccessList{},
				}
				block := hexutil.Uint64(t.chain.Config().BerlinBlock.Uint64() - 1)
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, block); err == nil {
					return fmt.Errorf("expected error for access list before Berlin")
				}
				return nil
			},
		},
		{
			Name:  "call-fork-inactive-fee-fields-zero",
			About: "calls with zero maxFeePerGas and maxPriorityFeePerGas on a block before London. The request is invalid because EIP-1559 is not active, even when the values are zero.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":                 sender,
					"to":                   common.Address{0x01},
					"maxFeePerGas":         (*hexutil.Big)(common.Big0),
					"maxPriorityFeePerGas": (*hexutil.Big)(common.Big0),
				}
				block := hexutil.Uint64(t.chain.Config().LondonBlock.Uint64() - 1)
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, block); err == nil {
					return fmt.Errorf("expected error for EIP-1559 fee fields before London")
				}
				return nil
			},
		},
		{
			Name:  "call-fork-inactive-priority-fee",
			About: "calls with only maxPriorityFeePerGas on a block before London. The request is invalid because EIP-1559 is not active.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":                 sender,
					"to":                   common.Address{0x01},
					"maxPriorityFeePerGas": (*hexutil.Big)(big.NewInt(params.GWei)),
				}
				block := hexutil.Uint64(t.chain.Config().LondonBlock.Uint64() - 1)
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, block); err == nil {
					return fmt.Errorf("expected error for maxPriorityFeePerGas before London")
				}
				return nil
			},
		},
		{
			Name:  "call-fork-inactive-blob-hashes",
			About: "calls with blob versioned hashes on a block before Cancun. The request is invalid because EIP-4844 is not active.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":                sender,
					"to":                  common.Address{0x01},
					"blobVersionedHashes": []common.Hash{{0x01}},
				}
				block := hexutil.Uint64(t.chain.BlockAtTime(*t.chain.Config().CancunTime).NumberU64() - 1)
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, block); err == nil {
					return fmt.Errorf("expected error for blob hashes before Cancun")
				}
				return nil
			},
		},
		{
			Name:  "call-fork-inactive-authorization-list",
			About: "calls with an authorization list on a block before Prague. The request is invalid because EIP-7702 is not active.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":              sender,
					"to":                common.Address{0x01},
					"authorizationList": []types.SetCodeAuthorization{{Address: common.Address{0x01}}},
				}
				block := hexutil.Uint64(t.chain.BlockAtTime(*t.chain.Config().PragueTime).NumberU64() - 1)
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, block); err == nil {
					return fmt.Errorf("expected error for authorization list before Prague")
				}
				return nil
			},
		},
		{
			Name:  "call-gas-price-before-london",
			About: "calls with gasPrice set on a block before London. gasPrice is valid at every fork.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":     sender,
					"to":       common.Address{0x01},
					"gas":      hexutil.Uint64(params.TxGas),
					"gasPrice": (*hexutil.Big)(big.NewInt(params.GWei)),
				}
				block := hexutil.Uint64(t.chain.Config().LondonBlock.Uint64() - 1)
				var result hexutil.Bytes
				return t.rpc.CallContext(ctx, &result, "eth_call", msg, block)
			},
		},
		{
			Name:  "call-blob-fee-without-hashes-before-cancun",
			About: "calls with maxFeePerBlobGas and no blob hashes on a block before Cancun. The request is invalid at every fork.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":             sender,
					"to":               common.Address{0x01},
					"maxFeePerBlobGas": (*hexutil.Big)(big.NewInt(1)),
				}
				block := hexutil.Uint64(t.chain.BlockAtTime(*t.chain.Config().CancunTime).NumberU64() - 1)
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, block); err == nil {
					return fmt.Errorf("expected error for maxFeePerBlobGas without blob hashes")
				}
				return nil
			},
		},
		{
			Name:  "call-blob-fee-without-hashes",
			About: "calls with maxFeePerBlobGas and no blob hashes. The request is invalid at every fork.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":             sender,
					"to":               common.Address{0x01},
					"maxFeePerBlobGas": (*hexutil.Big)(big.NewInt(1)),
				}
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, "latest"); err == nil {
					return fmt.Errorf("expected error for maxFeePerBlobGas without blob hashes")
				}
				return nil
			},
		},
		{
			Name:  "call-empty-blob-hashes",
			About: "calls with an empty blobVersionedHashes list and no maxFeePerBlobGas. The request is invalid at every fork.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":                sender,
					"to":                  common.Address{0x01},
					"blobVersionedHashes": []common.Hash{},
				}
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, "latest"); err == nil {
					return fmt.Errorf("expected error for empty blobVersionedHashes")
				}
				return nil
			},
		},
		{
			Name:  "call-blob-fee-empty-blob-hashes",
			About: "calls with maxFeePerBlobGas and an empty blobVersionedHashes list. The request is invalid at every fork.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":                sender,
					"to":                  common.Address{0x01},
					"maxFeePerBlobGas":    (*hexutil.Big)(big.NewInt(1)),
					"blobVersionedHashes": []common.Hash{},
				}
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, "latest"); err == nil {
					return fmt.Errorf("expected error for maxFeePerBlobGas with empty blobVersionedHashes")
				}
				return nil
			},
		},
		{
			Name:  "call-type-access-list-before-berlin",
			About: "calls with type 0x1 and no access list on a block before Berlin. The client ignores type, so the call runs as a legacy call.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from": sender,
					"to":   common.Address{0x01},
					"type": hexutil.Uint64(types.AccessListTxType),
				}
				block := hexutil.Uint64(t.chain.Config().BerlinBlock.Uint64() - 1)
				var result hexutil.Bytes
				return t.rpc.CallContext(ctx, &result, "eth_call", msg, block)
			},
		},
		{
			Name:  "call-type-blob-before-cancun",
			About: "calls with type 0x3 and no blob fields on a block before Cancun. The client ignores type, so the call runs without blobs.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from": sender,
					"to":   common.Address{0x01},
					"type": hexutil.Uint64(types.BlobTxType),
				}
				block := hexutil.Uint64(t.chain.BlockAtTime(*t.chain.Config().CancunTime).NumberU64() - 1)
				var result hexutil.Bytes
				return t.rpc.CallContext(ctx, &result, "eth_call", msg, block)
			},
		},
		{
			Name:  "call-type-set-code-before-prague",
			About: "calls with type 0x4 and no authorization list on a block before Prague. The client ignores type, so the call runs without authorizations.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from": sender,
					"to":   common.Address{0x01},
					"type": hexutil.Uint64(types.SetCodeTxType),
				}
				block := hexutil.Uint64(t.chain.BlockAtTime(*t.chain.Config().PragueTime).NumberU64() - 1)
				var result hexutil.Bytes
				return t.rpc.CallContext(ctx, &result, "eth_call", msg, block)
			},
		},
		{
			Name:  "call-type-unknown",
			About: "calls with type 0x7f, which is not a known transaction type. The client ignores type.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from": sender,
					"to":   common.Address{0x01},
					"type": hexutil.Uint64(0x7f),
				}
				var result hexutil.Bytes
				return t.rpc.CallContext(ctx, &result, "eth_call", msg, "latest")
			},
		},
		{
			Name: "call-type-legacy-with-fee-fields",
			About: `creates a contract that returns GASPRICE, with type 0x0 and the EIP-1559 fee fields.
The client ignores type, so the fee fields set the gas price to the base fee plus the priority fee.`,
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":                 sender,
					"type":                 hexutil.Uint64(types.LegacyTxType),
					"gas":                  hexutil.Uint64(300000),
					"maxFeePerGas":         (*hexutil.Big)(big.NewInt(2 * params.GWei)),
					"maxPriorityFeePerGas": (*hexutil.Big)(big.NewInt(params.GWei)),
					// GASPRICE PUSH1 0 MSTORE PUSH1 32 PUSH1 0 RETURN
					"input": hexutil.Bytes(common.FromHex("0x3a60005260206000f3")),
				}
				var result hexutil.Bytes
				if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, "latest"); err != nil {
					return err
				}
				want := new(big.Int).Add(t.chain.Head().BaseFee(), big.NewInt(params.GWei))
				if got := new(big.Int).SetBytes(result); got.Cmp(want) != 0 {
					return fmt.Errorf("wrong GASPRICE: got %v, want %v", got, want)
				}
				return nil
			},
		},
		{
			Name: "call-type-legacy-with-access-list",
			About: `creates a contract that reads the balance of an address and returns the remaining gas, with type 0x0
and an access list that contains the address. The client ignores type, so the result equals the second call,
which sends the same request without type.`,
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				target := common.Address{0x01}
				// PUSH20 target BALANCE POP GAS PUSH1 0 MSTORE PUSH1 32 PUSH1 0 RETURN
				code := append(append([]byte{0x73}, target.Bytes()...), common.FromHex("0x31505a60005260206000f3")...)
				msg := map[string]any{
					"from":       sender,
					"type":       hexutil.Uint64(types.LegacyTxType),
					"gas":        hexutil.Uint64(300000),
					"accessList": types.AccessList{{Address: target, StorageKeys: []common.Hash{}}},
					"input":      hexutil.Bytes(code),
				}
				var withType, withoutType hexutil.Bytes
				if err := t.rpc.CallContext(ctx, &withType, "eth_call", msg, "latest"); err != nil {
					return err
				}
				delete(msg, "type")
				if err := t.rpc.CallContext(ctx, &withoutType, "eth_call", msg, "latest"); err != nil {
					return err
				}
				if !bytes.Equal(withType, withoutType) {
					return fmt.Errorf("type changed the result: %x != %x", withType, withoutType)
				}
				return nil
			},
		},
	},
}

// calldataFloor is the EIP-7623 floor of a transfer at the head block.
func calldataFloor(t *T, from, to common.Address, value uint64, input []byte) (uint64, error) {
	head := t.chain.Head()
	rules := t.chain.Config().Rules(head.Number(), true, head.Time())
	return core.FloorDataGas(rules, from, &to, uint256.NewInt(value), input, nil)
}

// estimateValueTransfer builds a 1-wei transfer. withAuth attaches one dummy EIP-7702 authorization.
// The recipient already exists, so the transfer pays no account creation and the calldata floor binds.
func estimateValueTransfer(t *T, input hexutil.Bytes, withAuth bool) map[string]any {
	sender, nonce := t.chain.GetSender(0)
	recipient, _ := t.chain.GetSender(1)
	msg := map[string]any{
		"from":  sender,
		"to":    recipient,
		"value": hexutil.Uint64(1),
		"nonce": hexutil.Uint64(nonce),
		"input": input,
	}
	if !withAuth {
		return msg
	}
	msg["type"] = "0x4"
	msg["authorizationList"] = []map[string]any{{
		"chainId": "0x1",
		"address": "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"nonce":   "0x0",
		"yParity": "0x0",
		"r":       "0x1111111111111111111111111111111111111111111111111111111111111111",
		"s":       "0x2222222222222222222222222222222222222222222222222222222222222222",
	}}
	return msg
}

type gasSchedule struct {
	SloadCold, SloadWarm, Balance, Sstore uint64
	CallMissing, Modexp, KZG, BLS, P256   uint64
}

const gasScheduleCallGas = 10000

// gasScheduleCode is initcode that reads GAS around each operation of gasSchedule,
// in field order, and returns the readings as 32-byte words.
func gasScheduleCode(account common.Address) []byte {
	var code []byte
	words := 0
	mark := func() {
		code = append(code, byte(vm.GAS), byte(vm.PUSH2), byte(words*32>>8), byte(words*32), byte(vm.MSTORE))
		words++
	}
	call := func(target []byte) {
		code = append(code, byte(vm.PUSH1), 0, byte(vm.PUSH1), 0, byte(vm.PUSH1), 0, byte(vm.PUSH1), 0, byte(vm.PUSH1), 0)
		code = append(code, byte(vm.PUSH1)+byte(len(target)-1))
		code = append(code, target...)
		code = append(code, byte(vm.PUSH2), byte(gasScheduleCallGas>>8), byte(gasScheduleCallGas&0xff), byte(vm.CALL), byte(vm.POP))
		mark()
	}
	mark()
	code = append(code, byte(vm.PUSH1), 0, byte(vm.SLOAD), byte(vm.POP))
	mark()
	code = append(code, byte(vm.PUSH1), 0, byte(vm.SLOAD), byte(vm.POP))
	mark()
	code = append(append(code, byte(vm.PUSH20)), account.Bytes()...)
	code = append(code, byte(vm.BALANCE), byte(vm.POP))
	mark()
	code = append(code, byte(vm.PUSH1), 1, byte(vm.PUSH1), 0, byte(vm.SSTORE))
	mark()
	call([]byte{0xde, 0xad})
	call([]byte{0x05})
	call([]byte{0x0a})
	call([]byte{0x0b})
	call([]byte{0x01, 0x00})
	code = append(code, byte(vm.PUSH2), byte(words*32>>8), byte(words*32), byte(vm.PUSH1), 0, byte(vm.RETURN))
	return code
}

func gasScheduleTest(name, about string, block func(*Chain) *types.Block, want gasSchedule) Test {
	return Test{
		Name:  name,
		About: "Measures the gas of storage, account and precompile operations with the GAS opcode, " + about,
		Run: func(ctx context.Context, t *T) error {
			sender, _ := t.chain.GetSender(0)
			msg := map[string]any{
				"from":  sender,
				"gas":   hexutil.Uint64(1000000),
				"input": hexutil.Bytes(gasScheduleCode(t.chain.txinfo.CallMeContract.Addr)),
			}
			var result hexutil.Bytes
			if err := t.rpc.CallContext(ctx, &result, "eth_call", msg, hexutil.Uint64(block(t.chain).NumberU64())); err != nil {
				return err
			}
			if len(result) != 10*32 {
				return fmt.Errorf("unexpected result length %d", len(result))
			}
			var readings [10]uint64
			for i := range readings {
				readings[i] = new(big.Int).SetBytes(result[i*32 : (i+1)*32]).Uint64()
			}
			// Each difference also pays for the operation's pushes and POP, for the
			// PUSH2 and MSTORE that store the reading with one word of memory
			// expansion, and for the next GAS.
			cost := func(i int, overhead uint64) uint64 { return readings[i] - readings[i+1] - overhead }
			got := gasSchedule{
				SloadCold: cost(0, 16), SloadWarm: cost(1, 16), Balance: cost(2, 16), Sstore: cost(3, 17),
				CallMissing: cost(4, 34), Modexp: cost(5, 34), KZG: cost(6, 34), BLS: cost(7, 34), P256: cost(8, 34),
			}
			if got != want {
				return fmt.Errorf("unexpected gas schedule\n got: %+v\nwant: %+v", got, want)
			}
			return nil
		},
	}
}

var estimateGasTestScript = `
if (BigInt(messages[1].response.result) <= 5000) {
    throw new Error("invalid gas estimation result");
}
`

// calldataFloorGas is the EIP-7623 floor of the transfer in
// estimate-eip7623-calldata-floor on the test chain. The fill checks it
// against the floor that go-ethereum computes.
const calldataFloorGas = 23048

// calldataFloorScript accepts an estimate at or up to 10% above the floor,
// because clients stop their search within different tolerances.
var calldataFloorScript = fmt.Sprintf(`
const floor = BigInt(%d);
const plain = BigInt(messages[1].response.result);
const auth = BigInt(messages[3].response.result);
if (plain < floor) throw new Error("estimate " + plain + " is below the calldata floor " + floor);
if (plain > floor * 11n / 10n) throw new Error("estimate " + plain + " is more than 10%% above the calldata floor " + floor);
if (auth <= plain) throw new Error("estimate with an authorization " + auth + " is not above " + plain);
`, calldataFloorGas)

// EthEstimateGas stores a list of all tests against the method.
var EthEstimateGas = MethodTests{
	"eth_estimateGas",
	[]Test{
		{
			Name: "estimate-unfunded-sender",
			About: `Estimates a zero-value transfer from an unfunded sender with all gas fee fields omitted.
The request must not fail merely because the sender cannot afford the client's fee defaults.`,
			Run: func(ctx context.Context, t *T) error {
				msg := map[string]any{
					"from": common.Address{0xaa},
					"to":   common.Address{0xbb},
				}
				var got hexutil.Uint64
				if err := t.rpc.CallContext(ctx, &got, "eth_estimateGas", msg, "latest"); err != nil {
					return err
				}
				// post-Amsterdam (EIP-2780), a zero-value transfer costs 15000
				want := uint64(15000)
				if uint64(got) != want {
					return fmt.Errorf("unexpected return value (got: %d, want: %d)", got, want)
				}
				return nil
			},
		},
		{
			Name:  "estimate-simple-transfer",
			About: "estimates a simple transfer",
			Run: func(ctx context.Context, t *T) error {
				msg := ethereum.CallMsg{From: common.Address{0xaa}, To: &common.Address{0x01}}
				got, err := t.eth.EstimateGas(ctx, msg)
				if err != nil {
					return err
				}
				// post-Amsterdam (EIP-2780), a zero-value transfer to an existing account costs 15000
				want := uint64(15000)
				if got != want {
					return fmt.Errorf("unexpected return value (got: %d, want: %d)", got, want)
				}
				return nil
			},
		},
		{
			Name:  "estimate-blockhash",
			About: "estimates a simple transfer at a specific block hash",
			Run: func(ctx context.Context, t *T) error {
				msg := map[string]any{
					"from": common.Address{0xaa},
					"to":   common.Address{0x01},
				}
				var got hexutil.Uint64
				if err := t.rpc.CallContext(ctx, &got, "eth_estimateGas", msg, t.chain.Head().Hash()); err != nil {
					return err
				}
				// post-Amsterdam (EIP-2780), a zero-value transfer to an existing account costs 15000
				want := uint64(15000)
				if uint64(got) != want {
					return fmt.Errorf("unexpected return value (got: %d, want: %d)", got, want)
				}
				return nil
			},
		},
		{
			Name:             "estimate-successful-call",
			About:            "estimates a successful contract call",
			SpecOnly:         true, // EVM gas estimation is not required to be identical across clients
			ValidationScript: estimateGasTestScript,
			Run: func(ctx context.Context, t *T) error {
				caller := common.Address{1, 2, 3}
				callme := t.chain.txinfo.CallMeContract.Addr
				msg := ethereum.CallMsg{
					From: caller,
					To:   &callme,
					// This is the expected input that makes the call pass.
					// See https://github.com/ethereum/hive/blob/master/cmd/hivechain/contracts/callme.eas
					Data: []byte{0xff, 0x01},
				}
				got, err := t.eth.EstimateGas(ctx, msg)
				if err != nil {
					return err
				}
				want := uint64(15288)
				if got != want {
					return fmt.Errorf("unexpected return value (got: %d, want: %d)", got, want)
				}
				return nil
			},
		},
		{
			Name:     "estimate-failed-call",
			About:    "estimates a contract call that reverts",
			SpecOnly: true, // EVM gas estimation is not required to be identical across clients
			Run: func(ctx context.Context, t *T) error {
				caller := common.Address{1, 2, 3}
				callme := t.chain.txinfo.CallMeContract.Addr
				msg := ethereum.CallMsg{
					From: caller,
					To:   &callme,
					Data: []byte{0xff, 0x03, 0x04, 0x05},
				}
				if _, err := t.eth.EstimateGas(ctx, msg); err == nil {
					return fmt.Errorf("expected error for failed contract call")
				}
				return nil
			},
		},
		{
			Name:     "estimate-call-abi-error",
			About:    "estimates a contract call that reverts using Solidity Error(string) data",
			SpecOnly: true, // EVM gas estimation is not required to be identical across clients
			Run: func(ctx context.Context, t *T) error {
				caller := common.Address{1, 2, 3}
				contract := t.chain.txinfo.CallRevertContract.Addr
				msg := ethereum.CallMsg{
					From: caller,
					To:   &contract,
					Data: []byte{1}, // triggers error(string) revert
				}
				if _, err := t.eth.EstimateGas(ctx, msg); err == nil {
					return fmt.Errorf("expected error for failed contract call")
				}
				return nil
			},
		},
		{
			Name:             "estimate-with-eip7702",
			About:            "checks that including an EIP-7720 authorization in the message increases gas",
			SpecOnly:         true,
			ValidationScript: estimateGasTestScript,
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(0)
				to := common.Address{0x01}
				baseMsg := map[string]any{
					"from":  sender,
					"to":    to,
					"value": hexutil.Uint64(1),
					"nonce": hexutil.Uint64(nonce),
				}

				withAuth := map[string]any{
					"type":  "0x4",
					"from":  sender,
					"to":    to,
					"value": hexutil.Uint64(1),
					"nonce": hexutil.Uint64(nonce),
					"authorizationList": []map[string]any{
						{
							"chainId": "0x1",
							"address": "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
							"nonce":   "0x0",
							"yParity": "0x0",
							"r":       "0x1111111111111111111111111111111111111111111111111111111111111111",
							"s":       "0x2222222222222222222222222222222222222222222222222222222222222222",
						},
					},
				}
				var baseGas, authGas hexutil.Uint64
				if err := t.rpc.CallContext(ctx, &baseGas, "eth_estimateGas", baseMsg); err != nil {
					return fmt.Errorf("base estimation failed: %v", err)
				}
				if err := t.rpc.CallContext(ctx, &authGas, "eth_estimateGas", withAuth); err != nil {
					return fmt.Errorf("with auth estimation failed: %v", err)
				}
				if authGas <= baseGas {
					return fmt.Errorf("expected higher gas with auth (got: %d, base: %d)", authGas, baseGas)
				}
				return nil
			},
		},
		{
			Name:             "estimate-eip7623-calldata-floor",
			About:            "a 1-wei transfer with 32 zero bytes of calldata to an existing account runs no code, so the EIP-7623 calldata floor binds and the estimate is at least the floor; an authorization costs more",
			SpecOnly:         true,
			ValidationScript: calldataFloorScript,
			Run: func(ctx context.Context, t *T) error {
				input := hexutil.Bytes(make([]byte, 32))
				var floorGas, authGas hexutil.Uint64
				if err := t.rpc.CallContext(ctx, &floorGas, "eth_estimateGas", estimateValueTransfer(t, input, false)); err != nil {
					return fmt.Errorf("floor estimation failed: %v", err)
				}
				if err := t.rpc.CallContext(ctx, &authGas, "eth_estimateGas", estimateValueTransfer(t, input, true)); err != nil {
					return fmt.Errorf("authorization estimation failed: %v", err)
				}
				sender, _ := t.chain.GetSender(0)
				recipient, _ := t.chain.GetSender(1)
				floor, err := calldataFloor(t, sender, recipient, 1, input)
				if err != nil {
					return err
				}
				if floor != calldataFloorGas {
					return fmt.Errorf("the calldata floor is %d, update calldataFloorGas (%d)", floor, calldataFloorGas)
				}
				if uint64(floorGas) < floor || uint64(floorGas) > floor*11/10 {
					return fmt.Errorf("expected an estimate from the calldata floor up to 10%% above it (got: %d, floor: %d)", floorGas, floor)
				}
				if authGas <= floorGas {
					return fmt.Errorf("expected authorization above the calldata floor (got: %d, floor: %d)", authGas, floorGas)
				}
				return nil
			},
		},
		{
			Name:             "estimate-with-eip4844",
			About:            "checks gas estimation for blob transactions (EIP-4844)",
			SpecOnly:         true,
			ValidationScript: estimateGasTestScript,
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(0)
				to := common.Address{0x01}
				msg := map[string]any{
					"type":             "0x3",
					"from":             sender,
					"to":               to,
					"value":            hexutil.Uint64(1),
					"nonce":            hexutil.Uint64(nonce),
					"maxFeePerBlobGas": "0x5",
					"blobVersionedHashes": []string{
						"0x0100000000000000000000000000000000000000000000000000000000000000",
					},
				}
				var gas hexutil.Uint64
				if err := t.rpc.CallContext(ctx, &gas, "eth_estimateGas", msg); err != nil {
					return fmt.Errorf("estimation failed: %v", err)
				}
				if gas < 21000 {
					return fmt.Errorf("expected blob tx to require more than base gas, got %d", gas)
				}
				return nil
			},
		},
		{
			Name:  "estimate-fork-inactive-access-list",
			About: "estimates a transfer with an empty access list on a block before Berlin. The request is invalid because EIP-2930 is not active.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":       sender,
					"to":         common.Address{0x01},
					"accessList": types.AccessList{},
				}
				block := hexutil.Uint64(t.chain.Config().BerlinBlock.Uint64() - 1)
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_estimateGas", msg, block); err == nil {
					return fmt.Errorf("expected error for access list before Berlin")
				}
				return nil
			},
		},
		{
			Name:  "estimate-fork-inactive-fee-fields",
			About: "estimates a transfer with maxFeePerGas and maxPriorityFeePerGas on a block before London. The request is invalid because EIP-1559 is not active.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":                 sender,
					"to":                   common.Address{0x01},
					"maxFeePerGas":         (*hexutil.Big)(big.NewInt(2 * params.GWei)),
					"maxPriorityFeePerGas": (*hexutil.Big)(big.NewInt(params.GWei)),
				}
				block := hexutil.Uint64(t.chain.Config().LondonBlock.Uint64() - 1)
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_estimateGas", msg, block); err == nil {
					return fmt.Errorf("expected error for EIP-1559 fee fields before London")
				}
				return nil
			},
		},
		{
			Name:  "estimate-blob-fee-without-hashes-before-cancun",
			About: "estimates a transfer with maxFeePerBlobGas and no blob hashes on a block before Cancun. The request is invalid at every fork.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":             sender,
					"to":               common.Address{0x01},
					"maxFeePerBlobGas": (*hexutil.Big)(big.NewInt(1)),
				}
				block := hexutil.Uint64(t.chain.BlockAtTime(*t.chain.Config().CancunTime).NumberU64() - 1)
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_estimateGas", msg, block); err == nil {
					return fmt.Errorf("expected error for maxFeePerBlobGas without blob hashes")
				}
				return nil
			},
		},
		{
			Name:  "estimate-blob-fee-without-hashes",
			About: "estimates a transfer with maxFeePerBlobGas and no blob hashes. The request is invalid at every fork.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":             sender,
					"to":               common.Address{0x01},
					"maxFeePerBlobGas": (*hexutil.Big)(big.NewInt(1)),
				}
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_estimateGas", msg, "latest"); err == nil {
					return fmt.Errorf("expected error for maxFeePerBlobGas without blob hashes")
				}
				return nil
			},
		},
		{
			Name:  "estimate-empty-blob-hashes",
			About: "estimates a transfer with an empty blobVersionedHashes list and no maxFeePerBlobGas. The request is invalid at every fork.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":                sender,
					"to":                  common.Address{0x01},
					"blobVersionedHashes": []common.Hash{},
				}
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_estimateGas", msg, "latest"); err == nil {
					return fmt.Errorf("expected error for empty blobVersionedHashes")
				}
				return nil
			},
		},
		{
			Name:  "estimate-type-blob-before-cancun",
			About: "estimates a transfer with type 0x3 and no blob fields on a block before Cancun. The client ignores type.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from": sender,
					"to":   common.Address{0x01},
					"type": hexutil.Uint64(types.BlobTxType),
				}
				block := hexutil.Uint64(t.chain.BlockAtTime(*t.chain.Config().CancunTime).NumberU64() - 1)
				var result hexutil.Uint64
				return t.rpc.CallContext(ctx, &result, "eth_estimateGas", msg, block)
			},
		},
		{
			Name:  "estimate-osaka-gas-cap-at-cap",
			About: "estimates a contract creation on an Osaka block that needs a gas limit of exactly 2^24, the EIP-7825 cap, and uses gas close to it. The estimate is 2^24.",
			Run: func(ctx context.Context, t *T) error {
				return estimateOsakaGasCap(ctx, t, nil, osakaGasCapInitcode(params.MaxTxGas, 0, 10000))
			},
		},
		{
			Name:  "estimate-osaka-gas-cap-at-cap-refund",
			About: "estimates a contract creation on an Osaka block that needs a gas limit of exactly 2^24 and gets a storage refund. The refund lowers the gas used, so an estimator can bisect above 2^24, but the estimate is 2^24.",
			Run: func(ctx context.Context, t *T) error {
				return estimateOsakaGasCap(ctx, t, nil, osakaGasCapInitcode(params.MaxTxGas, 13, 2000))
			},
		},
		{
			Name:  "estimate-osaka-gas-cap-request-above-cap",
			About: "estimates a contract creation on an Osaka block with gas 2^25 in the request. The request is valid, the client uses 2^24 in its place, and the estimate is 2^24.",
			Run: func(ctx context.Context, t *T) error {
				gas := hexutil.Uint64(2 * params.MaxTxGas)
				return estimateOsakaGasCap(ctx, t, &gas, osakaGasCapInitcode(params.MaxTxGas, 0, 10000))
			},
		},
		{
			Name:  "estimate-osaka-gas-cap-above-cap",
			About: "estimates a contract creation on an Osaka block that needs a gas limit of 2^24 + 1, above the EIP-7825 cap. The creation reverts at 2^24, so the client returns the revert error.",
			Run: func(ctx context.Context, t *T) error {
				block, err := osakaGasCapBlock(t)
				if err != nil {
					return err
				}
				msg := map[string]any{
					"from":  common.Address{0xaa},
					"input": hexutil.Bytes(osakaGasCapInitcode(params.MaxTxGas+1, 0, 10000)),
				}
				var result any
				err = t.rpc.CallContext(ctx, &result, "eth_estimateGas", msg, block)
				var rpcErr rpc.Error
				if !errors.As(err, &rpcErr) || rpcErr.ErrorCode() != 3 {
					return fmt.Errorf("expected revert error 3, got %v", err)
				}
				return nil
			},
		},
	},
}

// osakaGasCapBlock returns the last block before Amsterdam, where EIP-7825 is
// active and EIP-8037 is not. Its gas limit must be above the cap, or the
// cap would not decide the result.
func osakaGasCapBlock(t *T) (hexutil.Uint64, error) {
	block := lastBlockBeforeAmsterdam(t.chain)
	if block.GasLimit() <= params.MaxTxGas {
		return 0, fmt.Errorf("block gas limit %d is not above the EIP-7825 cap", block.GasLimit())
	}
	return hexutil.Uint64(block.NumberU64()), nil
}

func estimateOsakaGasCap(ctx context.Context, t *T, gas *hexutil.Uint64, initcode []byte) error {
	block, err := osakaGasCapBlock(t)
	if err != nil {
		return err
	}
	msg := map[string]any{
		"from":  common.Address{0xaa},
		"input": hexutil.Bytes(initcode),
	}
	if gas != nil {
		msg["gas"] = *gas
	}
	var got hexutil.Uint64
	if err := t.rpc.CallContext(ctx, &got, "eth_estimateGas", msg, block); err != nil {
		return err
	}
	if uint64(got) != params.MaxTxGas {
		return fmt.Errorf("unexpected estimate (got: %d, want: %d)", got, params.MaxTxGas)
	}
	return nil
}

// osakaGasCapInitcode returns initcode that reverts unless the transaction gas
// limit is at least minGasLimit. It then sets and clears refundSlots storage
// slots, which earns a refund of 19900 gas each, and burns gas until remaining
// is left. The gas used is then close to the gas limit, so an estimator's
// optimistic guess, (gasUsed + refund + 2300) * 64/63, is above the EIP-7825 cap.
func osakaGasCapInitcode(minGasLimit uint64, refundSlots int, remaining uint16) []byte {
	code := func(threshold uint32) []byte {
		c := []byte{
			byte(vm.GAS),
			byte(vm.PUSH4), byte(threshold >> 24), byte(threshold >> 16), byte(threshold >> 8), byte(threshold),
			byte(vm.GT),
			byte(vm.PUSH1), 0, // revert offset, set below
			byte(vm.JUMPI),
		}
		for i := range refundSlots {
			c = append(c,
				byte(vm.PUSH1), 1, byte(vm.PUSH1), byte(i), byte(vm.SSTORE),
				byte(vm.PUSH0), byte(vm.PUSH1), byte(i), byte(vm.SSTORE),
			)
		}
		loop := byte(len(c))
		c = append(c,
			byte(vm.JUMPDEST),
			byte(vm.PUSH2), byte(remaining>>8), byte(remaining),
			byte(vm.GAS),
			byte(vm.GT),
			byte(vm.PUSH1), loop,
			byte(vm.JUMPI),
			byte(vm.STOP),
		)
		c[8] = byte(len(c))
		return append(c,
			byte(vm.JUMPDEST),
			byte(vm.PUSH1), 0x20,
			byte(vm.PUSH0),
			byte(vm.REVERT),
		)
	}
	// GAS returns the gas limit minus the intrinsic gas and its own cost of 2.
	// The threshold is part of the calldata, so repeat until it is stable.
	var threshold uint32
	for range 3 {
		c := code(threshold)
		intrinsic := params.TxGasContractCreation + params.InitCodeWordGas*uint64((len(c)+31)/32)
		for _, b := range c {
			if b == 0 {
				intrinsic += params.TxDataZeroGas
			} else {
				intrinsic += params.TxDataNonZeroGasEIP2028
			}
		}
		threshold = uint32(minGasLimit - intrinsic - 2)
	}
	return code(threshold)
}

// EthEstimateGas stores a list of all tests against the method.
var EthCreateAccessList = MethodTests{
	"eth_createAccessList",
	[]Test{
		{
			Name:  "create-al-value-transfer",
			About: "estimates a simple transfer",
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(0)
				msg := map[string]any{
					"from":  sender,
					"to":    common.Address{0x01},
					"value": hexutil.Uint64(10),
					"nonce": hexutil.Uint64(nonce),
				}
				result := make(map[string]any)
				err := t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, "latest")
				if err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "create-al-blockhash",
			About: "creates an access list for a simple transfer at a specific block hash",
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(0)
				msg := map[string]any{
					"from":  sender,
					"to":    common.Address{0x01},
					"value": hexutil.Uint64(10),
					"nonce": hexutil.Uint64(nonce),
				}
				result := make(map[string]any)
				return t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, t.chain.Head().Hash())
			},
		},
		{
			Name: "create-al-unfunded-sender",
			About: `Creates an access list for a zero-value transfer from an unfunded sender with all gas fee
fields omitted. The client selects implementation-defined fee defaults for simulation, and the
request must not fail merely because the sender cannot afford those defaults.`,
			Run: func(ctx context.Context, t *T) error {
				msg := map[string]any{
					"from": common.Address{0xaa},
					"to":   common.Address{0xbb},
				}
				var result struct {
					AccessList types.AccessList `json:"accessList"`
					GasUsed    hexutil.Uint64   `json:"gasUsed"`
				}
				if err := t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, "latest"); err != nil {
					return err
				}
				if len(result.AccessList) != 0 {
					return fmt.Errorf("expected empty access list, got %d entries", len(result.AccessList))
				}
				// post-Amsterdam (EIP-2780), a zero-value transfer costs 15000
				if result.GasUsed != 15000 {
					return fmt.Errorf("unexpected gasUsed (got %d want 15000)", uint64(result.GasUsed))
				}
				return nil
			},
		},
		{
			Name:  "create-al-contract",
			About: "creates an access list for a contract invocation that accesses storage",
			Run: func(ctx context.Context, t *T) error {
				gasprice := t.chain.Head().BaseFee()
				sender, nonce := t.chain.GetSender(0)
				msg := map[string]any{
					"from":     sender,
					"to":       emitContract,
					"nonce":    hexutil.Uint64(nonce),
					"gas":      hexutil.Uint64(200000),
					"gasPrice": (*hexutil.Big)(gasprice),
					"input":    "0x010203040506",
				}
				var result struct {
					AccessList types.AccessList
					Error      string
				}
				err := t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, "latest")
				if err != nil {
					return err
				}
				if result.Error != "" {
					return fmt.Errorf("unexpected error: %s", result.Error)
				}
				if len(result.AccessList) == 0 {
					return fmt.Errorf("empty access list")
				}
				if result.AccessList[0].Address != emitContract {
					return fmt.Errorf("wrong address in access list entry")
				}
				if len(result.AccessList[0].StorageKeys) == 0 {
					return fmt.Errorf("no storage keys in access list entry")
				}
				return nil
			},
		},
		{
			Name: "create-al-contract-eip1559",
			About: `Creates an access list for a contract invocation that accesses storage.
This invocation uses EIP-1559 fields to specify the gas price.`,
			Run: func(ctx context.Context, t *T) error {
				gasprice := t.chain.Head().BaseFee()
				sender, nonce := t.chain.GetSender(0)
				msg := map[string]any{
					"from":                 sender,
					"to":                   emitContract,
					"nonce":                hexutil.Uint64(nonce),
					"gas":                  hexutil.Uint64(200000),
					"maxFeePerGas":         (*hexutil.Big)(gasprice),
					"maxPriorityFeePerGas": (*hexutil.Big)(big.NewInt(3)),
					"input":                "0x010203040506",
				}
				var result struct {
					AccessList types.AccessList
					Error      string
				}
				err := t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, "latest")
				if err != nil {
					return err
				}
				if result.Error != "" {
					return fmt.Errorf("unexpected error: %s", result.Error)
				}
				if len(result.AccessList) == 0 {
					return fmt.Errorf("empty access list")
				}
				if result.AccessList[0].Address != emitContract {
					return fmt.Errorf("wrong address in access list entry")
				}
				if len(result.AccessList[0].StorageKeys) == 0 {
					return fmt.Errorf("no storage keys in access list entry")
				}
				return nil
			},
		},
		{
			Name: "create-al-abi-revert",
			About: `Creates an access list for a contract invocation that reverts.
The server should return the accessed slots regardless of failure, and should report the failure
in the "error" field.`,
			SpecOnly: true,
			Run: func(ctx context.Context, t *T) error {
				msg := map[string]any{
					"to":    t.chain.txinfo.CallRevertContract.Addr,
					"gas":   hexutil.Uint64(100000),
					"input": "0x01", // triggers error(string) revert
				}
				var result struct {
					AccessList types.AccessList
					Error      string
				}
				err := t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, "latest")
				if err != nil {
					return fmt.Errorf("reverting call returned JSON-RPC error")
				}
				if len(result.AccessList) == 0 {
					return fmt.Errorf("empty access list")
				}
				if len(result.Error) == 0 {
					return fmt.Errorf("EVM revert error not signaled in response")
				}
				return nil
			},
		},
		calldataAccessListTest(
			"create-al-calldata-before-prague",
			"at the last block before Prague. gasUsed is the EIP-2028 intrinsic gas.",
			func(c *Chain) *types.Block {
				return c.GetBlock(int(c.BlockAtTime(*c.Config().PragueTime).NumberU64()) - 1)
			},
			params.TxGas+1000*params.TxDataNonZeroGasEIP2028,
		),
		calldataAccessListTest(
			"create-al-calldata-prague",
			"at the Prague fork block. gasUsed is the EIP-7623 calldata floor, which is above the EIP-2028 intrinsic gas.",
			func(c *Chain) *types.Block { return c.BlockAtTime(*c.Config().PragueTime) },
			params.TxGas+1000*params.TxTokenPerNonZeroByte*params.TxCostFloorPerToken,
		),
		{
			Name:  "create-al-fork-inactive",
			About: "creates an access list for a transfer on a block before Berlin. The request is invalid because EIP-2930 is not active.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from": sender,
					"to":   common.Address{0x01},
				}
				block := hexutil.Uint64(t.chain.Config().BerlinBlock.Uint64() - 1)
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, block); err == nil {
					return fmt.Errorf("expected error for access list before Berlin")
				}
				return nil
			},
		},
		{
			Name:  "create-al-fork-inactive-fee-fields",
			About: "creates an access list with maxFeePerGas and maxPriorityFeePerGas on a block before London. The request is invalid because EIP-1559 is not active.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":                 sender,
					"to":                   common.Address{0x01},
					"maxFeePerGas":         (*hexutil.Big)(big.NewInt(2 * params.GWei)),
					"maxPriorityFeePerGas": (*hexutil.Big)(big.NewInt(params.GWei)),
				}
				block := hexutil.Uint64(t.chain.Config().LondonBlock.Uint64() - 1)
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, block); err == nil {
					return fmt.Errorf("expected error for EIP-1559 fee fields before London")
				}
				return nil
			},
		},
		{
			Name:  "create-al-blob-fee-without-hashes-before-cancun",
			About: "creates an access list with maxFeePerBlobGas and no blob hashes on a block before Cancun. The request is invalid at every fork.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":             sender,
					"to":               common.Address{0x01},
					"maxFeePerBlobGas": (*hexutil.Big)(big.NewInt(1)),
				}
				block := hexutil.Uint64(t.chain.BlockAtTime(*t.chain.Config().CancunTime).NumberU64() - 1)
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, block); err == nil {
					return fmt.Errorf("expected error for maxFeePerBlobGas without blob hashes")
				}
				return nil
			},
		},
		{
			Name:  "create-al-blob-fee-without-hashes",
			About: "creates an access list with maxFeePerBlobGas and no blob hashes. The request is invalid at every fork.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":             sender,
					"to":               common.Address{0x01},
					"maxFeePerBlobGas": (*hexutil.Big)(big.NewInt(1)),
				}
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, "latest"); err == nil {
					return fmt.Errorf("expected error for maxFeePerBlobGas without blob hashes")
				}
				return nil
			},
		},
		{
			Name:  "create-al-empty-blob-hashes",
			About: "creates an access list with an empty blobVersionedHashes list and no maxFeePerBlobGas. The request is invalid at every fork.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from":                sender,
					"to":                  common.Address{0x01},
					"blobVersionedHashes": []common.Hash{},
				}
				var result any
				if err := t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, "latest"); err == nil {
					return fmt.Errorf("expected error for empty blobVersionedHashes")
				}
				return nil
			},
		},
		{
			Name:  "create-al-type-set-code-before-prague",
			About: "creates an access list for a transfer with type 0x4 and no authorization list on a block before Prague. The client ignores type.",
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(0)
				msg := map[string]any{
					"from": sender,
					"to":   common.Address{0x01},
					"type": hexutil.Uint64(types.SetCodeTxType),
				}
				block := hexutil.Uint64(t.chain.BlockAtTime(*t.chain.Config().PragueTime).NumberU64() - 1)
				var result any
				return t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, block)
			},
		},
	},
}

func calldataAccessListTest(name, about string, block func(*Chain) *types.Block, wantGas uint64) Test {
	return Test{
		Name:  name,
		About: "Creates an access list for a call with 1000 nonzero calldata bytes to an account without code, " + about,
		Run: func(ctx context.Context, t *T) error {
			sender, _ := t.chain.GetSender(0)
			msg := map[string]any{
				"from":  sender,
				"to":    common.Address{0xee},
				"input": hexutil.Bytes(bytes.Repeat([]byte{0xff}, 1000)),
			}
			var result struct {
				AccessList types.AccessList `json:"accessList"`
				GasUsed    hexutil.Uint64   `json:"gasUsed"`
			}
			if err := t.rpc.CallContext(ctx, &result, "eth_createAccessList", msg, hexutil.Uint64(block(t.chain).NumberU64())); err != nil {
				return err
			}
			if len(result.AccessList) != 0 {
				return fmt.Errorf("unexpected access list %v", result.AccessList)
			}
			if uint64(result.GasUsed) != wantGas {
				return fmt.Errorf("unexpected gasUsed %d, want %d", result.GasUsed, wantGas)
			}
			return nil
		},
	}
}

// EthGetBlockTransactionCountByNumber stores a list of all tests against the method.
var EthGetBlockTransactionCountByNumber = MethodTests{
	"eth_getBlockTransactionCountByNumber",
	[]Test{
		{
			Name:  "get-genesis",
			About: "gets tx count in block 0",
			Run: func(ctx context.Context, t *T) error {
				var got hexutil.Uint
				err := t.rpc.CallContext(ctx, &got, "eth_getBlockTransactionCountByNumber", hexutil.Uint(0))
				if err != nil {
					return err
				}
				if int(got) != 0 {
					return fmt.Errorf("tx counts don't match (got: %d, want: %d)", int(got), 0)
				}
				return nil
			},
		},
		{
			Name:  "get-block-n",
			About: "gets tx count in a non-empty block",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.BlockWithTransactions("", nil)
				var got hexutil.Uint
				err := t.rpc.CallContext(ctx, &got, "eth_getBlockTransactionCountByNumber", hexutil.Uint64(block.NumberU64()))
				if err != nil {
					return err
				}
				want := len(block.Transactions())
				if int(got) != want {
					return fmt.Errorf("tx counts don't match (got: %d, want: %d)", int(got), want)
				}
				return nil
			},
		},
	},
}

// EthGetBlockTransactionCountByHash stores a list of all tests against the method.
var EthGetBlockTransactionCountByHash = MethodTests{
	"eth_getBlockTransactionCountByHash",
	[]Test{
		{
			Name:  "get-genesis",
			About: "gets tx count in block 0",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.GetBlock(0)
				var got hexutil.Uint
				err := t.rpc.CallContext(ctx, &got, "eth_getBlockTransactionCountByHash", block.Hash())
				if err != nil {
					return err
				}
				if int(got) != 0 {
					return fmt.Errorf("tx counts don't match (got: %d, want: %d)", int(got), 0)
				}
				return nil
			},
		},
		{
			Name:  "get-block-n",
			About: "gets tx count in a non-empty block",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.BlockWithTransactions("any", nil)
				var got hexutil.Uint
				err := t.rpc.CallContext(ctx, &got, "eth_getBlockTransactionCountByHash", block.Hash())
				if err != nil {
					return err
				}
				want := len(block.Transactions())
				if int(got) != want {
					return fmt.Errorf("tx counts don't match (got: %d, want: %d)", int(got), want)
				}
				return nil
			},
		},
	},
}

// EthGetTransactionByBlockHashAndIndex stores a list of all tests against the method.
var EthGetTransactionByBlockHashAndIndex = MethodTests{
	"eth_getTransactionByBlockNumberAndIndex",
	[]Test{
		{
			Name:  "get-block-n",
			About: "gets tx 0 in a non-empty block",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.BlockWithTransactions("", nil)
				var got types.Transaction
				err := t.rpc.CallContext(ctx, &got, "eth_getTransactionByBlockNumberAndIndex", hexutil.Uint64(block.NumberU64()), hexutil.Uint(0))
				if err != nil {
					return err
				}
				want := block.Transactions()[0]
				if got.Hash() != want.Hash() {
					return fmt.Errorf("tx don't match (got: %d, want: %d)", got.Hash(), want.Hash())
				}
				return nil
			},
		},
	},
}

// EthGetTransactionByBlockNumberAndIndex stores a list of all tests against the method.
var EthGetTransactionByBlockNumberAndIndex = MethodTests{
	"eth_getTransactionByBlockHashAndIndex",
	[]Test{
		{
			Name:  "get-block-n",
			About: "gets tx 0 in a non-empty block",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.BlockWithTransactions("", nil)
				var got types.Transaction
				err := t.rpc.CallContext(ctx, &got, "eth_getTransactionByBlockHashAndIndex", block.Hash(), hexutil.Uint(0))
				if err != nil {
					return err
				}
				want := block.Transactions()[0]
				if got.Hash() != want.Hash() {
					return fmt.Errorf("tx don't match (got: %d, want: %d)", got.Hash(), want.Hash())
				}
				return nil
			},
		},
	},
}

// EthGetTransactionCount stores a list of all tests against the method.
var EthGetTransactionCount = MethodTests{
	"eth_getTransactionCount",
	[]Test{
		{
			Name:  "get-nonce",
			About: "gets nonce for a known account",
			Run: func(ctx context.Context, t *T) error {
				addr := findAccountWithNonce(t.chain)
				got, err := t.eth.NonceAt(ctx, addr, nil)
				if err != nil {
					return err
				}
				want := t.chain.state[addr].Nonce
				if got != want {
					return fmt.Errorf("unexpected nonce (got: %d, want: %d)", got, want)
				}
				if want == 0 {
					return fmt.Errorf("nonce for account %v is zero", addr)
				}
				return nil
			},
		},
		{
			Name: "get-nonce-eip7702-account",
			About: `Retrieves the nonce for an account that has an EIP-7702 code delegation applied.
For such accounts, the nonce stored in state does not match the 'transaction count'.`,
			Run: func(ctx context.Context, t *T) error {
				addr := t.chain.txinfo.EIP7702.Account
				got, err := t.eth.NonceAt(ctx, addr, nil)
				if err != nil {
					return err
				}
				want := t.chain.state[addr].Nonce
				if got != want {
					return fmt.Errorf("unexpected nonce (got: %d, want: %d)", got, want)
				}
				if want == 0 {
					return fmt.Errorf("nonce for account %v is zero", addr)
				}
				return nil
			},
		},
		{
			Name:  "get-nonce-unknown-account",
			About: "gets nonce for a non-existent account",
			Run: func(ctx context.Context, t *T) error {
				got, err := t.eth.NonceAt(ctx, nonAccount, nil)
				if err != nil {
					return err
				}
				want := t.chain.state[nonAccount].Nonce
				if got != want {
					return fmt.Errorf("unexpected nonce (got: %d, want: %d)", got, want)
				}
				if want != 0 {
					return fmt.Errorf("nonce for account %v is non-zero", nonAccount)
				}
				return nil
			},
		},
		{
			Name:  "get-nonce-default-block",
			About: "gets nonce for a known account with the block parameter omitted, which defaults to latest",
			Run: func(ctx context.Context, t *T) error {
				addr := findAccountWithNonce(t.chain)
				var got hexutil.Uint64
				if err := t.rpc.CallContext(ctx, &got, "eth_getTransactionCount", addr); err != nil {
					return err
				}
				want := t.chain.state[addr].Nonce
				if uint64(got) != want {
					return fmt.Errorf("unexpected nonce (got: %d, want: %d)", uint64(got), want)
				}
				if want == 0 {
					return fmt.Errorf("nonce for account %v is zero", addr)
				}
				return nil
			},
		},
	},
}

func findAccountWithNonce(c *Chain) common.Address {
	accounts := maps.Keys(c.state)
	slices.SortFunc(accounts, common.Address.Cmp)
	for _, acc := range accounts {
		if c.state[acc].Nonce > 0 {
			return acc
		}
	}
	panic("no account with non-zero nonce found in state")
}

func matchLegacyValueTransfer(i int, tx *types.Transaction) bool {
	return tx.Type() == types.LegacyTxType && tx.To() != nil && len(tx.Data()) == 0 && tx.Value().Sign() > 0
}

func matchLegacyCreate(i int, tx *types.Transaction) bool {
	return tx.Type() == types.LegacyTxType && tx.To() == nil
}

func matchLegacyTxWithInput(i int, tx *types.Transaction) bool {
	return tx.Type() == types.LegacyTxType && len(tx.Data()) > 0
}

// EthGetTransactionByHash stores a list of all tests against the method.
var EthGetTransactionByHash = MethodTests{
	"eth_getTransactionByHash",
	[]Test{
		{
			Name:  "get-legacy-tx",
			About: "gets a legacy transaction",
			Run: func(ctx context.Context, t *T) error {
				want := t.chain.FindTransaction("legacy tx", matchLegacyValueTransfer)
				got, _, err := t.eth.TransactionByHash(ctx, want.Hash())
				if err != nil {
					return err
				}
				if got.Hash() != want.Hash() {
					return fmt.Errorf("tx mismatch (got: %s, want: %s)", got.Hash(), want.Hash())
				}
				return nil
			},
		},
		{
			Name:  "get-legacy-create",
			About: "gets a legacy contract create transaction",
			Run: func(ctx context.Context, t *T) error {
				want := t.chain.FindTransaction("legacy create", matchLegacyCreate)
				got, _, err := t.eth.TransactionByHash(ctx, want.Hash())
				if err != nil {
					return err
				}
				if got.Hash() != want.Hash() {
					return fmt.Errorf("tx mismatch (got: %s, want: %s)", got.Hash(), want.Hash())
				}
				return nil
			},
		},
		{
			Name:  "get-legacy-input",
			About: "gets a legacy transaction with input data",
			Run: func(ctx context.Context, t *T) error {
				want := t.chain.FindTransaction("legacy tx w/ input", matchLegacyTxWithInput)
				got, _, err := t.eth.TransactionByHash(ctx, want.Hash())
				if err != nil {
					return err
				}
				if got.Hash() != want.Hash() {
					return fmt.Errorf("tx mismatch (got: %s, want: %s)", got.Hash(), want.Hash())
				}
				return nil
			},
		},
		{
			Name:  "get-dynamic-fee",
			About: "gets a dynamic fee transaction",
			Run: func(ctx context.Context, t *T) error {
				want := t.chain.FindTransaction("dynamic fee tx", func(i int, tx *types.Transaction) bool {
					return tx.Type() == types.DynamicFeeTxType
				})
				got, _, err := t.eth.TransactionByHash(ctx, want.Hash())
				if err != nil {
					return err
				}
				if got.Hash() != want.Hash() {
					return fmt.Errorf("tx mismatch (got: %s, want: %s)", got.Hash(), want.Hash())
				}
				return nil
			},
		},
		{
			Name:  "get-access-list",
			About: "gets an access list transaction",
			Run: func(ctx context.Context, t *T) error {
				want := t.chain.FindTransaction("access list tx", func(i int, tx *types.Transaction) bool {
					return tx.Type() == types.AccessListTxType
				})
				got, _, err := t.eth.TransactionByHash(ctx, want.Hash())
				if err != nil {
					return err
				}
				if got.Hash() != want.Hash() {
					return fmt.Errorf("tx mismatch (got: %s, want: %s)", got.Hash(), want.Hash())
				}
				return nil
			},
		},
		{
			Name:  "get-blob-tx",
			About: "gets a blob transaction",
			Run: func(ctx context.Context, t *T) error {
				tx := t.chain.FindTransaction("blob tx", func(i int, tx *types.Transaction) bool {
					return tx.Type() == types.BlobTxType
				})
				got, _, err := t.eth.TransactionByHash(ctx, tx.Hash())
				if err != nil {
					return err
				}
				if got.Hash() != tx.Hash() {
					return fmt.Errorf("tx mismatch (got: %s, want: %s)", got.Hash(), tx.Hash())
				}
				return nil
			},
		},
		{
			Name:  "get-setcode-tx",
			About: "retrieves an EIP-7702 transaction",
			Run: func(ctx context.Context, t *T) error {
				txhash := t.chain.txinfo.EIP7702.AuthorizeTx
				got, _, err := t.eth.TransactionByHash(ctx, txhash)
				if err != nil {
					return err
				}
				if got.Type() != types.SetCodeTxType {
					return fmt.Errorf("transaction is not of type %v", types.SetCodeTxType)
				}
				return nil
			},
		},
		{
			Name:  "get-empty-tx",
			About: "requests the zero transaction hash",
			Run: func(ctx context.Context, t *T) error {
				_, _, err := t.eth.TransactionByHash(ctx, common.Hash{})
				if !errors.Is(err, ethereum.NotFound) {
					return errors.New("expected not found error")
				}
				return nil
			},
		},
		{
			Name:  "get-notfound-tx",
			About: "gets a non-existent transaction",
			Run: func(ctx context.Context, t *T) error {
				_, _, err := t.eth.TransactionByHash(ctx, common.HexToHash("deadbeef"))
				if !errors.Is(err, ethereum.NotFound) {
					return errors.New("expected not found error")
				}
				return nil
			},
		},
	},
}

// EthGetTransactionReceipt stores a list of all tests against the method.
var EthGetTransactionReceipt = MethodTests{
	"eth_getTransactionReceipt",
	[]Test{
		{
			Name:  "get-legacy-receipt",
			About: "gets the receipt for a legacy value transfer tx",
			Run: func(ctx context.Context, t *T) error {
				tx := t.chain.FindTransaction("legacy tx", matchLegacyValueTransfer)
				receipt, err := t.eth.TransactionReceipt(ctx, tx.Hash())
				if err != nil {
					return err
				}
				if receipt.TxHash != tx.Hash() {
					return fmt.Errorf("wrong receipt returned")
				}
				return nil
			},
		},
		{
			Name:  "get-legacy-contract",
			About: "gets a legacy contract create transaction",
			Run: func(ctx context.Context, t *T) error {
				tx := t.chain.FindTransaction("legacy create", matchLegacyCreate)
				receipt, err := t.eth.TransactionReceipt(ctx, tx.Hash())
				if err != nil {
					return err
				}
				if receipt.TxHash != tx.Hash() {
					return fmt.Errorf("wrong receipt returned")
				}
				if receipt.ContractAddress == (common.Address{}) {
					return fmt.Errorf("missing created address in receipt")
				}
				return nil
			},
		},
		{
			Name:  "get-legacy-input",
			About: "gets a legacy transaction with input data",
			Run: func(ctx context.Context, t *T) error {
				tx := t.chain.FindTransaction("legacy tx w/ input", matchLegacyTxWithInput)
				receipt, err := t.eth.TransactionReceipt(ctx, tx.Hash())
				if err != nil {
					return err
				}
				if receipt.TxHash != tx.Hash() {
					return fmt.Errorf("wrong receipt returned")
				}
				return nil
			},
		},
		{
			Name:  "get-dynamic-fee",
			About: "gets a dynamic fee transaction",
			Run: func(ctx context.Context, t *T) error {
				tx := t.chain.FindTransaction("dynamic fee tx", func(i int, tx *types.Transaction) bool {
					return tx.Type() == types.DynamicFeeTxType
				})
				receipt, err := t.eth.TransactionReceipt(ctx, tx.Hash())
				if err != nil {
					return err
				}
				if receipt.TxHash != tx.Hash() {
					return fmt.Errorf("wrong receipt returned")
				}
				if receipt.Type != types.DynamicFeeTxType {
					return fmt.Errorf("wrong tx type in receipt")
				}
				return nil
			},
		},
		{
			Name:  "get-access-list",
			About: "gets an access list transaction",
			Run: func(ctx context.Context, t *T) error {
				tx := t.chain.FindTransaction("access list tx", func(i int, tx *types.Transaction) bool {
					return tx.Type() == types.AccessListTxType
				})
				receipt, err := t.eth.TransactionReceipt(ctx, tx.Hash())
				if err != nil {
					return err
				}
				if receipt.TxHash != tx.Hash() {
					return fmt.Errorf("wrong receipt returned")
				}
				if receipt.Type != types.AccessListTxType {
					return fmt.Errorf("wrong tx type in receipt")
				}
				return nil
			},
		},
		{
			Name:  "get-blob-tx",
			About: "gets a blob transaction",
			Run: func(ctx context.Context, t *T) error {
				tx := t.chain.FindTransaction("blob tx", func(i int, tx *types.Transaction) bool {
					return tx.Type() == types.BlobTxType
				})
				receipt, err := t.eth.TransactionReceipt(ctx, tx.Hash())
				if err != nil {
					return err
				}
				if receipt.TxHash != tx.Hash() {
					return fmt.Errorf("wrong receipt returned")
				}
				if receipt.Type != types.BlobTxType {
					return fmt.Errorf("wrong tx type in receipt")
				}
				return nil
			},
		},
		{
			Name:  "get-setcode-tx",
			About: "gets the receipt for a EIP-7702 setcode transaction",
			Run: func(ctx context.Context, t *T) error {
				txhash := t.chain.txinfo.EIP7702.AuthorizeTx
				receipt, err := t.eth.TransactionReceipt(ctx, txhash)
				if err != nil {
					return err
				}
				if receipt.TxHash != txhash {
					return fmt.Errorf("wrong receipt returned")
				}
				if receipt.Type != types.SetCodeTxType {
					return fmt.Errorf("wrong tx type in receipt")
				}
				return nil
			},
		},
		{
			Name:  "get-empty-tx",
			About: "requests the receipt for the zero tx hash",
			Run: func(ctx context.Context, t *T) error {
				_, err := t.eth.TransactionReceipt(ctx, common.Hash{})
				if !errors.Is(err, ethereum.NotFound) {
					return errors.New("expected not found error")
				}
				return nil
			},
		},
		{
			Name:  "get-notfound-tx",
			About: "requests the receipt for a non-existent tx hash",
			Run: func(ctx context.Context, t *T) error {
				_, err := t.eth.TransactionReceipt(ctx, common.HexToHash("deadbeef"))
				if !errors.Is(err, ethereum.NotFound) {
					return errors.New("expected not found error")
				}
				return nil
			},
		},
	},
}

var EthGetBlockReceipts = MethodTests{
	"eth_getBlockReceipts",
	[]Test{
		{
			Name:  "get-block-receipts-0",
			About: "gets receipts for block 0",
			Run: func(ctx context.Context, t *T) error {
				var receipts []*types.Receipt
				if err := t.rpc.CallContext(ctx, &receipts, "eth_getBlockReceipts", hexutil.Uint64(0)); err != nil {
					return err
				}
				// Unfortunately, receipts cannot be checked for correctness.
				return nil
			},
		},
		{
			Name:  "get-block-receipts-n",
			About: "gets receipts non-zero block",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.BlockWithTransactions("", nil)
				var receipts []*types.Receipt
				if err := t.rpc.CallContext(ctx, &receipts, "eth_getBlockReceipts", hexutil.Uint64(block.NumberU64())); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "get-block-receipts-future",
			About: "gets receipts of future block",
			Run: func(ctx context.Context, t *T) error {
				var (
					receipts []*types.Receipt
					future   = t.chain.Head().NumberU64() + 1
				)
				if err := t.rpc.CallContext(ctx, &receipts, "eth_getBlockReceipts", hexutil.Uint64(future)); err != nil {
					return err
				}
				if len(receipts) != 0 {
					return fmt.Errorf("expected not found, got: %d receipts)", len(receipts))
				}
				return nil
			},
		},
		{
			Name:  "get-block-receipts-earliest",
			About: "gets receipts for block earliest",
			Run: func(ctx context.Context, t *T) error {
				var receipts []*types.Receipt
				if err := t.rpc.CallContext(ctx, &receipts, "eth_getBlockReceipts", "earliest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "get-block-receipts-latest",
			About: "gets receipts for block latest",
			Run: func(ctx context.Context, t *T) error {
				var receipts []*types.Receipt
				if err := t.rpc.CallContext(ctx, &receipts, "eth_getBlockReceipts", "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "get-block-receipts-empty",
			About: "gets receipts for empty block hash",
			Run: func(ctx context.Context, t *T) error {
				var receipts []*types.Receipt
				if err := t.rpc.CallContext(ctx, &receipts, "eth_getBlockReceipts", common.Hash{}); err != nil {
					return err
				}
				if len(receipts) != 0 {
					return fmt.Errorf("expected not found, got: %d receipts)", len(receipts))
				}
				return nil
			},
		},
		{
			Name:  "get-block-receipts-not-found",
			About: "gets receipts for notfound hash",
			Run: func(ctx context.Context, t *T) error {
				var receipts []*types.Receipt
				if err := t.rpc.CallContext(ctx, &receipts, "eth_getBlockReceipts", common.HexToHash("deadbeef")); err != nil {
					return err
				}
				if len(receipts) != 0 {
					return fmt.Errorf("expected not found, got: %d receipts)", len(receipts))
				}
				return nil
			},
		},
		{
			Name:  "get-block-receipts-by-hash",
			About: "gets receipts for normal block hash",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.BlockWithTransactions("", nil)
				var receipts []*types.Receipt
				if err := t.rpc.CallContext(ctx, &receipts, "eth_getBlockReceipts", block.Hash()); err != nil {
					return err
				}
				return nil
			},
		},
	},
}

// expectRejection checks that the client rejected a transaction for the given reason.
// Tests with ExpectErrorCode need this because the fixture doesn't contain the code
// returned by the client.
func expectRejection(err, reason error) error {
	if err == nil {
		return fmt.Errorf("transaction was accepted, expected error: %v", reason)
	}
	if !strings.Contains(err.Error(), reason.Error()) {
		return fmt.Errorf("wrong error: %v, expected: %v", err, reason)
	}
	return nil
}

// EthSendRawTransaction stores a list of all tests against the method.
var EthSendRawTransaction = MethodTests{
	"eth_sendRawTransaction",
	[]Test{
		{
			Name:  "send-legacy-transaction",
			About: "sends a raw legacy transaction",
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(0)
				head := t.chain.Head()
				txdata := &types.LegacyTx{
					Nonce:    nonce,
					To:       &common.Address{0xaa},
					Value:    big.NewInt(10),
					Gas:      25000,
					GasPrice: new(big.Int).Add(head.BaseFee(), big.NewInt(1)),
					Data:     common.FromHex("5544"),
				}
				tx := t.chain.MustSignTx(sender, txdata)
				if err := t.eth.SendTransaction(ctx, tx); err != nil {
					return err
				}
				t.chain.IncNonce(sender, 1)
				return nil
			},
		},
		{
			Name:  "send-dynamic-fee-transaction",
			About: "sends a create transaction with dynamic fee",
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(0)
				basefee := t.chain.Head().BaseFee()
				basefee.Add(basefee, big.NewInt(500))
				txdata := &types.DynamicFeeTx{
					Nonce:     nonce,
					To:        nil,
					Gas:       60000,
					Value:     big.NewInt(42),
					GasTipCap: big.NewInt(500),
					GasFeeCap: basefee,
					Data:      common.FromHex("0x3d602d80600a3d3981f3363d3d373d3d3d363d734d11c446473105a02b5c1ab9ebe9b03f33902a295af43d82803e903d91602b57fd5bf3"), // eip1167.minimal.proxy
				}
				tx := t.chain.MustSignTx(sender, txdata)
				if err := t.eth.SendTransaction(ctx, tx); err != nil {
					return err
				}
				t.chain.IncNonce(sender, 1)
				return nil
			},
		},
		{
			Name:  "send-access-list-transaction",
			About: "sends a transaction with access list",
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(0)
				basefee := t.chain.Head().BaseFee()
				basefee.Add(basefee, big.NewInt(500))
				txdata := &types.AccessListTx{
					Nonce:    nonce,
					To:       &emitContract,
					Gas:      90000,
					GasPrice: basefee,
					Data:     common.FromHex("0x010203"),
					AccessList: types.AccessList{
						{Address: emitContract, StorageKeys: []common.Hash{{0}, {1}}},
					},
				}
				tx := t.chain.MustSignTx(sender, txdata)
				if err := t.eth.SendTransaction(ctx, tx); err != nil {
					return err
				}
				t.chain.IncNonce(sender, 1)
				return nil
			},
		},
		{
			Name:  "send-dynamic-fee-access-list-transaction",
			About: "sends a transaction with dynamic fee and access list",
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(0)
				basefee := t.chain.Head().BaseFee()
				basefee.Add(basefee, big.NewInt(500))
				txdata := &types.DynamicFeeTx{
					Nonce:     nonce,
					To:        &emitContract,
					Gas:       80000,
					GasTipCap: big.NewInt(500),
					GasFeeCap: basefee,
					Data:      common.FromHex("0x01020304"),
					AccessList: types.AccessList{
						{Address: emitContract, StorageKeys: []common.Hash{{0}, {1}}},
					},
				}
				tx := t.chain.MustSignTx(sender, txdata)
				if err := t.eth.SendTransaction(ctx, tx); err != nil {
					return err
				}
				t.chain.IncNonce(sender, 1)
				return nil
			},
		},
		// The error tests use senders 5, 6, 7 and 13, which no other test sends from.
		// This way the result doesn't depend on the order in which tests are run.
		{
			// Sender 13 has a non-zero nonce at the chain head.
			Name:            "send-nonce-too-low",
			About:           "sends a transaction with a nonce below the sender's state nonce",
			ExpectErrorCode: 1,
			Run: func(ctx context.Context, t *T) error {
				sender, _ := t.chain.GetSender(13)
				head := t.chain.Head()
				txdata := &types.LegacyTx{
					Nonce:    0,
					To:       &common.Address{0xaa},
					Value:    big.NewInt(10),
					Gas:      25000,
					GasPrice: new(big.Int).Add(head.BaseFee(), big.NewInt(1)),
				}
				tx := t.chain.MustSignTx(sender, txdata)
				err := t.eth.SendTransaction(ctx, tx)
				return expectRejection(err, core.ErrNonceTooLow)
			},
		},
		{
			Name:            "send-intrinsic-gas-too-low",
			About:           "sends a transaction with gas below the intrinsic minimum",
			ExpectErrorCode: 800,
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(5)
				head := t.chain.Head()
				txdata := &types.LegacyTx{
					Nonce:    nonce,
					To:       &common.Address{0xaa},
					Value:    big.NewInt(10),
					Gas:      1,
					GasPrice: new(big.Int).Add(head.BaseFee(), big.NewInt(1)),
				}
				tx := t.chain.MustSignTx(sender, txdata)
				err := t.eth.SendTransaction(ctx, tx)
				return expectRejection(err, core.ErrIntrinsicGas)
			},
		},
		{
			Name:            "send-tx-gas-exceeds-block-limit",
			About:           "sends a transaction with gasLimit exceeding the block gasLimit",
			ExpectErrorCode: 803,
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(5)
				head := t.chain.Head()
				txdata := &types.LegacyTx{
					Nonce:    nonce,
					To:       &common.Address{0xaa},
					Value:    big.NewInt(10),
					Gas:      head.GasLimit() + 1,
					GasPrice: new(big.Int).Add(head.BaseFee(), big.NewInt(1)),
				}
				tx := t.chain.MustSignTx(sender, txdata)
				err := t.eth.SendTransaction(ctx, tx)
				return expectRejection(err, txpool.ErrGasLimit)
			},
		},
		{
			Name:            "send-insufficient-funds",
			About:           "sends a transaction with value exceeding sender balance",
			ExpectErrorCode: 809,
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(5)
				head := t.chain.Head()
				balance := t.chain.Balance(sender)
				txdata := &types.LegacyTx{
					Nonce:    nonce,
					To:       &common.Address{0xaa},
					Value:    new(big.Int).Add(balance, big.NewInt(1)),
					Gas:      25000,
					GasPrice: new(big.Int).Add(head.BaseFee(), big.NewInt(1)),
				}
				tx := t.chain.MustSignTx(sender, txdata)
				err := t.eth.SendTransaction(ctx, tx)
				return expectRejection(err, core.ErrInsufficientFunds)
			},
		},
		{
			Name:            "send-tip-above-fee-cap",
			About:           "sends a transaction with maxPriorityFeePerGas greater than maxFeePerGas",
			ExpectErrorCode: 804,
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(5)
				feeCap := new(big.Int).Add(t.chain.Head().BaseFee(), big.NewInt(500))
				txdata := &types.DynamicFeeTx{
					Nonce:     nonce,
					To:        &common.Address{0xaa},
					Value:     big.NewInt(10),
					Gas:       25000,
					GasTipCap: new(big.Int).Add(feeCap, big.NewInt(1)),
					GasFeeCap: feeCap,
				}
				tx := t.chain.MustSignTx(sender, txdata)
				err := t.eth.SendTransaction(ctx, tx)
				return expectRejection(err, core.ErrTipAboveFeeCap)
			},
		},
		{
			Name:  "send-blob-tx",
			About: "sends a blob transaction",
			Run: func(ctx context.Context, t *T) error {
				var (
					sender, nonce          = t.chain.GetSender(3)
					basefee                = uint256.MustFromBig(t.chain.Head().BaseFee())
					fee                    = uint256.NewInt(500)
					emptyBlob              = kzg4844.Blob{}
					emptyBlobCommit, _     = kzg4844.BlobToCommitment(&emptyBlob)
					emptyBlobCellProofs, _ = kzg4844.ComputeCellProofs(&emptyBlob)
				)
				fee.Add(basefee, fee)
				sidecar := types.NewBlobTxSidecar(
					types.BlobSidecarVersion1,
					[]kzg4844.Blob{emptyBlob},
					[]kzg4844.Commitment{emptyBlobCommit},
					emptyBlobCellProofs,
				)

				txdata := &types.BlobTx{
					Nonce:     nonce,
					To:        emitContract,
					Gas:       80000,
					GasTipCap: uint256.NewInt(500),
					GasFeeCap: fee,
					Data:      common.FromHex("0xa9059cbb000000000000000000000000cff33720980c026cc155dcb366861477e988fd870000000000000000000000000000000000000000000000000000000002fd6892"), // transfer(address to, uint256 value)
					AccessList: types.AccessList{
						{Address: emitContract, StorageKeys: []common.Hash{{0}, {1}}},
					},
					BlobHashes: sidecar.BlobHashes(),
					BlobFeeCap: uint256.NewInt(params.BlobTxBlobGasPerBlob),
					Sidecar:    sidecar,
				}
				tx := t.chain.MustSignTx(sender, txdata)
				if err := t.eth.SendTransaction(ctx, tx); err != nil {
					return err
				}
				t.chain.IncNonce(sender, 1)
				return nil
			},
		},
		{
			Name:            "send-already-known",
			About:           "re-sends a transaction that is already in the pool",
			ExpectErrorCode: 1000,
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(6)
				head := t.chain.Head()
				txdata := &types.LegacyTx{
					Nonce:    nonce,
					To:       &common.Address{0xaa},
					Value:    big.NewInt(10),
					Gas:      25000,
					GasPrice: new(big.Int).Add(head.BaseFee(), big.NewInt(1)),
					Data:     common.FromHex("1111"),
				}
				tx := t.chain.MustSignTx(sender, txdata)
				// Send first time (should succeed).
				if err := t.eth.SendTransaction(ctx, tx); err != nil {
					return err
				}
				// Send second time (should return already-known error).
				err := t.eth.SendTransaction(ctx, tx)
				return expectRejection(err, txpool.ErrAlreadyKnown)
			},
		},
		{
			Name:            "send-replacement-underpriced",
			About:           "replaces a pending transaction with one that has a lower gas price",
			ExpectErrorCode: 1002,
			Run: func(ctx context.Context, t *T) error {
				sender, nonce := t.chain.GetSender(7)
				head := t.chain.Head()
				gasPrice := new(big.Int).Add(head.BaseFee(), big.NewInt(500))
				first := t.chain.MustSignTx(sender, &types.LegacyTx{
					Nonce:    nonce,
					To:       &common.Address{0xaa},
					Value:    big.NewInt(10),
					Gas:      25000,
					GasPrice: gasPrice,
					Data:     common.FromHex("2222"),
				})
				if err := t.eth.SendTransaction(ctx, first); err != nil {
					return err
				}
				// Same nonce, lower gas price. The price is lowered, not kept equal, because
				// hive runs some clients with a price bump of zero.
				replacement := t.chain.MustSignTx(sender, &types.LegacyTx{
					Nonce:    nonce,
					To:       &common.Address{0xaa},
					Value:    big.NewInt(20),
					Gas:      25000,
					GasPrice: new(big.Int).Sub(gasPrice, big.NewInt(1)),
					Data:     common.FromHex("3333"),
				})
				err := t.eth.SendTransaction(ctx, replacement)
				return expectRejection(err, txpool.ErrReplaceUnderpriced)
			},
		},
		// Tier 2: needs client-launch flags hive doesn't yet expose.
		// Each TODO(hive) block names the env var to add; uncomment as the
		// corresponding ethereum/hive PR lands.
		//
		// {
		// 	// TODO(hive): requires HIVE_MIN_GAS_PRICE > 0.
		// 	// Flag mappings: geth --miner.gasprice, besu --min-gas-price,
		// 	// nethermind --Blocks.MinGasPrice.
		// 	Name:            "send-gas-price-below-min",
		// 	About:           "sends a legacy transaction with gasPrice below the node's configured minimum",
		// 	ExpectErrorCode: 802,
		// 	Run: func(ctx context.Context, t *T) error {
		// 		sender, nonce := t.chain.GetSender(0)
		// 		txdata := &types.LegacyTx{
		// 			Nonce:    nonce,
		// 			To:       &common.Address{0xaa},
		// 			Value:    big.NewInt(10),
		// 			Gas:      25000,
		// 			GasPrice: big.NewInt(0),
		// 		}
		// 		tx := t.chain.MustSignTx(sender, txdata)
		// 		err := t.eth.SendTransaction(ctx, tx)
		// 		if err == nil {
		// 			return fmt.Errorf("expected error for gas-price-below-min transaction")
		// 		}
		// 		return nil
		// 	},
		// },
		// {
		// 	// TODO(hive): requires HIVE_RPC_TX_FEECAP to be set to a bounded
		// 	// value (e.g. 1 ETH). Flag mappings: geth --rpc.txfeecap,
		// 	// besu --rpc-tx-feecap. Nethermind has no equivalent — this test
		// 	// may stay skipped there even after hive wiring.
		// 	Name:            "send-tx-fee-cap-exceeded",
		// 	About:           "sends a transaction whose total fee exceeds the node's configured RPC tx fee cap",
		// 	ExpectErrorCode: 0, // TODO: add dedicated code in gas-errors.yaml
		// 	Run: func(ctx context.Context, t *T) error {
		// 		sender, nonce := t.chain.GetSender(0)
		// 		txdata := &types.LegacyTx{
		// 			Nonce:    nonce,
		// 			To:       &common.Address{0xaa},
		// 			Value:    big.NewInt(10),
		// 			Gas:      1_000_000,
		// 			GasPrice: big.NewInt(200_000_000_000_000), // 0.2 Gwei * 1M gas ≈ 200 GWei total; adjust with cap
		// 		}
		// 		tx := t.chain.MustSignTx(sender, txdata)
		// 		err := t.eth.SendTransaction(ctx, tx)
		// 		if err == nil {
		// 			return fmt.Errorf("expected error for tx-fee-cap-exceeded transaction")
		// 		}
		// 		return nil
		// 	},
		// },
		// {
		// 	// TODO(hive): requires HIVE_MAX_TX_SIZE. Default limits differ
		// 	// significantly across clients (geth 128KB, others vary).
		// 	Name:            "send-oversized-data",
		// 	About:           "sends a transaction whose payload exceeds the node's max tx size",
		// 	ExpectErrorCode: 0, // TODO: add dedicated code (new group or extend txpool-errors.yaml)
		// 	Run: func(ctx context.Context, t *T) error {
		// 		sender, nonce := t.chain.GetSender(0)
		// 		head := t.chain.Head()
		// 		txdata := &types.LegacyTx{
		// 			Nonce:    nonce,
		// 			To:       &common.Address{0xaa},
		// 			Value:    big.NewInt(0),
		// 			Gas:      head.GasLimit(),
		// 			GasPrice: new(big.Int).Add(head.BaseFee(), big.NewInt(1)),
		// 			Data:     make([]byte, 1<<20), // 1 MiB
		// 		}
		// 		tx := t.chain.MustSignTx(sender, txdata)
		// 		err := t.eth.SendTransaction(ctx, tx)
		// 		if err == nil {
		// 			return fmt.Errorf("expected error for oversized-data transaction")
		// 		}
		// 		return nil
		// 	},
		// },
		// {
		// 	// TODO(hive): requires a controlled base fee at chain head that is
		// 	// above the test's GasFeeCap. Current chain has a low base fee;
		// 	// test-chain regeneration with a higher base fee would be needed.
		// 	Name:            "send-max-fee-below-base-fee",
		// 	About:           "sends a dynamic-fee transaction whose maxFeePerGas is below the current block base fee",
		// 	ExpectErrorCode: 806,
		// 	Run: func(ctx context.Context, t *T) error {
		// 		sender, nonce := t.chain.GetSender(0)
		// 		txdata := &types.DynamicFeeTx{
		// 			Nonce:     nonce,
		// 			To:        &common.Address{0xaa},
		// 			Value:     big.NewInt(10),
		// 			Gas:       25000,
		// 			GasTipCap: big.NewInt(1),
		// 			GasFeeCap: big.NewInt(1), // lower than current base fee
		// 		}
		// 		tx := t.chain.MustSignTx(sender, txdata)
		// 		err := t.eth.SendTransaction(ctx, tx)
		// 		if err == nil {
		// 			return fmt.Errorf("expected error for max-fee-below-base-fee transaction")
		// 		}
		// 		return nil
		// 	},
		// },
	},
}

// EthGasPrice stores a list of all tests against the method.
var EthGasPrice = MethodTests{
	"eth_gasPrice",
	[]Test{
		{
			Name:     "get-current-gas-price",
			About:    "gets the current gas price in wei",
			SpecOnly: true, // Gas price suggestions are not required to be identical across clients.
			Run: func(ctx context.Context, t *T) error {
				if _, err := t.eth.SuggestGasPrice(ctx); err != nil {
					return err
				}
				return nil
			},
			ValidationScript: `
				if (BigInt(messages[1].response.result) <= 0) {
					throw new Error("gasprice too low");
				}`,
		},
	},
}

// EthMaxPriorityFeePerGas stores a list of all tests against the method.
var EthMaxPriorityFeePerGas = MethodTests{
	"eth_maxPriorityFeePerGas",
	[]Test{
		{
			Name:     "get-current-tip",
			About:    "gets the current maxPriorityFeePerGas in wei",
			SpecOnly: true, // Priority fee suggestions are not required to be identical across clients.
			Run: func(ctx context.Context, t *T) error {
				if _, err := t.eth.SuggestGasTipCap(ctx); err != nil {
					return err
				}
				return nil
			},
		},
	},
}

var EthBaseFee = MethodTests{
	"eth_baseFee",
	[]Test{
		{
			Name:  "get-current-basefee",
			About: "gets the base fee of the next block in wei",
			Run: func(ctx context.Context, t *T) error {
				var result hexutil.Big
				err := t.rpc.CallContext(ctx, &result, "eth_baseFee")
				return err
			},
		},
	},
}

var EthBlobBaseFee = MethodTests{
	"eth_blobBaseFee",
	[]Test{
		{
			Name:  "get-current-blobfee",
			About: "gets the blob base fee of the next block in wei",
			Run: func(ctx context.Context, t *T) error {
				var result hexutil.Big
				err := t.rpc.CallContext(ctx, &result, "eth_blobBaseFee")
				return err
			},
		},
	},
}

// EthConfig stores a list of all tests against the method.
var EthConfig = MethodTests{
	"eth_config",
	[]Test{
		{
			Name:  "get-config",
			About: "retrieves the client's current fork configuration as defined by EIP-7910",
			Run: func(ctx context.Context, t *T) error {
				var result map[string]any
				return t.rpc.CallContext(ctx, &result, "eth_config")
			},
		},
	},
}

// EthCapabilities stores a list of all tests against the method.
var EthCapabilities = MethodTests{
	"eth_capabilities",
	[]Test{
		{
			Name:  "get-capabilities",
			About: "retrieves the node's effective routing capabilities",
			// Retention windows and delete strategies are client- and
			// config-specific (e.g. state history, tx/log index windows differ
			// per client and per node configuration), so the response is only
			// checked for spec validity. Only the head is client-agnostic and
			// is asserted against the chain head below.
			SpecOnly: true,
			Run: func(ctx context.Context, t *T) error {
				var result struct {
					Head struct {
						Number hexutil.Uint64 `json:"number"`
						Hash   common.Hash    `json:"hash"`
					} `json:"head"`
				}
				if err := t.rpc.CallContext(ctx, &result, "eth_capabilities"); err != nil {
					return err
				}

				// The head must reflect the current chain head; number and hash
				// are derived from the same header and must be consistent.
				head := t.chain.Head()
				t.SetValidationScript(fmt.Sprintf(`
					let r = messages[1].response.result;
					if (r.head.number !== "%#x")
						throw new Error("incorrect head.number in response (want %#x)");
					if (r.head.hash !== "%#x")
						throw new Error("incorrect head.hash in response (want %#x)");
                `, head.NumberU64(), head.NumberU64(), head.Hash(), head.Hash()))
				return nil
			},
		},
	},
}

// EthFeeHistory stores a list of all tests against the method.
var EthFeeHistory = MethodTests{
	"eth_feeHistory",
	[]Test{
		{
			Name:     "fee-history",
			About:    "gets fee history information",
			SpecOnly: true,
			Run: func(ctx context.Context, t *T) error {
				// Find a block/tx where the London fork is enabled.
				var dftx *types.Transaction
				block := t.chain.BlockWithTransactions("dynamic fee tx", func(i int, tx *types.Transaction) bool {
					if tx.Type() == types.DynamicFeeTxType {
						dftx = tx
						return true
					}
					return false
				})
				_, err := t.eth.FeeHistory(ctx, 1, block.Number(), []float64{95, 99})
				if err != nil {
					return err
				}
				tip, err := dftx.EffectiveGasTip(block.BaseFee())
				if err != nil {
					return fmt.Errorf("unable to get effective tip: %w", err)
				}

				t.SetValidationScript(fmt.Sprintf(`
					let r = messages[1].response.result;
					if (r.reward.length != 1)
						throw new Error("expected exactly one reward");
					if (r.reward[0][0] !== "%#x")
                        throw new Error("wrong reward value in response");
				`, tip))
				return nil
			},
		},
	},
}

// EthSyncing stores a list of all tests against the method.
var EthSyncing = MethodTests{
	"eth_syncing",
	[]Test{
		{
			Name:  "check-syncing",
			About: "checks client syncing status",
			Run: func(ctx context.Context, t *T) error {
				_, err := t.eth.SyncProgress(ctx)
				if err != nil {
					return err
				}
				return nil
			},
		},
	},
}

// EthGetUncleByBlockNumberAndIndex stores a list of all tests against the method.
var EthGetUncleByBlockNumberAndIndex = MethodTests{
	"eth_getUncleByBlockNumberAndIndex",
	[]Test{
		{
			Name:  "get-uncle",
			About: "gets uncle header",
			Run: func(ctx context.Context, t *T) error {
				var got *types.Header
				t.rpc.CallContext(ctx, got, "eth_getUncleByBlockNumberAndIndex", hexutil.Uint(2), hexutil.Uint(0))
				want := t.chain.GetBlock(2).Uncles()[0]
				if got.Hash() != want.Hash() {
					return fmt.Errorf("mismatch uncle hash (got: %s, want: %s", got.Hash(), want.Hash())
				}
				return nil
			},
		},
	},
}

// EthGetProof stores a list of all tests against the method.
var EthGetProof = MethodTests{
	"eth_getProof",
	[]Test{
		{
			Name:  "get-account-proof-latest",
			About: "requests the account proof for a known account",
			Run: func(ctx context.Context, t *T) error {
				result, err := t.geth.GetProof(ctx, emitContract, []string{}, nil)
				if err != nil {
					return err
				}
				balance := t.chain.Balance(emitContract)
				if result.Balance.Cmp(balance) != 0 {
					return fmt.Errorf("unexpected balance (got: %s, want: %s)", result.Balance, balance)
				}
				if result.Balance.Sign() == 0 {
					return fmt.Errorf("balance is zero, does the account exist?")
				}
				return nil
			},
		},
		{
			Name:  "get-account-proof-blockhash",
			About: "gets proof for a certain account at the specified blockhash",
			Run: func(ctx context.Context, t *T) error {
				type accountResult struct {
					Balance *hexutil.Big `json:"balance"`
				}
				var result accountResult
				if err := t.rpc.CallContext(ctx, &result, "eth_getProof", emitContract, []string{}, t.chain.Head().Hash()); err != nil {
					return err
				}
				balance := t.chain.Balance(emitContract)
				if result.Balance.ToInt().Cmp(balance) != 0 {
					return fmt.Errorf("unexpected balance (got: %s, want: %s)", result.Balance, balance)
				}
				if result.Balance.ToInt().Sign() == 0 {
					return fmt.Errorf("balance is zero, does the account exist?")
				}
				return nil
			},
		},
		{
			Name: "get-account-proof-block-hash-object",
			About: `Gets proof at a block hash given as an EIP-1898 object.
Targets the head block rather than a historical one: this case covers the object
form in the third parameter position, and clients legitimately bound how far back
they serve proofs.`,
			Run: func(ctx context.Context, t *T) error {
				type accountResult struct {
					Balance *hexutil.Big `json:"balance"`
				}
				var result accountResult
				ref := map[string]any{"blockHash": t.chain.Head().Hash()}
				if err := t.rpc.CallContext(ctx, &result, "eth_getProof", emitContract, []string{}, ref); err != nil {
					return err
				}
				balance := t.chain.Balance(emitContract)
				if result.Balance.ToInt().Cmp(balance) != 0 {
					return fmt.Errorf("unexpected balance (got: %s, want: %s)", result.Balance, balance)
				}
				return nil
			},
		},
		{
			Name:  "get-account-proof-with-storage",
			About: "gets proof for a certain account",
			Run: func(ctx context.Context, t *T) error {
				result, err := t.geth.GetProof(ctx, emitContract, []string{"0x00"}, nil)
				if err != nil {
					return err
				}
				balance := t.chain.Balance(emitContract)
				if result.Balance.Cmp(balance) != 0 {
					return fmt.Errorf("unexpected balance (got: %s, want: %s)", result.Balance, balance)
				}
				if len(result.StorageProof) == 0 || len(result.StorageProof[0].Proof) == 0 {
					return fmt.Errorf("expected storage proof")
				}
				return nil
			},
		},
		{
			Name:  "get-account-proof-default-block",
			About: "requests the account proof with the block parameter omitted, which defaults to latest",
			Run: func(ctx context.Context, t *T) error {
				type accountResult struct {
					Balance *hexutil.Big `json:"balance"`
				}
				var result accountResult
				if err := t.rpc.CallContext(ctx, &result, "eth_getProof", emitContract, []string{}); err != nil {
					return err
				}
				balance := t.chain.Balance(emitContract)
				if result.Balance.ToInt().Cmp(balance) != 0 {
					return fmt.Errorf("unexpected balance (got: %s, want: %s)", result.Balance, balance)
				}
				if result.Balance.ToInt().Sign() == 0 {
					return fmt.Errorf("balance is zero, does the account exist?")
				}
				return nil
			},
		},
		historicalProofTest(
			"get-account-proof-historical",
			"at block 2.",
			func(c *Chain) *types.Block { return c.GetBlock(2) },
		),
		historicalProofTest(
			"get-account-proof-before-prague",
			"at the last block before Prague.",
			func(c *Chain) *types.Block {
				return c.GetBlock(int(c.BlockAtTime(*c.Config().PragueTime).NumberU64()) - 1)
			},
		),
		storageProofKeysTest(
			"get-storage-proof-key-32-bytes",
			"A key of 32 bytes is returned as 32 bytes, with its leading zeros.",
			[]string{"0x0000000000000000000000000000000000000000000000000000000000000001"},
			[]string{"0x0000000000000000000000000000000000000000000000000000000000000001"},
		),
		storageProofKeysTest(
			"get-storage-proof-key-63-digits",
			"A key of 63 hex digits decodes to 32 bytes and is returned as 32 bytes.",
			[]string{"0x000000000000000000000000000000000000000000000000000000000000001"},
			[]string{"0x0000000000000000000000000000000000000000000000000000000000000001"},
		),
		storageProofKeysTest(
			"get-storage-proof-key-short",
			"A key shorter than 32 bytes is returned as a minimal quantity.",
			[]string{"0x01"},
			[]string{"0x1"},
		),
		storageProofKeysTest(
			"get-storage-proof-key-empty",
			"The empty key 0x is slot zero and is returned as 0x0.",
			[]string{"0x"},
			[]string{"0x0"},
		),
		storageProofKeysTest(
			"get-storage-proof-duplicate-keys",
			"The result has one entry per requested key, in request order, also for duplicate keys.",
			[]string{"0x2", "0x1", "0x1"},
			[]string{"0x2", "0x1", "0x1"},
		),
		storageProofKeysTest(
			"get-storage-proof-key-two-encodings",
			"Two encodings of the same slot give two entries, and each entry returns its own key.",
			[]string{"0x1", "0x0000000000000000000000000000000000000000000000000000000000000001"},
			[]string{"0x1", "0x0000000000000000000000000000000000000000000000000000000000000001"},
		),
		{
			Name: "get-account-proof-missing-account",
			About: `Requests a proof with one storage key for an account that does not exist.
codeHash and storageHash are zero, and the storage entry has the value 0x0 and an empty proof.`,
			Run: func(ctx context.Context, t *T) error {
				var result struct {
					CodeHash     common.Hash `json:"codeHash"`
					StorageHash  common.Hash `json:"storageHash"`
					StorageProof []struct {
						Value hexutil.Big     `json:"value"`
						Proof []hexutil.Bytes `json:"proof"`
					} `json:"storageProof"`
				}
				missing := common.HexToAddress("0x000000000000000000000000000000000000dead")
				if err := t.rpc.CallContext(ctx, &result, "eth_getProof", missing, []string{"0x0"}, "latest"); err != nil {
					return err
				}
				if result.CodeHash != (common.Hash{}) || result.StorageHash != (common.Hash{}) {
					return fmt.Errorf("expected zero codeHash and storageHash, got %v and %v", result.CodeHash, result.StorageHash)
				}
				if len(result.StorageProof) != 1 || result.StorageProof[0].Value.ToInt().Sign() != 0 || len(result.StorageProof[0].Proof) != 0 {
					return fmt.Errorf("expected one empty storage entry, got %+v", result.StorageProof)
				}
				return nil
			},
		},
		invalidStorageKeyTest(
			"get-storage-proof-invalid-key",
			"a storage key that is not hex",
			"0xzz",
		),
		invalidStorageKeyTest(
			"get-storage-proof-invalid-key-too-long",
			"a storage key of 33 bytes",
			"0x"+strings.Repeat("00", 32)+"01",
		),
	},
}

func invalidStorageKeyTest(name, about, key string) Test {
	return Test{
		Name:  name,
		About: "Requests a proof with " + about + ". The request is invalid.",
		Run: func(ctx context.Context, t *T) error {
			var result any
			err := t.rpc.CallContext(ctx, &result, "eth_getProof", emitContract, []string{key}, "latest")
			var rpcErr rpc.Error
			if !errors.As(err, &rpcErr) || rpcErr.ErrorCode() != -32602 {
				return fmt.Errorf("expected error -32602, got %v", err)
			}
			return nil
		},
	}
}

func historicalProofTest(name, about string, block func(*Chain) *types.Block) Test {
	return Test{
		Name: name,
		About: "Gets the proof of an account " + about + `
The first account proof node hashes to the state root of that block.`,
		Run: func(ctx context.Context, t *T) error {
			b := block(t.chain)
			var result struct {
				AccountProof []hexutil.Bytes `json:"accountProof"`
			}
			if err := t.rpc.CallContext(ctx, &result, "eth_getProof", emitContract, []string{"0x0"}, hexutil.Uint64(b.NumberU64())); err != nil {
				return err
			}
			if len(result.AccountProof) == 0 {
				return fmt.Errorf("empty account proof")
			}
			if root := crypto.Keccak256Hash(result.AccountProof[0]); root != b.Root() {
				return fmt.Errorf("proof root %v does not match state root %v of block %d", root, b.Root(), b.NumberU64())
			}
			return nil
		},
	}
}

func storageProofKeysTest(name, about string, keys, wantKeys []string) Test {
	return Test{
		Name:  name,
		About: "Requests storage proofs of the emit contract. " + about,
		Run: func(ctx context.Context, t *T) error {
			var result struct {
				StorageProof []struct {
					Key string `json:"key"`
				} `json:"storageProof"`
			}
			if err := t.rpc.CallContext(ctx, &result, "eth_getProof", emitContract, keys, "latest"); err != nil {
				return err
			}
			var got []string
			for _, p := range result.StorageProof {
				got = append(got, p.Key)
			}
			if !slices.Equal(got, wantKeys) {
				return fmt.Errorf("unexpected keys %v, want %v", got, wantKeys)
			}
			return nil
		},
	}
}

var EthGetLogs = MethodTests{
	"eth_getLogs",
	[]Test{
		{
			Name:  "no-topics",
			About: "queries for all logs across a range of blocks",
			Run: func(ctx context.Context, t *T) error {
				result, err := t.eth.FilterLogs(ctx, ethereum.FilterQuery{
					FromBlock: big.NewInt(1),
					ToBlock:   big.NewInt(3),
				})
				if err != nil {
					return err
				}
				if len(result) == 0 {
					return fmt.Errorf("no logs returned")
				}
				return nil
			},
		},
		{
			Name:  "contract-addr",
			About: "queries for logs from a specific contract across a range of blocks",
			Run: func(ctx context.Context, t *T) error {
				result, err := t.eth.FilterLogs(ctx, ethereum.FilterQuery{
					FromBlock: big.NewInt(1),
					ToBlock:   big.NewInt(4),
					Addresses: []common.Address{emitContract},
				})
				if err != nil {
					return err
				}
				if len(result) == 0 {
					return fmt.Errorf("no logs returned")
				}
				bad := slices.ContainsFunc(result, func(l types.Log) bool {
					return l.Address != emitContract
				})
				if bad {
					return fmt.Errorf("result contains log for unrequested contract")
				}
				return nil
			},
		},
		{
			Name:  "topic-exact-match",
			About: "queries for logs with two topics, with both topics set explictly",
			Run: func(ctx context.Context, t *T) error {
				// Find a topic.
				i := slices.IndexFunc(t.chain.txinfo.LegacyEmit, func(tx TxInfo) bool {
					return tx.Block > 2
				})
				if i == -1 {
					return fmt.Errorf("no suitable tx found")
				}
				info := t.chain.txinfo.LegacyEmit[i]
				startBlock := uint64(info.Block - 1)
				endBlock := uint64(info.Block + 2)
				result, err := t.eth.FilterLogs(ctx, ethereum.FilterQuery{
					FromBlock: new(big.Int).SetUint64(startBlock),
					ToBlock:   new(big.Int).SetUint64(endBlock),
					Topics:    [][]common.Hash{{*info.LogTopic0}, {*info.LogTopic1}},
				})
				if err != nil {
					return err
				}
				if len(result) != 1 {
					return fmt.Errorf("result contains %d logs, want 1", len(result))
				}
				return nil
			},
		},
		{
			Name:  "topic-wildcard",
			About: "queries for logs with two topics, performing a wildcard match in topic position zero",
			Run: func(ctx context.Context, t *T) error {
				// Find a topic.
				i := slices.IndexFunc(t.chain.txinfo.LegacyEmit, func(tx TxInfo) bool {
					return tx.Block > 2
				})
				if i == -1 {
					return fmt.Errorf("no suitable tx found")
				}
				info := t.chain.txinfo.LegacyEmit[i]
				startBlock := uint64(info.Block - 1)
				endBlock := uint64(info.Block + 2)
				result, err := t.eth.FilterLogs(ctx, ethereum.FilterQuery{
					FromBlock: new(big.Int).SetUint64(startBlock),
					ToBlock:   new(big.Int).SetUint64(endBlock),
					Topics:    [][]common.Hash{{}, {*info.LogTopic1}},
				})
				if err != nil {
					return err
				}
				if len(result) != 1 {
					return fmt.Errorf("result contains %d logs, want 1", len(result))
				}
				return nil
			},
		},
		{
			Name:  "topic-null-wildcard",
			About: "queries for logs with a null topic in position zero, acting as a wildcard for that position",
			Run: func(ctx context.Context, t *T) error {
				// Find a topic.
				i := slices.IndexFunc(t.chain.txinfo.LegacyEmit, func(tx TxInfo) bool {
					return tx.Block > 2
				})
				if i == -1 {
					return fmt.Errorf("no suitable tx found")
				}
				info := t.chain.txinfo.LegacyEmit[i]
				startBlock := uint64(info.Block - 1)
				endBlock := uint64(info.Block + 2)
				result, err := t.eth.FilterLogs(ctx, ethereum.FilterQuery{
					FromBlock: new(big.Int).SetUint64(startBlock),
					ToBlock:   new(big.Int).SetUint64(endBlock),
					Topics:    [][]common.Hash{nil, {*info.LogTopic1}},
				})
				if err != nil {
					return err
				}
				if len(result) != 1 {
					return fmt.Errorf("result contains %d logs, want 1", len(result))
				}
				return nil
			},
		},
		{
			Name:  "filter-with-blockHash",
			About: "queries for all logs of a block, identified by blockHash",
			Run: func(ctx context.Context, t *T) error {
				// Find a block with logs.
				i := slices.IndexFunc(t.chain.txinfo.LegacyEmit, func(tx TxInfo) bool {
					return tx.Block > 2
				})
				if i == -1 {
					return fmt.Errorf("no suitable tx found")
				}
				block := t.chain.GetBlock(int(t.chain.txinfo.LegacyEmit[i].Block))
				hash := block.Hash()
				result, err := t.eth.FilterLogs(ctx, ethereum.FilterQuery{BlockHash: &hash})
				if err != nil {
					return err
				}
				if len(result) == 0 {
					return fmt.Errorf("result contains no logs")
				}
				return nil
			},
		},
		{
			Name:  "filter-with-blockHash-and-topics",
			About: "queries for logs in a block, identified by blockHash",
			Run: func(ctx context.Context, t *T) error {
				// Find a block with logs.
				i := slices.IndexFunc(t.chain.txinfo.LegacyEmit, func(tx TxInfo) bool {
					return tx.Block > 2
				})
				if i == -1 {
					return fmt.Errorf("no suitable tx found")
				}
				info := t.chain.txinfo.LegacyEmit[i]
				hash := t.chain.GetBlock(int(info.Block)).Hash()
				result, err := t.eth.FilterLogs(ctx, ethereum.FilterQuery{
					BlockHash: &hash,
					Topics:    [][]common.Hash{{*info.LogTopic0}, {*info.LogTopic1}},
				})
				if err != nil {
					return err
				}
				if len(result) != 1 {
					return fmt.Errorf("expected 1 result, got %d", len(result))
				}
				return nil
			},
		},
		{
			Name:  "filter-error-future-block-range",
			About: "checks that an error is returned if `toBlock` is greater than the latest block",
			Run: func(ctx context.Context, t *T) error {
				_, err := t.eth.FilterLogs(ctx, ethereum.FilterQuery{
					FromBlock: big.NewInt(int64(len(t.chain.blocks) - 5)),
					ToBlock:   big.NewInt(int64(len(t.chain.blocks) + 1)),
				})
				if err == nil {
					return fmt.Errorf("expected error")
				}
				return nil
			},
		},
		{
			Name:  "filter-error-fully-future-block-range",
			About: "checks that an error is returned if both `fromBlock` and `toBlock` are greater than the latest block",
			Run: func(ctx context.Context, t *T) error {
				_, err := t.eth.FilterLogs(ctx, ethereum.FilterQuery{
					FromBlock: big.NewInt(int64(len(t.chain.blocks) + 1)),
					ToBlock:   big.NewInt(int64(len(t.chain.blocks) + 3)),
				})
				if err == nil {
					return fmt.Errorf("expected error")
				}
				return nil
			},
		},
		{
			Name:  "filter-error-future-block-to-latest",
			About: "checks that an error is returned if `fromBlock` is greater than the latest block and `toBlock` is `latest`",
			Run: func(ctx context.Context, t *T) error {
				_, err := t.eth.FilterLogs(ctx, ethereum.FilterQuery{
					FromBlock: big.NewInt(int64(len(t.chain.blocks) + 1)),
				})
				if err == nil {
					return fmt.Errorf("expected error")
				}
				return nil
			},
		},
		{
			Name:  "filter-error-reversed-block-range",
			About: "checks that an error is returned if `fromBlock` is larger than `toBlock`",
			Run: func(ctx context.Context, t *T) error {
				_, err := t.eth.FilterLogs(ctx, ethereum.FilterQuery{
					FromBlock: big.NewInt(int64(len(t.chain.blocks) - 5)),
					ToBlock:   big.NewInt(int64(len(t.chain.blocks) - 8)),
				})
				if err == nil {
					return fmt.Errorf("expected error")
				}
				return nil
			},
		},
		{
			Name:  "filter-error-invalid-blockHash-and-range",
			About: "checks that an error is returned if `fromBlock`/`toBlock` are specified together with `blockHash`",
			Run: func(ctx context.Context, t *T) error {
				err := t.rpc.CallContext(ctx, nil, "eth_getLogs", map[string]string{
					"blockHash": t.chain.blocks[10].Hash().String(),
					"fromBlock": "0x3",
					"toBlock":   "0x4",
				})
				if err == nil {
					return fmt.Errorf("expected error")
				}
				return nil
			},
		},
	},
}

var DebugGetRawHeader = MethodTests{
	"debug_getRawHeader",
	[]Test{
		{
			Name:  "get-genesis",
			About: "gets block 0",
			Run: func(ctx context.Context, t *T) error {
				var got hexutil.Bytes
				if err := t.rpc.CallContext(ctx, &got, "debug_getRawHeader", "0x0"); err != nil {
					return err
				}
				return checkHeaderRLP(t, 0, got)
			},
		},
		{
			Name:  "get-block-n",
			About: "gets non-zero block",
			Run: func(ctx context.Context, t *T) error {
				var got hexutil.Bytes
				if err := t.rpc.CallContext(ctx, &got, "debug_getRawHeader", "0x3"); err != nil {
					return err
				}
				return checkHeaderRLP(t, 3, got)
			},
		},
		{
			Name:  "get-invalid-number",
			About: "gets block with invalid number formatting",
			Run: func(ctx context.Context, t *T) error {
				err := t.rpc.CallContext(ctx, nil, "debug_getRawHeader", "2")
				if !strings.HasPrefix(err.Error(), "invalid argument 0") {
					return err
				}
				return nil
			},
		},
	},
}

var DebugGetRawBlock = MethodTests{
	"debug_getRawBlock",
	[]Test{
		{
			Name:  "get-genesis",
			About: "gets block 0",
			Run: func(ctx context.Context, t *T) error {
				var got hexutil.Bytes
				if err := t.rpc.CallContext(ctx, &got, "debug_getRawBlock", "0x0"); err != nil {
					return err
				}
				return checkBlockRLP(t, 0, got)
			},
		},
		{
			Name:  "get-block-n",
			About: "gets non-zero block",
			Run: func(ctx context.Context, t *T) error {
				var got hexutil.Bytes
				if err := t.rpc.CallContext(ctx, &got, "debug_getRawBlock", "0x3"); err != nil {
					return err
				}
				return checkBlockRLP(t, 3, got)
			},
		},
		{
			Name:  "get-invalid-number",
			About: "gets block with invalid number formatting",
			Run: func(ctx context.Context, t *T) error {
				err := t.rpc.CallContext(ctx, nil, "debug_getRawBlock", "2")
				if !strings.HasPrefix(err.Error(), "invalid argument 0") {
					return err
				}
				return nil
			},
		},
	},
}

var DebugGetRawReceipts = MethodTests{
	"debug_getRawReceipts",
	[]Test{
		{
			Name:  "get-genesis",
			About: "gets receipts for block 0",
			Run: func(ctx context.Context, t *T) error {
				return t.rpc.CallContext(ctx, nil, "debug_getRawReceipts", "0x0")
			},
		},
		{
			Name:  "get-block-n",
			About: "gets receipts non-zero block",
			Run: func(ctx context.Context, t *T) error {
				return t.rpc.CallContext(ctx, nil, "debug_getRawReceipts", "0x3")
			},
		},
		{
			Name:  "get-block-hash",
			About: "gets receipts for block hash",
			Run: func(ctx context.Context, t *T) error {
				return t.rpc.CallContext(ctx, nil, "debug_getRawReceipts", t.chain.GetBlock(3).Hash())
			},
		},
		{
			Name:  "get-invalid-number",
			About: "gets receipts with invalid number formatting",
			Run: func(ctx context.Context, t *T) error {
				err := t.rpc.CallContext(ctx, nil, "debug_getRawReceipts", "2")
				if !strings.HasPrefix(err.Error(), "invalid argument 0") {
					return err
				}
				return nil
			},
		},
	},
}

var DebugGetRawTransaction = MethodTests{
	"debug_getRawTransaction",
	[]Test{
		{
			Name:  "get-tx",
			About: "gets tx rlp by hash",
			Run: func(ctx context.Context, t *T) error {
				block := t.chain.BlockWithTransactions("", nil)
				tx := block.Transactions()[0]
				var got hexutil.Bytes
				if err := t.rpc.CallContext(ctx, &got, "debug_getRawTransaction", tx.Hash().Hex()); err != nil {
					return err
				}
				want, err := tx.MarshalBinary()
				if err != nil {
					return err
				}
				if !bytes.Equal(got, want) {
					return fmt.Errorf("mismatching raw tx (got: %s, want: %s)", hexutil.Bytes(got), hexutil.Bytes(want))
				}
				return nil
			},
		},
		{
			Name:  "get-invalid-hash",
			About: "gets tx with hash missing 0x prefix",
			Run: func(ctx context.Context, t *T) error {
				var got hexutil.Bytes
				err := t.rpc.CallContext(ctx, &got, "debug_getRawTransaction", "1000000000000000000000000000000000000000000000000000000000000001")
				if !strings.HasPrefix(err.Error(), "invalid argument 0") {
					return err
				}
				return nil
			},
		},
	},
}

var NetVersion = MethodTests{
	"net_version",
	[]Test{
		{
			Name:  "get-network-id",
			About: "Calls net_version to retrieve the network ID, which is expected to be equal to the chainID of the test chain.",
			Run: func(ctx context.Context, t *T) error {
				id, err := t.eth.NetworkID(ctx)
				if err != nil {
					return err
				}
				if id.Cmp(t.chain.genesis.Config.ChainID) != 0 {
					return fmt.Errorf("wrong networkID %v returned", id)
				}
				return nil
			},
		},
	},
}

var NetListening = MethodTests{
	"net_listening",
	[]Test{
		{
			Name:  "get-listening",
			About: "Calls net_listening to check whether the client is listening for network connections.",
			Run: func(ctx context.Context, t *T) error {
				var got bool
				if err := t.rpc.CallContext(ctx, &got, "net_listening"); err != nil {
					return err
				}
				if !got {
					return fmt.Errorf("net_listening returned false, want true")
				}
				return nil
			},
		},
	},
}

var NetPeerCount = MethodTests{
	"net_peerCount",
	[]Test{
		{
			Name:  "get-peer-count",
			About: "Calls net_peerCount to retrieve the number of connected peers. The test client runs without peers, so the expected value is zero.",
			Run: func(ctx context.Context, t *T) error {
				var got hexutil.Uint
				if err := t.rpc.CallContext(ctx, &got, "net_peerCount"); err != nil {
					return err
				}
				if got != 0 {
					return fmt.Errorf("unexpected peer count (got: %d, want: 0)", got)
				}
				return nil
			},
		},
	},
}

// validateBuildBlockV1Response validates the common parts of a testing_buildBlockV1 response.
func validateBuildBlockV1Response(
	t *T,
	result map[string]interface{},
	parentBlock *types.Block,
	payloadAttrs map[string]interface{},
	txValidator func(txs []interface{}) error,
	extraDataValidator func(extraData string) error,
) error {
	// Validate response structure
	executionPayload, ok := result["executionPayload"].(map[string]interface{})
	if !ok {
		return fmt.Errorf("missing or invalid executionPayload in response")
	}

	parentHash := parentBlock.Hash()

	// Verify parent hash matches
	if parentHashStr, ok := executionPayload["parentHash"].(string); ok {
		if parentHashStr != parentHash.Hex() {
			return fmt.Errorf("parentHash mismatch: got %s, want %s", parentHashStr, parentHash.Hex())
		}
	} else {
		return fmt.Errorf("missing parentHash in executionPayload")
	}

	// Verify block number is parent + 1
	if blockNumStr, ok := executionPayload["blockNumber"].(string); ok {
		blockNum := hexutil.MustDecodeUint64(blockNumStr)
		expectedNum := parentBlock.NumberU64() + 1
		if blockNum != expectedNum {
			return fmt.Errorf("blockNumber mismatch: got %d, want %d", blockNum, expectedNum)
		}
	} else {
		return fmt.Errorf("missing blockNumber in executionPayload")
	}

	// Spec: "The client MUST use the provided payloadAttributes"
	// Verify timestamp matches payloadAttributes
	if timestampStr, ok := executionPayload["timestamp"].(string); ok {
		gotTimestamp := hexutil.MustDecodeUint64(timestampStr)
		expectedTimestamp := uint64(payloadAttrs["timestamp"].(hexutil.Uint64))
		if gotTimestamp != expectedTimestamp {
			return fmt.Errorf("timestamp mismatch: got %d, want %d", gotTimestamp, expectedTimestamp)
		}
	} else {
		return fmt.Errorf("missing timestamp in executionPayload")
	}

	// Verify prevRandao matches payloadAttributes
	if prevRandaoStr, ok := executionPayload["prevRandao"].(string); ok {
		expectedPrevRandao := common.HexToHash(payloadAttrs["prevRandao"].(string))
		gotPrevRandao := common.HexToHash(prevRandaoStr)
		if gotPrevRandao != expectedPrevRandao {
			return fmt.Errorf("prevRandao mismatch: got %s, want %s", gotPrevRandao.Hex(), expectedPrevRandao.Hex())
		}
	} else {
		return fmt.Errorf("missing prevRandao in executionPayload")
	}

	// Verify feeRecipient matches suggestedFeeRecipient from payloadAttributes
	if feeRecipientStr, ok := executionPayload["feeRecipient"].(string); ok {
		expectedFeeRecipient := common.HexToAddress(payloadAttrs["suggestedFeeRecipient"].(string))
		gotFeeRecipient := common.HexToAddress(feeRecipientStr)
		if gotFeeRecipient != expectedFeeRecipient {
			return fmt.Errorf("feeRecipient mismatch: got %s, want %s", gotFeeRecipient.Hex(), expectedFeeRecipient.Hex())
		}
	} else {
		return fmt.Errorf("missing feeRecipient in executionPayload")
	}

	// Verify parentBeaconBlockRoot if Cancun is active and it's present in response
	if t.chain.Config().IsCancun(parentBlock.Number(), parentBlock.Time()) {
		if payloadBeaconRoot, hasBeaconRoot := payloadAttrs["parentBeaconBlockRoot"]; hasBeaconRoot {
			if beaconRootStr, ok := executionPayload["parentBeaconBlockRoot"].(string); ok {
				expectedBeaconRoot := common.HexToHash(payloadBeaconRoot.(string))
				gotBeaconRoot := common.HexToHash(beaconRootStr)
				if gotBeaconRoot != expectedBeaconRoot {
					return fmt.Errorf("parentBeaconBlockRoot mismatch: got %s, want %s", gotBeaconRoot.Hex(), expectedBeaconRoot.Hex())
				}
			}
		}
	}

	// Validate transactions using custom validator
	if txs, ok := executionPayload["transactions"].([]interface{}); ok {
		if err := txValidator(txs); err != nil {
			return err
		}
	} else {
		return fmt.Errorf("missing or invalid transactions array in executionPayload. Got type: %T, value: %v", executionPayload["transactions"], executionPayload["transactions"])
	}

	// Validate extraData using custom validator
	if extraDataStr, ok := executionPayload["extraData"].(string); ok {
		if err := extraDataValidator(extraDataStr); err != nil {
			return err
		}
	} else {
		return fmt.Errorf("missing extraData in executionPayload")
	}

	// Spec: "This method MUST NOT modify the client's canonical chain or head block."
	// Verify chain head hasn't changed
	newHead := t.chain.Head()
	if newHead.Hash() != parentHash {
		return fmt.Errorf("chain head changed (method should be read-only): was %s, now %s", parentHash.Hex(), newHead.Hash().Hex())
	}

	return nil
}

// TestingBuildBlockV1 stores a list of all tests against the method.
var TestingBuildBlockV1 = MethodTests{
	"testing_buildBlockV1",
	[]Test{
		{
			Name:  "build-block-with-transactions",
			About: "builds a block with specified transactions using testing_buildBlockV1",
			Run: func(ctx context.Context, t *T) error {
				parentBlock := t.chain.Head()
				parentHash := parentBlock.Hash()

				payloadAttrs := map[string]interface{}{
					"timestamp":             hexutil.Uint64(parentBlock.Time() + 12),
					"prevRandao":            common.Hash{}.Hex(),
					"suggestedFeeRecipient": common.Address{}.Hex(),
					"withdrawals":           []interface{}{},
				}

				if t.chain.Config().IsCancun(parentBlock.Number(), parentBlock.Time()) {
					beaconRoot := common.Hash{0xcf, 0x8e, 0x0d, 0x4e, 0x95, 0x87, 0x36, 0x9b, 0x23, 0x01, 0xd0, 0x79, 0x03, 0x47, 0x32, 0x03, 0x02, 0xcc, 0x09, 0x43, 0xd5, 0xa1, 0x88, 0x43, 0x65, 0x14, 0x9a, 0x42, 0x21, 0x2e, 0x88, 0x22}
					payloadAttrs["parentBeaconBlockRoot"] = beaconRoot.Hex()
				}

				if slot := parentBlock.SlotNumber(); slot != nil {
					payloadAttrs["slotNumber"] = hexutil.Uint64(*slot + 1)
					payloadAttrs["targetGasLimit"] = hexutil.Uint64(parentBlock.GasLimit())
				}

				// Use sender index 2 so nonce matches geth state: index 0 (and 3) are used by
				// eth_sendRawTransaction tests which call IncNonce, so they diverge from geth when run in full suite.
				sender, nonce := t.chain.GetSender(2)
				basefee := parentBlock.BaseFee()
				if basefee == nil {
					basefee = big.NewInt(1000000000)
				}
				gasFeeCap := new(big.Int).Add(basefee, big.NewInt(500))

				txdata := &types.DynamicFeeTx{
					Nonce:     nonce,
					To:        &emitContract,
					Gas:       21000,
					GasTipCap: big.NewInt(500),
					GasFeeCap: gasFeeCap,
					Value:     big.NewInt(1000),
				}
				tx := t.chain.MustSignTx(sender, txdata)

				txBytes, err := tx.MarshalBinary()
				if err != nil {
					return fmt.Errorf("failed to marshal transaction: %w", err)
				}
				txHex := hexutil.Encode(txBytes)
				expectedTxHex := txHex

				extraData := hexutil.Encode([]byte("test_name"))

				var result map[string]interface{}
				err = t.rpc.CallContext(ctx, &result, "testing_buildBlockV1",
					parentHash.Hex(),
					payloadAttrs,
					[]string{txHex},
					extraData,
				)
				if err != nil {
					return fmt.Errorf("testing_buildBlockV1 call failed: %w", err)
				}

				txValidator := func(txs []interface{}) error {
					if len(txs) == 0 {
						return fmt.Errorf("expected 1 transaction but got 0 (transactions parameter ignored). Sent transaction: %s", expectedTxHex)
					} else if len(txs) > 1 {
						txDetails := make([]string, len(txs))
						for i, tx := range txs {
							txDetails[i] = fmt.Sprintf("%v", tx)
						}
						return fmt.Errorf("expected 1 transaction but got %d (mempool transactions included when only 1 was specified). Sent: %s, Got: %v", len(txs), expectedTxHex, txDetails)
					}
					if txStr, ok := txs[0].(string); ok {
						if txStr != expectedTxHex {
							return fmt.Errorf("expected 1 transaction and got 1, but it's the wrong transaction. Sent: %s, Got: %s", expectedTxHex, txStr)
						}
					} else {
						return fmt.Errorf("transaction in response is not a string, got type %T", txs[0])
					}
					return nil
				}

				extraDataValidator := func(extraDataStr string) error {
					expectedExtraData := hexutil.Encode([]byte("test_name"))
					if extraDataStr != expectedExtraData {
						return fmt.Errorf("extraData mismatch: got %s, want %s (per spec, must match provided value)", extraDataStr, expectedExtraData)
					}
					return nil
				}

				return validateBuildBlockV1Response(t, result, parentBlock, payloadAttrs, txValidator, extraDataValidator)
			},
		},
		{
			Name:  "build-block-empty-transactions",
			About: "builds a block with empty transactions array using testing_buildBlockV1",
			Run: func(ctx context.Context, t *T) error {
				parentBlock := t.chain.Head()
				parentHash := parentBlock.Hash()

				payloadAttrs := map[string]interface{}{
					"timestamp":             hexutil.Uint64(parentBlock.Time() + 12),
					"prevRandao":            common.Hash{}.Hex(),
					"suggestedFeeRecipient": common.Address{}.Hex(),
					"withdrawals":           []interface{}{},
				}

				if t.chain.Config().IsCancun(parentBlock.Number(), parentBlock.Time()) {
					beaconRoot := common.Hash{0xcf, 0x8e, 0x0d, 0x4e, 0x95, 0x87, 0x36, 0x9b, 0x23, 0x01, 0xd0, 0x79, 0x03, 0x47, 0x32, 0x03, 0x02, 0xcc, 0x09, 0x43, 0xd5, 0xa1, 0x88, 0x43, 0x65, 0x14, 0x9a, 0x42, 0x21, 0x2e, 0x88, 0x22}
					payloadAttrs["parentBeaconBlockRoot"] = beaconRoot.Hex()
				}

				if slot := parentBlock.SlotNumber(); slot != nil {
					payloadAttrs["slotNumber"] = hexutil.Uint64(*slot + 1)
					payloadAttrs["targetGasLimit"] = hexutil.Uint64(parentBlock.GasLimit())
				}

				extraData := hexutil.Encode([]byte{})
				var result map[string]interface{}
				err := t.rpc.CallContext(ctx, &result, "testing_buildBlockV1",
					parentHash.Hex(),
					payloadAttrs,
					[]string{},
					extraData,
				)
				if err != nil {
					return fmt.Errorf("testing_buildBlockV1 call failed: %w", err)
				}

				txValidator := func(txs []interface{}) error {
					if len(txs) != 0 {
						txDetails := make([]string, len(txs))
						for i, tx := range txs {
							txDetails[i] = fmt.Sprintf("%v", tx)
						}
						return fmt.Errorf("expected 0 transactions (empty transactions array passed), but got %d unexpected transactions from mempool: %v", len(txs), txDetails)
					}
					return nil
				}

				extraDataValidator := func(extraDataStr string) error {
					// When empty extraData "0x" is passed, expect it back
					if extraDataStr != "0x" {
						return fmt.Errorf("expected extraData to be 0x but got %s", extraDataStr)
					}
					return nil
				}

				return validateBuildBlockV1Response(t, result, parentBlock, payloadAttrs, txValidator, extraDataValidator)
			},
		},
		{
			Name:     "build-block-from-mempool",
			About:    "builds a block from mempool using testing_buildBlockV1 with null transactions parameter",
			SpecOnly: true,
			Run: func(ctx context.Context, t *T) error {
				parentBlock := t.chain.Head()
				parentHash := parentBlock.Hash()

				payloadAttrs := map[string]interface{}{
					"timestamp":             hexutil.Uint64(parentBlock.Time() + 12),
					"prevRandao":            common.Hash{}.Hex(),
					"suggestedFeeRecipient": common.Address{}.Hex(),
					"withdrawals":           []interface{}{},
				}

				if t.chain.Config().IsCancun(parentBlock.Number(), parentBlock.Time()) {
					beaconRoot := common.Hash{0xcf, 0x8e, 0x0d, 0x4e, 0x95, 0x87, 0x36, 0x9b, 0x23, 0x01, 0xd0, 0x79, 0x03, 0x47, 0x32, 0x03, 0x02, 0xcc, 0x09, 0x43, 0xd5, 0xa1, 0x88, 0x43, 0x65, 0x14, 0x9a, 0x42, 0x21, 0x2e, 0x88, 0x22}
					payloadAttrs["parentBeaconBlockRoot"] = beaconRoot.Hex()
				}

				if slot := parentBlock.SlotNumber(); slot != nil {
					payloadAttrs["slotNumber"] = hexutil.Uint64(*slot + 1)
					payloadAttrs["targetGasLimit"] = hexutil.Uint64(parentBlock.GasLimit())
				}

				// Add a transaction to the mempool first
				sender, nonce := t.chain.GetSender(1)
				basefee := parentBlock.BaseFee()
				if basefee == nil {
					basefee = big.NewInt(1000000000)
				}
				gasFeeCap := new(big.Int).Add(basefee, big.NewInt(500))

				txdata := &types.DynamicFeeTx{
					Nonce:     nonce,
					To:        &emitContract,
					Gas:       21000,
					GasTipCap: big.NewInt(500),
					GasFeeCap: gasFeeCap,
					Value:     big.NewInt(1000),
				}
				tx := t.chain.MustSignTx(sender, txdata)

				// Send transaction to add it to the mempool
				txBytes, err := tx.MarshalBinary()
				if err != nil {
					return fmt.Errorf("failed to marshal transaction: %w", err)
				}
				txHex := hexutil.Encode(txBytes)

				var txHash common.Hash
				err = t.rpc.CallContext(ctx, &txHash, "eth_sendRawTransaction", txHex)
				if err != nil {
					return fmt.Errorf("failed to send transaction to mempool: %w", err)
				}

				// Now call testing_buildBlockV1 with null transactions to build from mempool
				var result map[string]interface{}
				extraData := hexutil.Encode([]byte{})
				err = t.rpc.CallContext(ctx, &result, "testing_buildBlockV1",
					parentHash.Hex(),
					payloadAttrs,
					nil,       // null transactions - should build from mempool
					extraData, // explicit empty extraData for deterministic tests
				)
				if err != nil {
					return fmt.Errorf("testing_buildBlockV1 call failed: %w", err)
				}

				// Validator: when null is passed, client MAY include mempool transactions
				// We just sent a transaction to mempool, so we expect it might be included
				txValidator := func(txs []interface{}) error {
					// The spec says client MAY build from mempool, so 0 or more txs is acceptable
					// However, if a tx is included, it should be from the mempool
					return nil
				}

				extraDataValidator := func(extraDataStr string) error {
					// When extraData is "0x", expect it back
					if extraDataStr != "0x" {
						return fmt.Errorf("expected extraData to be 0x but got %s", extraDataStr)
					}
					return nil
				}

				return validateBuildBlockV1Response(t, result, parentBlock, payloadAttrs, txValidator, extraDataValidator)
			},
		},
		{
			Name:  "build-block-invalid-transaction",
			About: "calls testing_buildBlockV1 with an unapplicable transaction (wrong nonce); client MUST return an error and not modify the chain",
			Run: func(ctx context.Context, t *T) error {
				parentBlock := t.chain.Head()
				parentHash := parentBlock.Hash()

				payloadAttrs := map[string]interface{}{
					"timestamp":             hexutil.Uint64(parentBlock.Time() + 12),
					"prevRandao":            common.Hash{}.Hex(),
					"suggestedFeeRecipient": common.Address{}.Hex(),
					"withdrawals":           []interface{}{},
				}

				if t.chain.Config().IsCancun(parentBlock.Number(), parentBlock.Time()) {
					beaconRoot := common.Hash{0xcf, 0x8e, 0x0d, 0x4e, 0x95, 0x87, 0x36, 0x9b, 0x23, 0x01, 0xd0, 0x79, 0x03, 0x47, 0x32, 0x03, 0x02, 0xcc, 0x09, 0x43, 0xd5, 0xa1, 0x88, 0x43, 0x65, 0x14, 0x9a, 0x42, 0x21, 0x2e, 0x88, 0x22}
					payloadAttrs["parentBeaconBlockRoot"] = beaconRoot.Hex()
				}

				if slot := parentBlock.SlotNumber(); slot != nil {
					payloadAttrs["slotNumber"] = hexutil.Uint64(*slot + 1)
					payloadAttrs["targetGasLimit"] = hexutil.Uint64(parentBlock.GasLimit())
				}

				// Use an invalid nonce (e.g. 999) so the tx cannot be applied; client MUST fail.
				sender, _ := t.chain.GetSender(2)
				basefee := parentBlock.BaseFee()
				if basefee == nil {
					basefee = big.NewInt(1000000000)
				}
				gasFeeCap := new(big.Int).Add(basefee, big.NewInt(500))
				txdata := &types.DynamicFeeTx{
					Nonce:     999, // invalid: account will not have this nonce
					To:        &emitContract,
					Gas:       21000,
					GasTipCap: big.NewInt(500),
					GasFeeCap: gasFeeCap,
					Value:     big.NewInt(1000),
				}
				tx := t.chain.MustSignTx(sender, txdata)
				txBytes, err := tx.MarshalBinary()
				if err != nil {
					return fmt.Errorf("failed to marshal transaction: %w", err)
				}
				txHex := hexutil.Encode(txBytes)

				extraData := hexutil.Encode([]byte{})
				var result map[string]interface{}
				err = t.rpc.CallContext(ctx, &result, "testing_buildBlockV1",
					parentHash.Hex(),
					payloadAttrs,
					[]string{txHex},
					extraData,
				)
				if err == nil {
					return fmt.Errorf("testing_buildBlockV1 must fail when a transaction cannot be applied (e.g. invalid nonce), but it succeeded")
				}

				// Spec: client MUST return an RPC error (e.g. -32602, -32603, or implementation-defined -32000).
				var rpcErr rpc.Error
				if !errors.As(err, &rpcErr) {
					return fmt.Errorf("testing_buildBlockV1 must return an RPC error with a code, got: %w", err)
				}
				code := rpcErr.ErrorCode()
				// -32602 Invalid parameters, -32603 Internal error, -32000 implementation-defined (common for execution failures)
				if code != -32602 && code != -32603 && code != -32000 {
					return fmt.Errorf("testing_buildBlockV1 must return error code -32602, -32603, or -32000 for unapplicable tx, got code %d: %w", code, err)
				}

				// Spec: method MUST NOT modify the chain; head must be unchanged.
				headBlock, err := t.eth.BlockByNumber(ctx, nil)
				if err != nil {
					return fmt.Errorf("failed to get node head after failed call: %w", err)
				}
				if headBlock.Hash() != parentHash {
					return fmt.Errorf("chain head must not change when testing_buildBlockV1 fails (read-only); was %s, now %s", parentHash.Hex(), headBlock.Hash().Hex())
				}

				return nil
			},
		},
	},
}

// commitBlockV1PayloadAttrs returns a payloadAttributes map suitable for committing a
// block on top of parentBlock. Cancun-only fields are included when active.
func commitBlockV1PayloadAttrs(t *T, parentBlock *types.Block, salt string) map[string]interface{} {
	attrs := map[string]interface{}{
		"timestamp":             hexutil.Uint64(parentBlock.Time() + 12),
		"prevRandao":            common.HexToHash("0x" + strings.Repeat("11", 32)).Hex(),
		"suggestedFeeRecipient": common.Address{}.Hex(),
		"withdrawals":           []interface{}{},
	}
	if t.chain.Config().IsCancun(parentBlock.Number(), parentBlock.Time()) {
		beaconRoot := common.HexToHash("0xcf8e0d4e9587369b2301d0790347320302cc0943d5a1884365149a42212e8822")
		attrs["parentBeaconBlockRoot"] = beaconRoot.Hex()
	}
	if slot := parentBlock.SlotNumber(); slot != nil {
		attrs["slotNumber"] = hexutil.Uint64(*slot + 1)
		attrs["targetGasLimit"] = hexutil.Uint64(parentBlock.GasLimit())
	}
	_ = salt
	return attrs
}

// liveHead fetches the current canonical head from the node. It must be used instead
// of t.chain.Head() once the chain has been advanced by a prior testing_commitBlockV1
// call, since t.chain reflects only the static pre-loaded chain.rlp.
func liveHead(ctx context.Context, t *T) (*types.Block, error) {
	return t.eth.BlockByNumber(ctx, nil)
}

// TestingCommitBlockV1 stores a list of all tests against the method.
//
// Notes on ordering:
//   - These tests mutate the canonical head, so this MethodTests entry must come
//     after every read-only test that assumes the static chain head.
//   - Subtest names are chosen so that lexical order (used by hive's filepath.Walk)
//     matches the order in which they are registered here.
//   - The "from-mempool" subtest is renamed with a "z-" prefix so it runs last:
//     it is SpecOnly (mempool ordering is not strictly deterministic), and putting
//     it earlier in the alphabetical order would cascade non-determinism into the
//     subsequent strict-match tests that take its committed block as their parent.
var TestingCommitBlockV1 = MethodTests{
	"testing_commitBlockV1",
	[]Test{
		{
			Name:  "commit-block-empty-transactions",
			About: "commits an empty block using testing_commitBlockV1 and advances the canonical head",
			Run: func(ctx context.Context, t *T) error {
				parentBlock, err := liveHead(ctx, t)
				if err != nil {
					return fmt.Errorf("failed to read live head: %w", err)
				}
				parentHash := parentBlock.Hash()
				payloadAttrs := commitBlockV1PayloadAttrs(t, parentBlock, "empty")

				var result common.Hash
				err = t.rpc.CallContext(ctx, &result, "testing_commitBlockV1",
					payloadAttrs,
					[]string{},
					hexutil.Encode([]byte{}),
				)
				if err != nil {
					return fmt.Errorf("testing_commitBlockV1 call failed: %w", err)
				}

				newHead, err := liveHead(ctx, t)
				if err != nil {
					return fmt.Errorf("failed to read head after commit: %w", err)
				}
				if newHead.Hash() != result {
					return fmt.Errorf("returned hash %s is not the new head %s", result.Hex(), newHead.Hash().Hex())
				}
				if newHead.ParentHash() != parentHash {
					return fmt.Errorf("new head parent %s does not match prior head %s", newHead.ParentHash().Hex(), parentHash.Hex())
				}
				if newHead.NumberU64() != parentBlock.NumberU64()+1 {
					return fmt.Errorf("new head number %d, want %d", newHead.NumberU64(), parentBlock.NumberU64()+1)
				}
				if len(newHead.Transactions()) != 0 {
					return fmt.Errorf("expected empty block, got %d transactions", len(newHead.Transactions()))
				}
				return nil
			},
		},
		{
			Name:  "commit-block-invalid-transaction",
			About: "calls testing_commitBlockV1 with an unapplicable transaction (wrong nonce); client MUST return an error and not modify the canonical head",
			Run: func(ctx context.Context, t *T) error {
				parentBlock, err := liveHead(ctx, t)
				if err != nil {
					return fmt.Errorf("failed to read live head: %w", err)
				}
				parentHash := parentBlock.Hash()
				payloadAttrs := commitBlockV1PayloadAttrs(t, parentBlock, "invalid")

				sender, _ := t.chain.GetSender(2)
				basefee := parentBlock.BaseFee()
				if basefee == nil {
					basefee = big.NewInt(1000000000)
				}
				gasFeeCap := new(big.Int).Add(basefee, big.NewInt(500))
				txdata := &types.DynamicFeeTx{
					Nonce:     999, // invalid: account will not have this nonce
					To:        &emitContract,
					Gas:       21000,
					GasTipCap: big.NewInt(500),
					GasFeeCap: gasFeeCap,
					Value:     big.NewInt(1000),
				}
				tx := t.chain.MustSignTx(sender, txdata)
				txBytes, err := tx.MarshalBinary()
				if err != nil {
					return fmt.Errorf("failed to marshal transaction: %w", err)
				}

				var result common.Hash
				err = t.rpc.CallContext(ctx, &result, "testing_commitBlockV1",
					payloadAttrs,
					[]string{hexutil.Encode(txBytes)},
					hexutil.Encode([]byte{}),
				)
				if err == nil {
					return fmt.Errorf("testing_commitBlockV1 must fail when a transaction cannot be applied (e.g. invalid nonce), but it succeeded")
				}

				var rpcErr rpc.Error
				if !errors.As(err, &rpcErr) {
					return fmt.Errorf("testing_commitBlockV1 must return an RPC error with a code, got: %w", err)
				}
				code := rpcErr.ErrorCode()
				if code != -32602 && code != -32603 && code != -32000 {
					return fmt.Errorf("testing_commitBlockV1 must return error code -32602, -32603, or -32000 for unapplicable tx, got code %d: %w", code, err)
				}

				headBlock, err := liveHead(ctx, t)
				if err != nil {
					return fmt.Errorf("failed to read head after failed commit: %w", err)
				}
				if headBlock.Hash() != parentHash {
					return fmt.Errorf("canonical head must not change when testing_commitBlockV1 fails; was %s, now %s", parentHash.Hex(), headBlock.Hash().Hex())
				}
				return nil
			},
		},
		{
			Name:  "commit-block-with-extra-data",
			About: "commits a block with a non-empty extraData value using testing_commitBlockV1",
			Run: func(ctx context.Context, t *T) error {
				parentBlock, err := liveHead(ctx, t)
				if err != nil {
					return fmt.Errorf("failed to read live head: %w", err)
				}
				payloadAttrs := commitBlockV1PayloadAttrs(t, parentBlock, "extra")
				extra := []byte("execution-apis")
				extraHex := hexutil.Encode(extra)

				var result common.Hash
				err = t.rpc.CallContext(ctx, &result, "testing_commitBlockV1",
					payloadAttrs,
					[]string{},
					extraHex,
				)
				if err != nil {
					return fmt.Errorf("testing_commitBlockV1 call failed: %w", err)
				}
				newBlock, err := t.eth.BlockByHash(ctx, result)
				if err != nil {
					return fmt.Errorf("failed to fetch committed block: %w", err)
				}
				if !bytes.Equal(newBlock.Extra(), extra) {
					return fmt.Errorf("extraData mismatch: got %s, want %s", hexutil.Encode(newBlock.Extra()), extraHex)
				}
				return nil
			},
		},
		{
			Name:  "commit-block-with-transactions",
			About: "commits a block with the specified transactions using testing_commitBlockV1 and advances the canonical head",
			Run: func(ctx context.Context, t *T) error {
				parentBlock, err := liveHead(ctx, t)
				if err != nil {
					return fmt.Errorf("failed to read live head: %w", err)
				}
				parentHash := parentBlock.Hash()

				payloadAttrs := commitBlockV1PayloadAttrs(t, parentBlock, "with-tx")

				// Use sender index 2 to avoid conflicting with eth_sendRawTransaction tests.
				sender, nonce := t.chain.GetSender(2)
				basefee := parentBlock.BaseFee()
				if basefee == nil {
					basefee = big.NewInt(1000000000)
				}
				gasFeeCap := new(big.Int).Add(basefee, big.NewInt(500))

				txdata := &types.DynamicFeeTx{
					Nonce:     nonce,
					To:        &emitContract,
					Gas:       21000,
					GasTipCap: big.NewInt(500),
					GasFeeCap: gasFeeCap,
					Value:     big.NewInt(1000),
				}
				tx := t.chain.MustSignTx(sender, txdata)
				txBytes, err := tx.MarshalBinary()
				if err != nil {
					return fmt.Errorf("failed to marshal transaction: %w", err)
				}
				txHex := hexutil.Encode(txBytes)

				extraData := hexutil.Encode([]byte("test_name"))

				var result common.Hash
				err = t.rpc.CallContext(ctx, &result, "testing_commitBlockV1",
					payloadAttrs,
					[]string{txHex},
					extraData,
				)
				if err != nil {
					return fmt.Errorf("testing_commitBlockV1 call failed: %w", err)
				}
				if result == (common.Hash{}) {
					return fmt.Errorf("testing_commitBlockV1 returned zero hash")
				}

				// The returned hash MUST be the new canonical head.
				newHead, err := liveHead(ctx, t)
				if err != nil {
					return fmt.Errorf("failed to read head after commit: %w", err)
				}
				if newHead.Hash() != result {
					return fmt.Errorf("returned hash %s is not the new head %s", result.Hex(), newHead.Hash().Hex())
				}
				if newHead.ParentHash() != parentHash {
					return fmt.Errorf("new head parent %s does not match prior head %s", newHead.ParentHash().Hex(), parentHash.Hex())
				}
				if newHead.NumberU64() != parentBlock.NumberU64()+1 {
					return fmt.Errorf("new head number %d, want %d", newHead.NumberU64(), parentBlock.NumberU64()+1)
				}

				// The committed block MUST include exactly the supplied transaction.
				newBlock, err := t.eth.BlockByHash(ctx, result)
				if err != nil {
					return fmt.Errorf("failed to fetch committed block: %w", err)
				}
				txs := newBlock.Transactions()
				if len(txs) != 1 {
					return fmt.Errorf("expected 1 transaction in committed block, got %d", len(txs))
				}
				if txs[0].Hash() != tx.Hash() {
					return fmt.Errorf("committed transaction hash mismatch: got %s, want %s", txs[0].Hash().Hex(), tx.Hash().Hex())
				}

				// The committed block MUST carry the supplied extraData.
				wantExtra := []byte("test_name")
				if !bytes.Equal(newBlock.Extra(), wantExtra) {
					return fmt.Errorf("extraData mismatch: got %s, want %s", hexutil.Encode(newBlock.Extra()), hexutil.Encode(wantExtra))
				}
				return nil
			},
		},
		{
			Name:     "commit-block-z-from-mempool",
			About:    "commits a block built from the mempool using testing_commitBlockV1 with null transactions parameter",
			SpecOnly: true,
			Run: func(ctx context.Context, t *T) error {
				parentBlock, err := liveHead(ctx, t)
				if err != nil {
					return fmt.Errorf("failed to read live head: %w", err)
				}
				parentHash := parentBlock.Hash()
				payloadAttrs := commitBlockV1PayloadAttrs(t, parentBlock, "mempool")

				// Use sender index 4 to avoid the address that testing_buildBlockV1's
				// from-mempool test (sender 1) has already pushed a nonce-0 tx into the
				// mempool with — that prior tx is still pending here.
				sender, nonce := t.chain.GetSender(4)
				basefee := parentBlock.BaseFee()
				if basefee == nil {
					basefee = big.NewInt(1000000000)
				}
				gasFeeCap := new(big.Int).Add(basefee, big.NewInt(500))
				txdata := &types.DynamicFeeTx{
					Nonce:     nonce,
					To:        &emitContract,
					Gas:       21000,
					GasTipCap: big.NewInt(500),
					GasFeeCap: gasFeeCap,
					Value:     big.NewInt(1000),
				}
				tx := t.chain.MustSignTx(sender, txdata)
				txBytes, err := tx.MarshalBinary()
				if err != nil {
					return fmt.Errorf("failed to marshal transaction: %w", err)
				}
				var sentHash common.Hash
				if err := t.rpc.CallContext(ctx, &sentHash, "eth_sendRawTransaction", hexutil.Encode(txBytes)); err != nil {
					return fmt.Errorf("failed to send transaction to mempool: %w", err)
				}

				var result common.Hash
				err = t.rpc.CallContext(ctx, &result, "testing_commitBlockV1",
					payloadAttrs,
					nil,
					hexutil.Encode([]byte{}),
				)
				if err != nil {
					return fmt.Errorf("testing_commitBlockV1 call failed: %w", err)
				}

				newHead, err := liveHead(ctx, t)
				if err != nil {
					return fmt.Errorf("failed to read head after commit: %w", err)
				}
				if newHead.Hash() != result {
					return fmt.Errorf("returned hash %s is not the new head %s", result.Hex(), newHead.Hash().Hex())
				}
				if newHead.ParentHash() != parentHash {
					return fmt.Errorf("new head parent %s does not match prior head %s", newHead.ParentHash().Hex(), parentHash.Hex())
				}
				return nil
			},
		},
	},
}

var EthSimulateV1 = MethodTests{
	"eth_simulateV1",
	[]Test{
		{
			Name:  "ethSimulate-blobs",
			About: "simulates a simple blob transaction",

			Run: func(ctx context.Context, t *T) error {
				var (
					emptyBlob          = kzg4844.Blob{}
					emptyBlobCommit, _ = kzg4844.BlobToCommitment(&emptyBlob)
					emptyBlobProof, _  = kzg4844.ComputeBlobProof(&emptyBlob, emptyBlobCommit)
				)
				sidecar := &types.BlobTxSidecar{
					Blobs:       []kzg4844.Blob{emptyBlob},
					Commitments: []kzg4844.Commitment{emptyBlobCommit},
					Proofs:      []kzg4844.Proof{emptyBlobProof},
				}
				blobVersionedhashes := sidecar.BlobHashes()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							BlockOverrides: &BlockOverrides{
								BlobBaseFee:   (*hexutil.Big)(big.NewInt(0)),
								BaseFeePerGas: (*hexutil.Big)(big.NewInt(15)),
							},
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(1000000000)},
								common.Address{0xc2}: OverrideAccount{Code: getFirstThreeBlobs()},
							},
							Calls: []TransactionArgs{{
								From:                &common.Address{0xc0},
								To:                  &common.Address{0xc2},
								MaxFeePerGas:        (*hexutil.Big)(big.NewInt(16)),
								MaxFeePerBlobGas:    *newRPCBalance(10),
								BlobVersionedHashes: &blobVersionedhashes,
							}},
						},
						{
							BlockOverrides: &BlockOverrides{
								BlobBaseFee: (*hexutil.Big)(big.NewInt(1)),
							},
							Calls: []TransactionArgs{{
								From:                &common.Address{0xc0},
								To:                  &common.Address{0xc2},
								MaxFeePerGas:        (*hexutil.Big)(big.NewInt(16)),
								MaxFeePerBlobGas:    *newRPCBalance(10),
								BlobVersionedHashes: &blobVersionedhashes,
							}},
						},
					},
					Validation:             true,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-blob-base-fee-without-validation",
			About: "exposes the computed blob base fee without validation",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc2}: OverrideAccount{Code: hex2Bytes("4a5f5260205ff3")},
						},
						Calls: []TransactionArgs{{
							From: &common.Address{0xc0},
							To:   &common.Address{0xc2},
							Gas:  getUint64Ptr(0x186a0),
						}},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple",
			About: "simulates a ethSimulate transfer",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(1000)},
							},
							Calls: []TransactionArgs{{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Value: *newRPCBalance(1000),
							}, {
								From:  &common.Address{0xc1},
								To:    &common.Address{0xc2},
								Value: *newRPCBalance(1000),
							}},
						},
					},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple-validation-fulltx",
			About: "simulates a ethSimulate transfer",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							BlockOverrides: &BlockOverrides{
								BaseFeePerGas: (*hexutil.Big)(big.NewInt(15)),
							},
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(1000000000000)},
							},
							Calls: []TransactionArgs{{
								From:         &common.Address{0xc0},
								To:           &common.Address{0xc1},
								MaxFeePerGas: (*hexutil.Big)(big.NewInt(16)),
								Value:        *newRPCBalance(10000000000),
							}, {
								From:         &common.Address{0xc1},
								To:           &common.Address{0xc2},
								MaxFeePerGas: (*hexutil.Big)(big.NewInt(16)),
								Value:        *newRPCBalance(1000),
							}},
						},
					},
					Validation:             true,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple-more-params-validate",
			About: "simulates a simple do-nothing transaction with more fields set",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(3360000)},
							},
							BlockOverrides: &BlockOverrides{
								BaseFeePerGas: (*hexutil.Big)(big.NewInt(0)),
							},
							Calls: []TransactionArgs{{
								From:                 &common.Address{0xc0},
								To:                   &common.Address{0xc1},
								Gas:                  getUint64Ptr(0x52080),
								Value:                *newRPCBalance(0),
								MaxFeePerGas:         (*hexutil.Big)(big.NewInt(0)),
								MaxPriorityFeePerGas: (*hexutil.Big)(big.NewInt(0)),
								MaxFeePerBlobGas:     (*hexutil.Big)(big.NewInt(0)),
								Nonce:                getUint64Ptr(0),
								Input:                hex2Bytes(""),
							}},
						},
					},
					Validation:             true,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-empty-validation",
			About: "simulates empty with validation",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls:        []CallBatch{{}},
					Validation:             true,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-invalid-empty-block-state-calls-32602",
			About: "rejects an empty blockStateCalls array",
			Run: func(ctx context.Context, t *T) error {
				params := map[string]any{
					"blockStateCalls": []any{},
				}
				var result any
				err := t.rpc.CallContext(ctx, &result, "eth_simulateV1", params, "latest")
				var rpcErr rpc.Error
				if !errors.As(err, &rpcErr) || rpcErr.ErrorCode() != -32602 {
					return fmt.Errorf("expected error -32602, got %v", err)
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-empty",
			About: "simulates empty",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls:        []CallBatch{{}},
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple-with-validation-no-funds",
			About: "simulates a ethSimulate transfer with validation and not enough funds",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(1000)},
							},
							Calls: []TransactionArgs{{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Value: *newRPCBalance(1000),
							}, {
								From:  &common.Address{0xc1},
								To:    &common.Address{0xc2},
								Value: *newRPCBalance(1000),
							}},
						},
					},
					Validation: false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple-no-funds",
			About: "simulates a simple ethSimulate transfer when account has no funds",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							Calls: []TransactionArgs{{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Value: *newRPCBalance(1000),
							}, {
								From:  &common.Address{0xc1},
								To:    &common.Address{0xc2},
								Value: *newRPCBalance(1000),
							}},
						},
					},
					Validation: false,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-overwrite-existing-contract",
			About: "overwrites existing contract with new contract",
			Run: func(ctx context.Context, t *T) error {
				contractAddr := common.HexToAddress("0000000000000000000000000000000000031ec7")
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							Calls: []TransactionArgs{{
								From:  &common.Address{0xc0},
								To:    &contractAddr,
								Input: hex2Bytes("a9059cbb0000000000000000000000000000000000000000000000000000000000000010000000000000000000000000000000000000000000000000000000000000000a"), // transfer(address,uint256)
							}},
						},
						{
							StateOverrides: &StateOverride{
								contractAddr: OverrideAccount{Code: getBlockProperties()},
							},
							Calls: []TransactionArgs{{
								From:  &common.Address{0xc0},
								To:    &contractAddr,
								Input: hex2Bytes("a9059cbb0000000000000000000000000000000000000000000000000000000000000010000000000000000000000000000000000000000000000000000000000000000a"), // transfer(address,uint256)
							}},
						},
					},
					Validation: false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},

		{
			Name:  "ethSimulate-overflow-nonce",
			About: "test to overflow nonce",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Nonce: getUint64Ptr(0xFFFFFFFFFFFFFFFF)},
							},
							Calls: []TransactionArgs{
								{
									From: &common.Address{0xc0},
									To:   &common.Address{0xc1},
								},
								{
									From: &common.Address{0xc0},
									To:   &common.Address{0xc1},
								},
							},
						},
					},
					Validation: false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err == nil {
					return fmt.Errorf("expected an error for a sender nonce of 2^64-1 (EIP-2681)")
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-overflow-nonce-validation",
			About: "test to overflow nonce-validation",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Nonce: getUint64Ptr(0xFFFFFFFFFFFFFFFF)},
							},
							Calls: []TransactionArgs{
								{
									From: &common.Address{0xc0},
									To:   &common.Address{0xc1},
								},
								{
									From: &common.Address{0xc0},
									To:   &common.Address{0xc1},
								},
							},
						},
					},
					Validation: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple-no-funds-with-balance-querying",
			About: "simulates a simple ethSimulate transfer when account has no funds with querying balances before and after",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc2}: OverrideAccount{
								Code: getBalanceGetter(),
							},
						},
						Calls: []TransactionArgs{
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("f8b2cb4f000000000000000000000000c000000000000000000000000000000000000000"), // gets balance of c0
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("f8b2cb4f000000000000000000000000c100000000000000000000000000000000000000"), // gets balance of c1
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Value: *newRPCBalance(1000),
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("f8b2cb4f000000000000000000000000c000000000000000000000000000000000000000"), // gets balance of c0
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("f8b2cb4f000000000000000000000000c100000000000000000000000000000000000000"), // gets balance of c1
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Value: *newRPCBalance(1000),
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("f8b2cb4f000000000000000000000000c000000000000000000000000000000000000000"), // gets balance of c0
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("f8b2cb4f000000000000000000000000c100000000000000000000000000000000000000"), // gets balance of c1
							},
						},
					}},
					Validation:             false,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-check-that-balance-is-there-after-new-block",
			About: "checks that balances are kept to next block",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{
								Balance: newRPCBalance(10000),
							},
							common.Address{0xc2}: OverrideAccount{
								Code: getBalanceGetter(),
							},
						},
						Calls: []TransactionArgs{
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("f8b2cb4f000000000000000000000000c000000000000000000000000000000000000000"), // gets balance of c0
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("f8b2cb4f000000000000000000000000c100000000000000000000000000000000000000"), // gets balance of c1
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Value: *newRPCBalance(1000),
							},
						},
					}, {
						Calls: []TransactionArgs{
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("f8b2cb4f000000000000000000000000c000000000000000000000000000000000000000"), // gets balance of c0
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("f8b2cb4f000000000000000000000000c100000000000000000000000000000000000000"), // gets balance of c1
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Value: *newRPCBalance(1000),
							},
						},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple-no-funds-with-validation",
			About: "simulates a simple ethSimulate transfer when account has no funds with validation",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							Calls: []TransactionArgs{{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Value: *newRPCBalance(1000),
								Nonce: getUint64Ptr(0),
							}, {
								From:  &common.Address{0xc1},
								To:    &common.Address{0xc2},
								Value: *newRPCBalance(1000),
								Nonce: getUint64Ptr(1),
							}},
						},
					},
					Validation: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple-no-funds-with-validation-without-nonces",
			About: "simulates a simple ethSimulate transfer when account has no funds with validation. This should fail as the nonce is not set for the second transaction.",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							Calls: []TransactionArgs{{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Value: *newRPCBalance(1000),
								Nonce: getUint64Ptr(0),
							}, {
								From:  &common.Address{0xc1},
								To:    &common.Address{0xc2},
								Value: *newRPCBalance(1000),
							}},
						},
					},
					Validation: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple-send-from-contract",
			About: "Sending eth from contract",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(1000), Code: getEthForwarder()},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Value: *newRPCBalance(1000),
						}},
					}},
					TraceTransfers: true,
					Validation:     false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple-send-from-contract-no-balance",
			About: "Sending eth from contract without balance",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Code: getEthForwarder()},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Value: *newRPCBalance(1000),
						}},
					}},
					TraceTransfers: true,
					Validation:     false,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple-send-from-contract-with-validation",
			About: "Sending eth from contract with validation enabled",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(1000), Code: getEthForwarder()},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Value: *newRPCBalance(1000),
						}},
					}},
					TraceTransfers:         true,
					Validation:             true,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-transfer-over-BlockStateCalls",
			About: "simulates a transferring value over multiple BlockStateCalls",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(5000)},
						},
						Calls: []TransactionArgs{
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Value: *newRPCBalance(2000),
							}, {
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc3},
								Value: *newRPCBalance(2000),
							},
						},
					}, {
						StateOverrides: &StateOverride{
							{0xc3}: OverrideAccount{Balance: newRPCBalance(5000)},
						},
						Calls: []TransactionArgs{
							{
								From:  &common.Address{0xc1},
								To:    &common.Address{0xc2},
								Value: *newRPCBalance(1000),
							}, {
								From:  &common.Address{0xc3},
								To:    &common.Address{0xc2},
								Value: *newRPCBalance(1000),
							},
						},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-override-block-num",
			About: "simulates calls overriding the block num",
			Run: func(ctx context.Context, t *T) error {
				latestBlockNumber := t.chain.Head().Number().Int64()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						BlockOverrides: &BlockOverrides{
							Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 1)),
						},
						Calls: []TransactionArgs{
							{
								From: &common.Address{0xc0},
								Input: &hexutil.Bytes{
									0x43,             // NUMBER
									0x60, 0x00, 0x52, // MSTORE offset 0
									0x60, 0x20, 0x60, 0x00, 0xf3, // RETURN
								},
							},
						},
					}, {
						BlockOverrides: &BlockOverrides{
							Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 2)),
						},
						Calls: []TransactionArgs{{
							From: &common.Address{0xc1},
							Input: &hexutil.Bytes{
								0x43,             // NUMBER
								0x60, 0x00, 0x52, // MSTORE offset 0
								0x60, 0x20, 0x60, 0x00, 0xf3,
							},
						}},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-block-num-order-38020",
			About: "simulates calls with invalid block num order (-38020)",
			Run: func(ctx context.Context, t *T) error {
				latestBlockNumber := t.chain.Head().Number().Int64()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						BlockOverrides: &BlockOverrides{
							Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 100)),
						},
						Calls: []TransactionArgs{{
							From: &common.Address{0xc1},
							Input: &hexutil.Bytes{
								0x43,             // NUMBER
								0x60, 0x00, 0x52, // MSTORE offset 0
								0x60, 0x20, 0x60, 0x00, 0xf3, // RETURN
							},
						}},
					}, {
						BlockOverrides: &BlockOverrides{
							Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 90)),
						},
						Calls: []TransactionArgs{{
							From: &common.Address{0xc0},
							Input: &hexutil.Bytes{
								0x43,             // NUMBER
								0x60, 0x00, 0x52, // MSTORE offset 0
								0x60, 0x20, 0x60, 0x00, 0xf3, // RETURN
							},
						}},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-block-timestamp-order-38021",
			About: "Error: simulates calls with invalid timestamp order (-38021)",
			Run: func(ctx context.Context, t *T) error {
				latestBlockTime := hexutil.Uint64(t.chain.Head().Time())
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							BlockOverrides: &BlockOverrides{
								Time: getUint64Ptr(latestBlockTime + 12),
							},
						}, {
							BlockOverrides: &BlockOverrides{
								Time: getUint64Ptr(latestBlockTime + 11),
							},
						},
					},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-block-timestamp-non-increment",
			About: "Error: simulates calls with timestamp staying the same",
			Run: func(ctx context.Context, t *T) error {
				latestBlockTime := hexutil.Uint64(t.chain.Head().Time())
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							BlockOverrides: &BlockOverrides{
								Time: getUint64Ptr(latestBlockTime + 12),
							},
						}, {
							BlockOverrides: &BlockOverrides{
								Time: getUint64Ptr(latestBlockTime + 12),
							},
						},
					},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-block-timestamps-incrementing",
			About: "checks that you can set timestamp and increment it in next block",
			Run: func(ctx context.Context, t *T) error {
				latestBlockTime := hexutil.Uint64(t.chain.Head().Time())
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							BlockOverrides: &BlockOverrides{
								Time: getUint64Ptr(latestBlockTime + 11),
							},
						}, {
							BlockOverrides: &BlockOverrides{
								Time: getUint64Ptr(latestBlockTime + 12),
							},
						},
					},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-block-timestamp-auto-increment",
			About: "Error: simulates calls with timestamp incrementing over another",
			Run: func(ctx context.Context, t *T) error {
				latestBlockTime := hexutil.Uint64(t.chain.Head().Time())
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							BlockOverrides: &BlockOverrides{
								Time: getUint64Ptr(latestBlockTime + 11),
							},
						},
						{
							BlockOverrides: &BlockOverrides{},
						},
						{
							BlockOverrides: &BlockOverrides{
								Time: getUint64Ptr(latestBlockTime + 12),
							},
						},
						{
							BlockOverrides: &BlockOverrides{},
						},
					},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-set-read-storage",
			About: "simulates calls setting and reading from storage contract",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc2}: OverrideAccount{
								Code: hex2Bytes("608060405234801561001057600080fd5b50600436106100365760003560e01c80632e64cec11461003b5780636057361d14610059575b600080fd5b610043610075565b60405161005091906100d9565b60405180910390f35b610073600480360381019061006e919061009d565b61007e565b005b60008054905090565b8060008190555050565b60008135905061009781610103565b92915050565b6000602082840312156100b3576100b26100fe565b5b60006100c184828501610088565b91505092915050565b6100d3816100f4565b82525050565b60006020820190506100ee60008301846100ca565b92915050565b6000819050919050565b600080fd5b61010c816100f4565b811461011757600080fd5b5056fea2646970667358221220404e37f487a89a932dca5e77faaf6ca2de3b991f93d230604b1b8daaef64766264736f6c63430008070033"),
							},
						},
						Calls: []TransactionArgs{{
							// Set value to 5
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc2},
							Input: hex2Bytes("6057361d0000000000000000000000000000000000000000000000000000000000000005"),
						}, {
							// Read value
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc2},
							Input: hex2Bytes("2e64cec1"),
						},
						},
					}},
				}
				res := make([]interface{}, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name: "ethSimulate-receipts-equal-hash",
			About: `two calls in one block that differ only in the sender have the same transaction hash. The receipt of each
call, and the logs of its call result, hold only the logs of that call. The second request changes the gas limit of
the second call, so the hashes differ, and gives the same receiptsRoot and logsBloom.`,
			Run: func(ctx context.Context, t *T) error {
				return simulateReceiptsEqualHash(ctx, t, func(first, last TransactionArgs) []CallBatch {
					return []CallBatch{{Calls: []TransactionArgs{first, last}}}
				})
			},
		},
		{
			Name: "ethSimulate-receipts-equal-hash-two-blocks",
			About: `two calls in two blocks that differ only in the sender have the same transaction hash. The receipt of each
call, and the logs of its call result, hold only the logs of that call. The second request changes the gas limit of
the second call, so the hashes differ, and gives the same receiptsRoot and logsBloom in each block.`,
			Run: func(ctx context.Context, t *T) error {
				return simulateReceiptsEqualHash(ctx, t, func(first, last TransactionArgs) []CallBatch {
					return []CallBatch{{Calls: []TransactionArgs{first}}, {Calls: []TransactionArgs{last}}}
				})
			},
		},
		{
			Name:  "ethSimulate-logs",
			About: "simulates calls with logs",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc2}: OverrideAccount{
								// Yul Code:
								// object "Test" {
								//    code {
								//        let hash:u256 := 0xffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff
								//        log1(0, 0, hash)
								//        return (0, 0)
								//    }
								// }
								Code: hex2Bytes("7fffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff80600080a1600080f3"),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc2},
							Input: hex2Bytes("6057361d0000000000000000000000000000000000000000000000000000000000000005"),
						}},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-blockhash-simple",
			About: "gets blockhash of block 1 (included in original chain)",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc2}: OverrideAccount{
								Code: blockHashCallerByteCode(),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc2},
							Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000001"),
						}},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				if len(res[0].Calls) != 1 {
					return fmt.Errorf("unexpected number of call results (have: %d, want: %d)", len(res[0].Calls), 1)
				}
				if err := checkBlockHash(common.BytesToHash(res[0].Calls[0].ReturnData), t.chain.GetBlock(1).Hash()); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-blockhash-complex",
			About: "gets blockhash of simulated block",
			Run: func(ctx context.Context, t *T) error {
				latestBlockNumber := t.chain.Head().Number().Int64()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{
								Balance: newRPCBalance(2000000),
							},
							common.Address{0xc2}: OverrideAccount{
								Code: blockHashDeltaCallerByteCode(),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc2},
							Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000001"),
						}},
					}, {
						BlockOverrides: &BlockOverrides{
							Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 30)),
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc2},
							Input: hex2Bytes("ee82ac5e000000000000000000000000000000000000000000000000000000000000000f"),
						}},
					}, {
						BlockOverrides: &BlockOverrides{
							Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 40)),
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc2},
							Input: hex2Bytes("ee82ac5e000000000000000000000000000000000000000000000000000000000000001d"),
						}},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-blockhash-start-before-head",
			About: "gets blockhash of simulated block",
			Run: func(ctx context.Context, t *T) error {
				latestBlockNumber := t.chain.Head().Number().Int64()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{
								Balance: newRPCBalance(2000000),
							},
							common.Address{0xc2}: OverrideAccount{
								Code: blockHashDeltaCallerByteCode(),
							},
						},
						BlockOverrides: &BlockOverrides{
							Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 5)),
						},
						Calls: []TransactionArgs{
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000001"),
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000002"),
							},
						},
					}, {
						BlockOverrides: &BlockOverrides{
							Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 6)),
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc2},
							Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000013"),
						}},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-empty-with-block-num-set-firstblock",
			About: "set block number otherwise empty",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, (*hexutil.Big)(big.NewInt(1)))
				return nil
			},
		},
		{
			Name:  "ethSimulate-empty-on-genesis",
			About: "simulates an empty block on top of the genesis block, whose extraData is not empty",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, (*hexutil.Big)(big.NewInt(0)))
				return nil
			},
		},
		{
			Name:  "ethSimulate-empty-with-block-num-set-minusone",
			About: "set block number otherwise empty with latest - 1",
			Run: func(ctx context.Context, t *T) error {
				latestBlockNumber := t.chain.Head().Number().Int64()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, (*hexutil.Big)(big.NewInt(latestBlockNumber-1)))
				return nil
			},
		},
		{
			Name:  "ethSimulate-empty-with-block-num-set-current",
			About: "set block number otherwise empty with latest",
			Run: func(ctx context.Context, t *T) error {
				latestBlockNumber := t.chain.Head().Number().Int64()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, (*hexutil.Big)(big.NewInt(latestBlockNumber)))
				return nil
			},
		},
		{
			Name:  "ethSimulate-empty-with-block-num-set-plus1",
			About: "set block number otherwise empty with latest + 1",
			Run: func(ctx context.Context, t *T) error {
				latestBlockNumber := t.chain.Head().Number().Int64()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, (*hexutil.Big)(big.NewInt(latestBlockNumber+1)))
				return nil
			},
		},
		{
			Name:  "ethSimulate-self-destructing-state-override",
			About: "when selfdestructing a state override, the state override should go away",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc2}: OverrideAccount{
								Code: selfDestructor(),
							},
							common.Address{0xc3}: OverrideAccount{
								Code: getCode(),
							},
						},
					}, {
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc3},
							Input: hex2Bytes("dce4a447000000000000000000000000c200000000000000000000000000000000000000"), //at(0xc2)
						}},
					}, {
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc2},
							Input: hex2Bytes("83197ef0"), //destroy()
						}},
					}, {
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc3},
							Input: hex2Bytes("dce4a447000000000000000000000000c200000000000000000000000000000000000000"), //at(0xc2)
						}},
					}, {
						StateOverrides: &StateOverride{
							common.Address{0xc2}: OverrideAccount{
								Code: selfDestructor(),
							},
						},
					}, {
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc3},
							Input: hex2Bytes("dce4a447000000000000000000000000c200000000000000000000000000000000000000"), //at(0xc2)
						}},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-run-out-of-gas-in-block-38015",
			About: "we should get out of gas error if a block consumes too much gas (-38015)",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{
								Balance: newRPCBalance(2000000),
							},
							common.Address{0xc2}: OverrideAccount{
								Code: gasSpender(),
							},
						},
						BlockOverrides: &BlockOverrides{
							GasLimit: getUint64Ptr(1500000),
						},
					}, {
						Calls: []TransactionArgs{
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("815b8ab400000000000000000000000000000000000000000000000000000000000f4240"), //spendGas(1000000)
							},
							{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("815b8ab400000000000000000000000000000000000000000000000000000000000f4240"), //spendGas(1000000)
							},
						}},
					},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-run-gas-spending",
			About: "spend a lot gas in separate blocks",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{
									Balance: newRPCBalance(2000000),
								},
								common.Address{0xc2}: OverrideAccount{
									Code: gasSpender(),
								},
							},
							BlockOverrides: &BlockOverrides{
								GasLimit: getUint64Ptr(1500000),
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("815b8ab40000000000000000000000000000000000000000000000000000000000000000"), //spendGas(0)
								},
							},
						},
						{
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("815b8ab40000000000000000000000000000000000000000000000000000000000000000"), //spendGas(0)
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("815b8ab400000000000000000000000000000000000000000000000000000000000f4240"), //spendGas(1000000)
								},
							},
						},
						{
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("815b8ab40000000000000000000000000000000000000000000000000000000000000000"), //spendGas(0)
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("815b8ab400000000000000000000000000000000000000000000000000000000000f4240"), //spendGas(1000000)
								},
							},
						},
					},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-eth-send-should-produce-logs",
			About: "when sending eth we should get ETH logs when traceTransfers is set",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000)},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Value: *newRPCBalance(1000),
						}},
					}},
					TraceTransfers: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				if len(res[0].Calls[0].Logs) != 1 {
					return fmt.Errorf("unexpected number of logs (have: %d, want: %d, the EIP-7708 transfer log replaces the simulated one)", len(res[0].Calls[0].Logs), 1)
				}
				if got := res[0].Calls[0].Logs[0].Address; got != ethTransferLogAddress {
					return fmt.Errorf("unexpected log address (have: %s, want: %s)", got, ethTransferLogAddress)
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-override-address-twice",
			About: "override address twice",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000)},
							common.Address{0xc0}: OverrideAccount{Code: getRevertingContract()},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Value: *newRPCBalance(1000),
						}},
					}},
					TraceTransfers: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-empty-calls-and-overrides-ethSimulate",
			About: "ethSimulate with state overrides and calls but they are empty",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{},
							Calls:          []TransactionArgs{{}},
						},
						{
							StateOverrides: &StateOverride{},
							Calls:          []TransactionArgs{{}},
						},
					},
					TraceTransfers: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-override-address-twice-in-separate-BlockStateCalls",
			About: "override address twice in separate BlockStateCalls",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000)},
							},
							Calls: []TransactionArgs{{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Value: *newRPCBalance(1000),
							}},
						},
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000)},
							},
							Calls: []TransactionArgs{{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Value: *newRPCBalance(1000),
							}},
						},
					},
					TraceTransfers: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-eth-send-should-not-produce-logs-on-revert",
			About: "we should not be producing eth logs if the transaction reverts and ETH is not sent",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000)},
							common.Address{0xc1}: OverrideAccount{Code: getRevertingContract()},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Value: *newRPCBalance(1000),
						}},
					}},
					TraceTransfers:         true,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				if len(res[0].Calls[0].Logs) != 0 {
					return fmt.Errorf("unexpected number of logs (have: %d, want: %d)", len(res[0].Calls[0].Logs), 0)
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-eth-send-should-produce-more-logs-on-forward",
			About: "we should be getting more logs if eth is forwarded",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000)},
							common.Address{0xc1}: OverrideAccount{Code: getEthForwarder()},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Value: *newRPCBalance(1000),
							// forward(0xc2); must not target a precompile: the 2300 gas send stipend can't cover P256VERIFY (0x100 since Osaka)
							Input: hex2Bytes("4b64e49200000000000000000000000000000000000000000000000000000000000000c2"),
						}},
					}},
					TraceTransfers: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				if len(res[0].Calls[0].Logs) != 2 {
					return fmt.Errorf("unexpected number of logs (have: %d, want: %d, one EIP-7708 transfer log per hop)", len(res[0].Calls[0].Logs), 2)
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-eth-send-should-produce-no-logs-on-forward-revert",
			About: "we should be getting no logs if eth is forwarded but then the tx reverts",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000)},
							common.Address{0xc1}: OverrideAccount{Code: getEthForwarder()},
							common.Address{0xc2}: OverrideAccount{Code: getRevertingContract()},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Value: *newRPCBalance(1000),
							Input: hex2Bytes("4b64e492c200000000000000000000000000000000000000000000000000000000000000"), //foward(0xc2)
						}},
					}},
					TraceTransfers: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				if len(res[0].Calls[0].Logs) != 0 {
					return fmt.Errorf("unexpected number of logs (have: %d, want: %d)", len(res[0].Calls[0].Logs), 0)
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-eth-send-should-not-produce-logs-by-default",
			About: "when sending eth we should not get simulated ETH transfer logs by default",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000)},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Value: *newRPCBalance(1000),
						}},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				if len(res[0].Calls[0].Logs) != 1 {
					return fmt.Errorf("unexpected number of logs (have: %d, want: %d, the EIP-7708 transfer log)", len(res[0].Calls[0].Logs), 1)
				}
				if got := res[0].Calls[0].Logs[0].Address; got != ethTransferLogAddress {
					return fmt.Errorf("unexpected log address (have: %s, want: %s, simulated transfer logs must be off by default)", got, ethTransferLogAddress)
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-transaction-too-low-nonce-38010",
			About: "Error: Nonce too low (-38010)",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Nonce: getUint64Ptr(10)},
						},
						Calls: []TransactionArgs{{
							Nonce: getUint64Ptr(0),
							From:  &common.Address{0xc1},
							To:    &common.Address{0xc1},
						}},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-transaction-too-high-nonce",
			About: "Error: Nonce too high",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						Calls: []TransactionArgs{{
							Nonce: getUint64Ptr(100),
							From:  &common.Address{0xc1},
							To:    &common.Address{0xc1},
						}},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-basefee-too-low-with-validation-38012",
			About: "Error: BaseFeePerGas too low with validation (-38012)",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000)},
						},
						BlockOverrides: &BlockOverrides{
							BaseFeePerGas: (*hexutil.Big)(big.NewInt(10)),
						},
						Calls: []TransactionArgs{{
							From:                 &common.Address{0xc0},
							To:                   &common.Address{0xc1},
							MaxFeePerGas:         (*hexutil.Big)(big.NewInt(0)),
							MaxPriorityFeePerGas: (*hexutil.Big)(big.NewInt(0)),
						}},
					}},
					Validation: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-basefee-too-low-without-validation-38012",
			About: "Error: BaseFeePerGas too low with no validation (-38012)",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000)},
						},
						BlockOverrides: &BlockOverrides{
							BaseFeePerGas: (*hexutil.Big)(big.NewInt(10)),
						},
						Calls: []TransactionArgs{{
							From:                 &common.Address{0xc1},
							To:                   &common.Address{0xc1},
							MaxFeePerGas:         (*hexutil.Big)(big.NewInt(0)),
							MaxPriorityFeePerGas: (*hexutil.Big)(big.NewInt(0)),
						}},
					}},
					Validation: false,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-basefee-too-low-without-validation-38012-without-basefee-override",
			About: "tries to send transaction with zero basefee",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						Calls: []TransactionArgs{{
							From:                 &common.Address{0xc1},
							To:                   &common.Address{0xc1},
							MaxFeePerGas:         (*hexutil.Big)(big.NewInt(0)),
							MaxPriorityFeePerGas: (*hexutil.Big)(big.NewInt(0)),
						}},
					}},
					Validation: false,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-instrict-gas-38013",
			About: "Error: Not enough gas provided to pay for intrinsic gas (-38013)",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						Calls: []TransactionArgs{{
							From: &common.Address{0xc1},
							To:   &common.Address{0xc1},
							Gas:  getUint64Ptr(0),
						}},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-gas-fees-and-value-error-38014",
			About: "Error: Insufficient funds to pay for gas fees and value (-38014)",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Value: *newRPCBalance(1000),
						}},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-gas-fees-and-value-error-38014-with-validation",
			About: "Error: Insufficient funds to pay for gas fees and value (-38014) with validation",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Value: *newRPCBalance(1000),
						}},
					}},
					Validation: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-move-to-address-itself-reference-38022",
			About: "Error: MovePrecompileToAddress referenced itself in replacement (-38022)",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(200000)},
							common.Address{0xc1}: OverrideAccount{MovePrecompileToAddress: &common.Address{0xc1}},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Value: *newRPCBalance(1),
						}},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-move-two-non-precompiles-accounts-to-same",
			About: "Move two non-precompiles to same adddress",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0x1}: OverrideAccount{
								MovePrecompileToAddress: &common.Address{0xc2},
							},
							common.Address{0x2}: OverrideAccount{
								MovePrecompileToAddress: &common.Address{0xc2},
							},
						},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-move-two-accounts-to-same-38023",
			About: "Move two accounts to the same destination (-38023)",
			Run: func(ctx context.Context, t *T) error {
				ecRecoverAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000001"))
				keccakAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000002"))
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							ecRecoverAddress: OverrideAccount{
								MovePrecompileToAddress: &common.Address{0xc2},
							},
							keccakAddress: OverrideAccount{
								MovePrecompileToAddress: &common.Address{0xc2},
							},
						},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-try-to-move-non-precompile",
			About: "try to move non-precompile",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Nonce: getUint64Ptr(5)},
							},
						}, {
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{MovePrecompileToAddress: &common.Address{0xc1}},
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc0},
									Nonce: getUint64Ptr(0),
								},
								{
									From:  &common.Address{0xc1},
									To:    &common.Address{0xc1},
									Nonce: getUint64Ptr(5),
								},
							},
						},
					},
					Validation: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-make-call-with-future-block",
			About: "start ethSimulate with future block",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							Calls: []TransactionArgs{{
								From: &common.Address{0xc0},
								To:   &common.Address{0xc0},
							}},
						},
					},
					Validation: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "0x111")
				return nil
			},
		},
		{
			Name:  "ethSimulate-check-that-nonce-increases",
			About: "check that nonce increases",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(20000000000)},
							},
							BlockOverrides: &BlockOverrides{
								BaseFeePerGas: (*hexutil.Big)(big.NewInt(9)),
							},
							Calls: []TransactionArgs{
								{
									From:         &common.Address{0xc0},
									To:           &common.Address{0xc0},
									Nonce:        getUint64Ptr(0),
									MaxFeePerGas: (*hexutil.Big)(big.NewInt(15)),
								},
								{
									From:         &common.Address{0xc0},
									To:           &common.Address{0xc0},
									Nonce:        getUint64Ptr(1),
									MaxFeePerGas: (*hexutil.Big)(big.NewInt(15)),
								},
								{
									From:         &common.Address{0xc0},
									To:           &common.Address{0xc0},
									Nonce:        getUint64Ptr(2),
									MaxFeePerGas: (*hexutil.Big)(big.NewInt(15)),
								},
							},
						},
					},
					Validation: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-check-invalid-nonce",
			About: "check that nonce cannot decrease",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							BlockOverrides: &BlockOverrides{
								BaseFeePerGas: (*hexutil.Big)(big.NewInt(1)),
							},
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(20000)},
							},
						}, {
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc0},
									Nonce: getUint64Ptr(0),
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc0},
									Nonce: getUint64Ptr(1),
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc0},
									Nonce: getUint64Ptr(0),
								},
							},
						},
					},
					Validation: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-override-all-in-BlockStateCalls",
			About: "override all values in block and see that they are set in return value",
			Run: func(ctx context.Context, t *T) error {
				latestBlockTime := hexutil.Uint64(t.chain.Head().Time())
				latestBlockNumber := t.chain.Head().Number().Int64()
				feeRecipient := common.Address{0xc2}
				randDao := common.Hash{0xc3}
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						BlockOverrides: &BlockOverrides{
							Number:        (*hexutil.Big)(big.NewInt(latestBlockNumber + 10)),
							Time:          getUint64Ptr(latestBlockTime + 121),
							GasLimit:      getUint64Ptr(1004),
							FeeRecipient:  &feeRecipient,
							PrevRandao:    &randDao,
							BaseFeePerGas: (*hexutil.Big)(big.NewInt(1007)),
						},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-move-ecrecover-and-call",
			About: "move ecrecover and try calling it",
			Run: func(ctx context.Context, t *T) error {
				ecRecoverAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000001"))
				ecRecoverMovedToAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000123456"))
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						Calls: []TransactionArgs{ // just call ecrecover normally
							{ // call with invalid params, should fail (resolve to 0x0)
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("4554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554480000000000000000000000000000000000000000000000000000000000"),
							},
							{ // call with valid params, should resolve to 0xb11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
						},
					}, {
						StateOverrides: &StateOverride{ // move ecRecover and call it in new address
							ecRecoverAddress: OverrideAccount{
								MovePrecompileToAddress: &ecRecoverMovedToAddress,
							},
						},
						Calls: []TransactionArgs{
							{ // call with invalid params, should fail (resolve to 0x0)
								From:  &common.Address{0xc1},
								To:    &ecRecoverMovedToAddress,
								Input: hex2Bytes("4554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554480000000000000000000000000000000000000000000000000000000000"),
							},
							{ // call with valid params, should resolve to 0xb11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a
								From:  &common.Address{0xc1},
								To:    &ecRecoverMovedToAddress,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
							{ // call with valid params, the old address, should fail as it was moved
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
						},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				if len(res[0].Calls) != len(params.BlockStateCalls[0].Calls) {
					return fmt.Errorf("unexpected number of call results (have: %d, want: %d)", len(res[0].Calls), len(params.BlockStateCalls[0].Calls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-move-ecrecover-twice-and-call",
			About: "move ecrecover and try calling it, then move it again and call it",
			Run: func(ctx context.Context, t *T) error {
				ecRecoverAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000001"))
				ecRecoverMovedToAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000123456"))
				ecRecoverMovedToAddress2 := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000123457"))
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						Calls: []TransactionArgs{ // just call ecrecover normally
							{ // call with invalid params, should fail (resolve to 0x0)
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("4554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554480000000000000000000000000000000000000000000000000000000000"),
							},
							{ // call with valid params, should resolve to 0xb11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
						},
					}, {
						StateOverrides: &StateOverride{ // move ecRecover and call it in new address
							ecRecoverAddress: OverrideAccount{
								MovePrecompileToAddress: &ecRecoverMovedToAddress,
							},
						},
						Calls: []TransactionArgs{
							{ // call with invalid params, should fail (resolve to 0x0)
								From:  &common.Address{0xc1},
								To:    &ecRecoverMovedToAddress,
								Input: hex2Bytes("4554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554480000000000000000000000000000000000000000000000000000000000"),
							},
							{ // call with valid params, should resolve to 0xb11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a
								From:  &common.Address{0xc1},
								To:    &ecRecoverMovedToAddress,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
							{ // call with valid params, the old address, should fail as it was moved
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
						},
					}, {
						StateOverrides: &StateOverride{ // move ecRecover and call it in new address
							ecRecoverAddress: OverrideAccount{
								MovePrecompileToAddress: &ecRecoverMovedToAddress2,
							},
						},
						Calls: []TransactionArgs{
							{ // call with invalid params, should fail (resolve to 0x0)
								From:  &common.Address{0xc1},
								To:    &ecRecoverMovedToAddress,
								Input: hex2Bytes("4554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554480000000000000000000000000000000000000000000000000000000000"),
							},
							{ // call with valid params, should resolve to 0xb11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a
								From:  &common.Address{0xc1},
								To:    &ecRecoverMovedToAddress,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
							{ // call with valid params, the old address, should fail as it was moved
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
							{ // call with valid params, should resolve to 0xb11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a
								From:  &common.Address{0xc1},
								To:    &ecRecoverMovedToAddress2,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
						},
					}},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-override-ecrecover",
			About: "override ecrecover",
			Run: func(ctx context.Context, t *T) error {
				ecRecoverAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000001"))
				ecRecoverMovedToAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000123456"))
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							ecRecoverAddress: OverrideAccount{
								Code:                    getEcRecoverOverride(),
								MovePrecompileToAddress: &ecRecoverMovedToAddress,
							},
							common.Address{0xc1}: OverrideAccount{Balance: newRPCBalance(200000)},
						},
						Calls: []TransactionArgs{
							{ // call with invalid params, should fail (resolve to 0x0)
								From:  &common.Address{0xc1},
								To:    &ecRecoverMovedToAddress,
								Input: hex2Bytes("4554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554480000000000000000000000000000000000000000000000000000000000"),
							},
							{ // call with valid params, should resolve to 0xb11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a
								From:  &common.Address{0xc1},
								To:    &ecRecoverMovedToAddress,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
							{ // add override
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("c00692604554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554480000000000000000000000000000000000000000000000000000000000000000000000000000000000d8da6bf26964af9d7eed9e03e53415d37aa96045"),
							},
							{ // now it should resolve to 0xd8dA6BF26964aF9D7eEd9e03E53415D37aA96045
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("4554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554480000000000000000000000000000000000000000000000000000000000"),
							},
							{ // call with valid params, should resolve to 0xb11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
							{ // call with new invalid params, should fail (resolve to 0x0)
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("4554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554490000000000000000000000000000000000000000000000000000000000"),
							},
						},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				if len(res[0].Calls) != len(params.BlockStateCalls[0].Calls) {
					return fmt.Errorf("unexpected number of call results (have: %d, want: %d)", len(res[0].Calls), len(params.BlockStateCalls[0].Calls))
				}
				zeroAddr := common.Address{0x0}
				if common.BytesToAddress(res[0].Calls[0].ReturnData) != zeroAddr {
					return fmt.Errorf("unexpected ReturnData (have: %d, want: %d)", common.BytesToAddress(res[0].Calls[0].ReturnData), zeroAddr)
				}
				successReturn := common.BytesToAddress(*hex2Bytes("b11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a"))
				if common.BytesToAddress(res[0].Calls[1].ReturnData) != successReturn {
					return fmt.Errorf("unexpected calls 1 ReturnData (have: %d, want: %d)", common.BytesToAddress(res[0].Calls[1].ReturnData), successReturn)
				}
				vitalikReturn := common.BytesToAddress(*hex2Bytes("d8dA6BF26964aF9D7eEd9e03E53415D37aA96045"))
				if common.BytesToAddress(res[0].Calls[3].ReturnData) != vitalikReturn {
					return fmt.Errorf("unexpected calls 3 ReturnData (have: %d, want: %d)", common.BytesToAddress(res[0].Calls[3].ReturnData), vitalikReturn)
				}
				if common.BytesToAddress(res[0].Calls[4].ReturnData) != successReturn {
					return fmt.Errorf("unexpected calls 4 ReturnData (have: %d, want: %d)", common.BytesToAddress(res[0].Calls[4].ReturnData), successReturn)
				}
				if common.BytesToAddress(res[0].Calls[5].ReturnData) != zeroAddr {
					return fmt.Errorf("unexpected calls 5 ReturnData (have: %d, want: %d)", common.BytesToAddress(res[0].Calls[5].ReturnData), zeroAddr)
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-override-sha256",
			About: "override sha256 precompile",
			Run: func(ctx context.Context, t *T) error {
				sha256Address := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000002"))
				sha256MovedToAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000123456"))
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							sha256Address: OverrideAccount{
								Code:                    hex2Bytes(""),
								MovePrecompileToAddress: &sha256MovedToAddress,
							},
						},
						Calls: []TransactionArgs{
							{
								From:  &common.Address{0xc0},
								To:    &sha256MovedToAddress,
								Input: hex2Bytes("1234"),
							},
							{
								From:  &common.Address{0xc0},
								To:    &sha256Address,
								Input: hex2Bytes("1234"),
							},
						},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-two-blocks-with-complete-eth-sends",
			About: "two blocks with eth sends",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						BlockOverrides: &BlockOverrides{
							BaseFeePerGas: (*hexutil.Big)(big.NewInt(10)),
						},
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(900001000)},
							common.Address{0xc1}: OverrideAccount{Balance: newRPCBalance(900002000)},
							// post-Amsterdam, creating 0xc2... would cost state gas beyond the 21000 limit
							common.Address{0xc2}: OverrideAccount{Balance: newRPCBalance(900003000)},
						},
						Calls: []TransactionArgs{
							{
								From:                 &common.Address{0xc0},
								To:                   &common.Address{0xc1},
								Input:                hex2Bytes(""),
								Gas:                  getUint64Ptr(21000),
								MaxFeePerGas:         *newRPCBalance(20),
								MaxPriorityFeePerGas: *newRPCBalance(1),
								MaxFeePerBlobGas:     *newRPCBalance(0),
								Value:                *newRPCBalance(101),
								Nonce:                getUint64Ptr(0),
							},
							{
								From:                 &common.Address{0xc0},
								To:                   &common.Address{0xc1},
								Input:                hex2Bytes(""),
								Gas:                  getUint64Ptr(21000),
								MaxFeePerGas:         *newRPCBalance(20),
								MaxPriorityFeePerGas: *newRPCBalance(1),
								MaxFeePerBlobGas:     *newRPCBalance(0),
								Value:                *newRPCBalance(102),
								Nonce:                getUint64Ptr(1),
							},
							{
								From:                 &common.Address{0xc0},
								To:                   &common.Address{0xc1},
								Input:                hex2Bytes(""),
								Gas:                  getUint64Ptr(21000),
								MaxFeePerGas:         *newRPCBalance(20),
								MaxPriorityFeePerGas: *newRPCBalance(1),
								MaxFeePerBlobGas:     *newRPCBalance(0),
								Value:                *newRPCBalance(103),
								Nonce:                getUint64Ptr(2),
							},
							{
								From:                 &common.Address{0xc0},
								To:                   &common.Address{0xc1},
								Input:                hex2Bytes(""),
								Gas:                  getUint64Ptr(21000),
								MaxFeePerGas:         *newRPCBalance(20),
								MaxPriorityFeePerGas: *newRPCBalance(1),
								MaxFeePerBlobGas:     *newRPCBalance(0),
								Value:                *newRPCBalance(104),
								Nonce:                getUint64Ptr(3),
							},
							{
								From:                 &common.Address{0xc0},
								To:                   &common.Address{0xc1},
								Input:                hex2Bytes(""),
								Gas:                  getUint64Ptr(21000),
								MaxFeePerGas:         *newRPCBalance(20),
								MaxPriorityFeePerGas: *newRPCBalance(1),
								MaxFeePerBlobGas:     *newRPCBalance(0),
								Value:                *newRPCBalance(105),
								Nonce:                getUint64Ptr(4),
							},
							{
								From:                 &common.Address{0xc0},
								To:                   &common.Address{0xc1},
								Input:                hex2Bytes(""),
								Gas:                  getUint64Ptr(21000),
								MaxFeePerGas:         *newRPCBalance(20),
								MaxPriorityFeePerGas: *newRPCBalance(1),
								MaxFeePerBlobGas:     *newRPCBalance(0),
								Value:                *newRPCBalance(106),
								Nonce:                getUint64Ptr(5),
							},
							{
								From:                 &common.Address{0xc1},
								To:                   &common.Address{0xc2},
								Input:                hex2Bytes(""),
								Gas:                  getUint64Ptr(21000),
								MaxFeePerGas:         *newRPCBalance(20),
								MaxPriorityFeePerGas: *newRPCBalance(1),
								MaxFeePerBlobGas:     *newRPCBalance(0),
								Value:                *newRPCBalance(106),
								Nonce:                getUint64Ptr(0),
							},
						},
					},
						{
							Calls: []TransactionArgs{
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(20),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(101),
									Nonce:                getUint64Ptr(6),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(20),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(102),
									Nonce:                getUint64Ptr(7),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(20),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(103),
									Nonce:                getUint64Ptr(8),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(20),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(104),
									Nonce:                getUint64Ptr(9),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(20),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(105),
									Nonce:                getUint64Ptr(10),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(20),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(106),
									Nonce:                getUint64Ptr(11),
								},
								{
									From:                 &common.Address{0xc1},
									To:                   &common.Address{0xc2},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(20),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(106),
									Nonce:                getUint64Ptr(1),
								},
							},
						}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-override-precompile-code-without-move",
			About: "override the code of a precompile without moving it; the new code runs instead of the precompile",
			Run: func(ctx context.Context, t *T) error {
				identityAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000004"))
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							identityAddress: OverrideAccount{
								// PUSH1 0x2a PUSH1 0 MSTORE PUSH1 0x20 PUSH1 0 RETURN
								Code: hex2Bytes("602a60005260206000f3"),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &identityAddress,
							Input: hex2Bytes("1234"),
						}},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-override-identity",
			About: "override identity precompile",
			Run: func(ctx context.Context, t *T) error {
				identityAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000004"))
				identityMovedToAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000123456"))
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							identityAddress: OverrideAccount{
								Code:                    hex2Bytes(""),
								MovePrecompileToAddress: &identityMovedToAddress,
							},
						},
						Calls: []TransactionArgs{
							{
								From:  &common.Address{0xc0},
								To:    &identityMovedToAddress,
								Input: hex2Bytes("1234"),
							},
							{
								From:  &common.Address{0xc0},
								To:    &identityAddress,
								Input: hex2Bytes("1234"),
							},
						},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-precompile-is-sending-transaction",
			About: "send transaction from a precompile",
			Run: func(ctx context.Context, t *T) error {
				identityAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000004"))
				sha256Address := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000002"))
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						Calls: []TransactionArgs{
							{
								From:  &identityAddress,
								To:    &sha256Address,
								Input: hex2Bytes("1234"),
							},
						},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple-state-diff",
			About: "override one state variable with statediff",
			Run: func(ctx context.Context, t *T) error {
				stateChanges := make(map[common.Hash]common.Hash)
				stateChanges[common.BytesToHash(*hex2Bytes("0000000000000000000000000000000000000000000000000000000000000000"))] = common.Hash{0x12} //slot 0 -> 0x12
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{
									Balance: newRPCBalance(2000),
								},
								common.Address{0xc1}: OverrideAccount{
									Code: getStorageTester(),
								},
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("7b8d56e300000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000001"), // set storage slot 0 -> 1
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("7b8d56e300000000000000000000000000000000000000000000000000000000000000010000000000000000000000000000000000000000000000000000000000000002"), // set storage slot 1 -> 2
								},
							},
						},
						{
							StateOverrides: &StateOverride{
								common.Address{0xc1}: OverrideAccount{
									StateDiff: &stateChanges, // state diff override
								},
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("0ff4c9160000000000000000000000000000000000000000000000000000000000000000"), // gets storage slot 0, should be 0x12 as overrided
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("0ff4c9160000000000000000000000000000000000000000000000000000000000000001"), // gets storage slot 1, should be 2
								},
							},
						},
					},
					TraceTransfers: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-simple-state",
			About: "override one state variable with state",
			Run: func(ctx context.Context, t *T) error {
				stateChanges := make(map[common.Hash]common.Hash)
				stateChanges[common.BytesToHash(*hex2Bytes("0000000000000000000000000000000000000000000000000000000000000000"))] = common.Hash{0x12} //slot 0 -> 0x12
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{
									Balance: newRPCBalance(2000),
								},
								common.Address{0xc1}: OverrideAccount{
									Code: getStorageTester(),
								},
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("7b8d56e300000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000001"), // set storage slot 0 -> 1
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("7b8d56e300000000000000000000000000000000000000000000000000000000000000010000000000000000000000000000000000000000000000000000000000000002"), // set storage slot 1 -> 2
								},
							},
						},
						{
							StateOverrides: &StateOverride{
								common.Address{0xc1}: OverrideAccount{
									State: &stateChanges, // full state override, wipes all other slots
								},
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("0ff4c9160000000000000000000000000000000000000000000000000000000000000000"), // gets storage slot 0, should be 0x12 as overrided
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("0ff4c9160000000000000000000000000000000000000000000000000000000000000001"), // gets storage slot 1, should be 0
								},
							},
						},
					},
					TraceTransfers:         true,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-override-storage-slots",
			About: "override storage slots",
			Run: func(ctx context.Context, t *T) error {
				stateChanges := make(map[common.Hash]common.Hash)
				stateChanges[common.BytesToHash(*hex2Bytes("0000000000000000000000000000000000000000000000000000000000000000"))] = common.Hash{0x12} //slot 0 -> 0x12
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{
									Balance: newRPCBalance(2000),
								},
								common.Address{0xc1}: OverrideAccount{
									Code: getStorageTester(),
								},
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("7b8d56e300000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000001"), // set storage slot 0 -> 1
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("7b8d56e300000000000000000000000000000000000000000000000000000000000000010000000000000000000000000000000000000000000000000000000000000002"), // set storage slot 1 -> 2
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("0ff4c9160000000000000000000000000000000000000000000000000000000000000000"), // gets storage slot 0, should be 1
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("0ff4c9160000000000000000000000000000000000000000000000000000000000000001"), // gets storage slot 1, should be 2
								},
							},
						},
						{
							StateOverrides: &StateOverride{
								common.Address{0xc1}: OverrideAccount{
									StateDiff: &stateChanges, // state diff override
								},
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("0ff4c9160000000000000000000000000000000000000000000000000000000000000000"), // gets storage slot 0, should be 0x12 as overrided
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("0ff4c9160000000000000000000000000000000000000000000000000000000000000001"), // gets storage slot 1, should be 2
								},
							},
						},
						{
							StateOverrides: &StateOverride{
								common.Address{0xc1}: OverrideAccount{
									State: &stateChanges, // whole state override
								},
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("0ff4c9160000000000000000000000000000000000000000000000000000000000000000"), // gets storage slot 0, should be 0x12 as overrided
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("0ff4c9160000000000000000000000000000000000000000000000000000000000000001"), // gets storage slot 1, should be 0 as the whole storage was replaced
								},
							},
						},
					},
					TraceTransfers:         true,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				if res[0].Calls[2].ReturnData.String() != "0x0000000000000000000000000000000000000000000000000000000000000001" {
					return fmt.Errorf("unexpected call result (res[0].Calls[2]) (have: %s, want: %s)", res[0].Calls[2].ReturnData.String(), "0x0000000000000000000000000000000000000000000000000000000000000001")
				}
				if res[0].Calls[3].ReturnData.String() != "0x0000000000000000000000000000000000000000000000000000000000000002" {
					return fmt.Errorf("unexpected call result (res[0].Calls[3]) (have: %s, want: %s)", res[0].Calls[3].ReturnData.String(), "0x0000000000000000000000000000000000000000000000000000000000000002")
				}

				if res[1].Calls[0].ReturnData.String() != "0x1200000000000000000000000000000000000000000000000000000000000000" {
					return fmt.Errorf("unexpected call result (res[1].Calls[0]) (have: %s, want: %s)", res[1].Calls[0].ReturnData.String(), "0x1200000000000000000000000000000000000000000000000000000000000000")
				}
				if res[1].Calls[1].ReturnData.String() != "0x0000000000000000000000000000000000000000000000000000000000000002" {
					return fmt.Errorf("unexpected call result (res[1].Calls[1]) (have: %s, want: %s)", res[1].Calls[1].ReturnData.String(), "0x0000000000000000000000000000000000000000000000000000000000000002")
				}

				if res[2].Calls[0].ReturnData.String() != "0x1200000000000000000000000000000000000000000000000000000000000000" {
					return fmt.Errorf("unexpected call result (res[2].Calls[0]) (have: %s, want: %s)", res[2].Calls[0].ReturnData.String(), "0x1200000000000000000000000000000000000000000000000000000000000000")
				}
				if res[2].Calls[1].ReturnData.String() != "0x0000000000000000000000000000000000000000000000000000000000000000" {
					return fmt.Errorf("unexpected call result (res[2].Calls[1]) (have: %s, want: %s)", res[2].Calls[1].ReturnData.String(), "0x0000000000000000000000000000000000000000000000000000000000000000")
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-override-state-clears-existing-storage",
			About: "override the state of an account whose storage is already set on chain; slots not listed in the override read as zero",
			Run: func(ctx context.Context, t *T) error {
				// slots 1, 2 and 3 of this account hold 1, 2 and 3 in the genesis block
				account := common.HexToAddress("0x8bebc8ba651aee624937e7d897853ac30c95a067")
				state := map[common.Hash]common.Hash{
					common.BytesToHash([]byte{0x03}): common.BytesToHash([]byte{0x2a}),
				}
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							account: OverrideAccount{
								// returns sload(1) followed by sload(3)
								Code:  hex2Bytes("60015460005260035460205260406000f3"),
								State: &state,
							},
						},
						Calls: []TransactionArgs{{
							From: &common.Address{0xc0},
							To:   &account,
						}},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-block-override-reflected-in-contract-simple",
			About: "Checks that block overrides are true in contract for block number and time",
			Run: func(ctx context.Context, t *T) error {
				latestBlockTime := hexutil.Uint64(t.chain.Head().Time())
				latestBlockNumber := t.chain.Head().Number().Int64()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							BlockOverrides: &BlockOverrides{
								Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 5)),
								Time:   getUint64Ptr(latestBlockTime + 61),
							},
						},
						{
							BlockOverrides: &BlockOverrides{
								Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 10)),
								Time:   getUint64Ptr(latestBlockTime + 122),
							},
						},
						{
							BlockOverrides: &BlockOverrides{
								Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 20)),
								Time:   getUint64Ptr(latestBlockTime + 243),
							},
						},
					},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-get-block-properties",
			About: "gets various block properties from chain",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc1}: OverrideAccount{
									Code: getBlockProperties(),
								},
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes(""),
								},
							},
						},
					},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-block-override-reflected-in-contract",
			About: "Checks that block overrides are true in contract",
			Run: func(ctx context.Context, t *T) error {
				prevRandDao1 := common.BytesToHash(*hex2Bytes("0123"))
				prevRandDao2 := common.BytesToHash(*hex2Bytes("1234"))
				prevRandDao3 := common.BytesToHash(*hex2Bytes("012345"))
				latestBlockTime := hexutil.Uint64(t.chain.Head().Time())
				latestBlockNumber := t.chain.Head().Number().Int64()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc1}: OverrideAccount{
									Code: getBlockProperties(),
								},
							},
							BlockOverrides: &BlockOverrides{
								Number:        (*hexutil.Big)(big.NewInt(latestBlockNumber + 5)),
								Time:          getUint64Ptr(latestBlockTime + 61),
								GasLimit:      getUint64Ptr(190000),
								FeeRecipient:  &common.Address{0xc0},
								PrevRandao:    &prevRandDao1,
								BaseFeePerGas: (*hexutil.Big)(big.NewInt(10)),
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes(""),
								},
							},
						},
						{
							BlockOverrides: &BlockOverrides{
								Number:        (*hexutil.Big)(big.NewInt(latestBlockNumber + 10)),
								Time:          getUint64Ptr(latestBlockTime + 122),
								GasLimit:      getUint64Ptr(300000),
								FeeRecipient:  &common.Address{0xc1},
								PrevRandao:    &prevRandDao2,
								BaseFeePerGas: (*hexutil.Big)(big.NewInt(20)),
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes(""),
								},
							},
						},
						{
							BlockOverrides: &BlockOverrides{
								Number:        (*hexutil.Big)(big.NewInt(latestBlockNumber + 15)),
								Time:          getUint64Ptr(latestBlockTime + 183),
								GasLimit:      getUint64Ptr(190002),
								FeeRecipient:  &common.Address{0xc2},
								PrevRandao:    &prevRandDao3,
								BaseFeePerGas: (*hexutil.Big)(big.NewInt(30)),
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes(""),
								},
							},
						},
					},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-add-more-non-defined-BlockStateCalls-than-fit",
			About: "Add more BlockStateCalls between two BlockStateCalls than it actually fits there",
			Run: func(ctx context.Context, t *T) error {
				latestBlockNumber := t.chain.Head().Number().Int64()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc1}: OverrideAccount{
									Code: getBlockProperties(),
								},
							},
							BlockOverrides: &BlockOverrides{
								Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 100)),
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes(""),
								},
							},
						},
						{
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes(""),
								},
							},
						},
						{
							BlockOverrides: &BlockOverrides{
								Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 101)),
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes(""),
								},
							},
						},
					},
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-add-more-non-defined-BlockStateCalls-than-fit-but-now-with-fit",
			About: "Not all block numbers are defined",
			Run: func(ctx context.Context, t *T) error {
				latestBlockNumber := t.chain.Head().Number().Int64()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc1}: OverrideAccount{
									Code: getBlockProperties(),
								},
							},
							BlockOverrides: &BlockOverrides{
								Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 105)),
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes(""),
								},
							},
						},
						{
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes(""),
								},
							},
						},
						{
							BlockOverrides: &BlockOverrides{
								Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 120)),
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes(""),
								},
							},
						},
						{
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes(""),
								},
							},
						},
					},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-fee-recipient-receiving-funds",
			About: "Check that fee recipient gets funds",
			Run: func(ctx context.Context, t *T) error {
				latestBlockNumber := t.chain.Head().Number().Int64()
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{
									Balance: newRPCBalance(500000000),
								},
								common.Address{0xc1}: OverrideAccount{
									Code: getBalanceGetter(),
								},
							},
							BlockOverrides: &BlockOverrides{
								Number:        (*hexutil.Big)(big.NewInt(latestBlockNumber + 42)),
								FeeRecipient:  &common.Address{0xc2},
								BaseFeePerGas: (*hexutil.Big)(big.NewInt(10)),
							},
							Calls: []TransactionArgs{
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									MaxFeePerGas:         (*hexutil.Big)(big.NewInt(10)),
									MaxPriorityFeePerGas: (*hexutil.Big)(big.NewInt(10)),
									Input:                hex2Bytes(""),
									Nonce:                getUint64Ptr(0),
								},
								{
									From:         &common.Address{0xc0},
									To:           &common.Address{0xc1},
									MaxFeePerGas: (*hexutil.Big)(big.NewInt(10)),
									Input:        hex2Bytes("f8b2cb4f000000000000000000000000c000000000000000000000000000000000000000"), // gets balance of c0
									Nonce:        getUint64Ptr(1),
								},
								{
									From:         &common.Address{0xc0},
									To:           &common.Address{0xc1},
									MaxFeePerGas: (*hexutil.Big)(big.NewInt(10)),
									Input:        hex2Bytes("f8b2cb4f000000000000000000000000c200000000000000000000000000000000000000"), // gets balance of c2
									Nonce:        getUint64Ptr(2),
								},
							},
						},
					},
					Validation:             true,
					TraceTransfers:         true,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-contract-calls-itself",
			About: "contract calls itself",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{
									Code: getBlockProperties(),
								},
							},
							Calls: []TransactionArgs{
								{
									From: &common.Address{0xc0},
									To:   &common.Address{0xc0},
								},
							},
						},
					},
					TraceTransfers: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-send-eth-and-delegate-call",
			About: "sending eth and delegate calling should only produce one log",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{
								Balance: newRPCBalance(2000000),
							},
							common.Address{0xc1}: OverrideAccount{
								Code: delegateCaller(),
							},
							common.Address{0xc2}: OverrideAccount{
								Code: getBlockProperties(),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Input: hex2Bytes("5c19a95c000000000000000000000000c200000000000000000000000000000000000000"),
							Value: *newRPCBalance(1000),
						}},
					}},
					TraceTransfers: true,
					Validation:     false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if res[0].Calls[0].Status != 1 {
					return fmt.Errorf("unexpected call status (have: %d, want: %d)", res[0].Calls[0].Status, 1)
				}
				if len(res[0].Calls[0].Logs) != 1 {
					return fmt.Errorf("unexpected number of logs (have: %d, want: %d)", len(res[0].Calls[0].Logs), 1)
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-send-eth-and-delegate-call-to-payble-contract",
			About: "sending eth and delegate calling a payable contract should only produce one log",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{
								Balance: newRPCBalance(2000000),
							},
							common.Address{0xc1}: OverrideAccount{
								Code: delegateCaller2(),
							},
							common.Address{0xc2}: OverrideAccount{
								Code: payableFallBack(),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Input: hex2Bytes(""),
							Value: *newRPCBalance(1000),
						}},
					}},
					TraceTransfers: true,
					Validation:     false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if res[0].Calls[0].Status != 1 {
					return fmt.Errorf("unexpected call status (have: %d, want: %d)", res[0].Calls[0].Status, 1)
				}
				if len(res[0].Calls[0].Logs) != 1 {
					return fmt.Errorf("unexpected number of logs (have: %d, want: %d)", len(res[0].Calls[0].Logs), 1)
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-send-eth-and-delegate-call-to-eoa",
			About: "sending eth and delegate calling a eoa should only produce one log",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{
								Balance: newRPCBalance(2000000),
							},
							common.Address{0xc1}: OverrideAccount{
								Code: delegateCaller2(),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Input: hex2Bytes(""),
							Value: *newRPCBalance(1000),
						}},
					}},
					TraceTransfers: true,
					Validation:     false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if res[0].Calls[0].Status != 1 {
					return fmt.Errorf("unexpected call status (have: %d, want: %d)", res[0].Calls[0].Status, 1)
				}
				if len(res[0].Calls[0].Logs) != 1 {
					return fmt.Errorf("unexpected number of logs (have: %d, want: %d)", len(res[0].Calls[0].Logs), 1)
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-extcodehash-override",
			About: "test extcodehash getting of overridden contract",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{
								Balance: newRPCBalance(2000000),
							},
							common.Address{0xc1}: OverrideAccount{
								Code: extCodeHashContract(),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Input: hex2Bytes("b9724d63000000000000000000000000c200000000000000000000000000000000000000"), // getExtCodeHash(0xc2)
						}},
					}, {
						StateOverrides: &StateOverride{
							common.Address{0xc2}: OverrideAccount{
								Code: getBlockProperties(),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Input: hex2Bytes("b9724d63000000000000000000000000c200000000000000000000000000000000000000"), // getExtCodeHash(0xc2)
						}},
					}},
					TraceTransfers: true,
					Validation:     false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if res[0].Calls[0].Status != 1 {
					return fmt.Errorf("unexpected call status (have: %d, want: %d)", res[0].Calls[0].Status, 1)
				}
				if res[1].Calls[0].Status != 1 {
					return fmt.Errorf("unexpected call status (have: %d, want: %d)", res[0].Calls[0].Status, 1)
				}
				if res[0].Calls[0].ReturnData.String() == res[1].Calls[0].ReturnData.String() {
					return fmt.Errorf("returndata did not change (have: %s, want: %s)", res[0].Calls[0].ReturnData.String(), res[1].Calls[0].ReturnData.String())
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-override-code-replaced-by-delegation",
			About: "a code override is pre-state: an EIP-7702 delegation of the overridden account later in the block replaces it",
			Run: func(ctx context.Context, t *T) error {
				authority, auth, err := simulateDelegationAuth(t)
				if err != nil {
					return err
				}
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000000)},
							common.Address{0xc1}: OverrideAccount{Code: hex2Bytes(returnWordCode(42))},
							authority:            OverrideAccount{Code: hex2Bytes("")},
						},
						Calls: []TransactionArgs{
							{From: &common.Address{0xc0}, To: &authority},
							{From: &common.Address{0xc0}, To: &common.Address{0xc0}, AuthorizationList: []types.SetCodeAuthorization{auth}},
							{From: &common.Address{0xc0}, To: &authority},
						},
					}},
					Validation: false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if err := checkReturnData(res[0].Calls, 0, ""); err != nil {
					return err
				}
				return checkReturnData(res[0].Calls, 2, returnWord(42))
			},
		},
		{
			Name:  "ethSimulate-override-delegation-replaced-by-redelegation",
			About: "a code override with an EIP-7702 delegation designator is pre-state: a re-delegation later in the block replaces it",
			Run: func(ctx context.Context, t *T) error {
				authority, auth, err := simulateDelegationAuth(t)
				if err != nil {
					return err
				}
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000000)},
							common.Address{0xc1}: OverrideAccount{Code: hex2Bytes(returnWordCode(42))},
							common.Address{0xc2}: OverrideAccount{Code: hex2Bytes(returnWordCode(1))},
							authority:            OverrideAccount{Code: hex2Bytes("ef0100c200000000000000000000000000000000000000")},
						},
						Calls: []TransactionArgs{
							{From: &common.Address{0xc0}, To: &authority},
							{From: &common.Address{0xc0}, To: &common.Address{0xc0}, AuthorizationList: []types.SetCodeAuthorization{auth}},
							{From: &common.Address{0xc0}, To: &authority},
						},
					}},
					Validation: false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if err := checkReturnData(res[0].Calls, 0, returnWord(1)); err != nil {
					return err
				}
				return checkReturnData(res[0].Calls, 2, returnWord(42))
			},
		},
		{
			Name:  "ethSimulate-override-code-replaced-by-create",
			About: "a code override is pre-state: a contract creation at the overridden address later in the block replaces it",
			Run: func(ctx context.Context, t *T) error {
				sender := common.Address{0xc0}
				created := crypto.CreateAddress(sender, t.chain.state[sender].Nonce)
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							sender:  OverrideAccount{Balance: newRPCBalance(2000000)},
							created: OverrideAccount{Code: hex2Bytes(""), Balance: newRPCBalance(1)},
						},
						Calls: []TransactionArgs{
							// PUSH10 <runtime> PUSH1 0 MSTORE PUSH1 10 PUSH1 22 RETURN
							{From: &sender, Input: hex2Bytes("69" + returnWordCode(42) + "600052600a6016f3")},
							{From: &sender, To: &created},
						},
					}},
					Validation: false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if err := checkReturnData(res[0].Calls, 0, returnWordCode(42)); err != nil {
					return err
				}
				return checkReturnData(res[0].Calls, 1, returnWord(42))
			},
		},
		{
			Name:  "ethSimulate-missing-authority-not-created-by-later-call",
			About: "a later call to a missing account does not create it before the block runs: an EIP-7702 authorization from that account pays the new-account state gas",
			Run: func(ctx context.Context, t *T) error {
				authority, auth, err := simulateFreshAuthorityAuth(t)
				if err != nil {
					return err
				}
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(2000000)},
							common.Address{0xc1}: OverrideAccount{Code: hex2Bytes(returnWordCode(42))},
						},
						Calls: []TransactionArgs{
							{From: &common.Address{0xc0}, To: &common.Address{0xc0}, AuthorizationList: []types.SetCodeAuthorization{auth}},
							{From: &common.Address{0xc0}, To: &authority},
						},
					}},
					Validation: false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if err := checkReturnData(res[0].Calls, 0, ""); err != nil {
					return err
				}
				if got := res[0].Calls[0].GasUsed; got != 247606 {
					return fmt.Errorf("call 0: unexpected gas used (have: %d, want: 247606), the authority exists", got)
				}
				return checkReturnData(res[0].Calls, 1, returnWord(42))
			},
		},
		{
			Name:  "ethSimulate-extcodehash-existing-contract",
			About: "test extcodehash getting of existing contract and then overriding it",
			Run: func(ctx context.Context, t *T) error {
				contractAddr := common.HexToAddress("0000000000000000000000000000000000031ec7")
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc1}: OverrideAccount{
								Code: extCodeHashContract(),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Input: hex2Bytes("b9724d630000000000000000000000000000000000000000000000000000000000031ec7"), // getExtCodeHash(0000000000000000000000000000000000031ec7)
						}},
					}, {
						StateOverrides: &StateOverride{
							contractAddr: OverrideAccount{
								Code: getBlockProperties(),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Input: hex2Bytes("b9724d630000000000000000000000000000000000000000000000000000000000031ec7"), // getExtCodeHash(0000000000000000000000000000000000031ec7)
						}},
					}},
					TraceTransfers: true,
					Validation:     false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if res[0].Calls[0].Status != 1 {
					return fmt.Errorf("unexpected call status (have: %d, want: %d)", res[0].Calls[0].Status, 1)
				}
				if res[1].Calls[0].Status != 1 {
					return fmt.Errorf("unexpected call status (have: %d, want: %d)", res[0].Calls[0].Status, 1)
				}
				if res[0].Calls[0].ReturnData.String() == res[1].Calls[0].ReturnData.String() {
					return fmt.Errorf("returndata did not change (have: %s, want: %s)", res[0].Calls[0].ReturnData.String(), res[1].Calls[0].ReturnData.String())
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-extcodehash-precompile",
			About: "test extcodehash getting of precompile and then again after override",
			Run: func(ctx context.Context, t *T) error {
				ecRecoverAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000001"))
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc1}: OverrideAccount{
								Code: extCodeHashContract(),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Input: hex2Bytes("b9724d630000000000000000000000000000000000000000000000000000000000000001"), // getExtCodeHash(0x1)
						}},
					}, {
						StateOverrides: &StateOverride{
							ecRecoverAddress: OverrideAccount{
								Code: getBlockProperties(),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc1},
							Input: hex2Bytes("b9724d630000000000000000000000000000000000000000000000000000000000000001"), // getExtCodeHash(0x1)
						}},
					}},
					TraceTransfers: true,
					Validation:     false,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if res[0].Calls[0].Status != 1 {
					return fmt.Errorf("unexpected call status (have: %d, want: %d)", res[0].Calls[0].Status, 1)
				}
				if res[1].Calls[0].Status != 1 {
					return fmt.Errorf("unexpected call status (have: %d, want: %d)", res[0].Calls[0].Status, 1)
				}
				if res[0].Calls[0].ReturnData.String() == res[1].Calls[0].ReturnData.String() {
					return fmt.Errorf("returndata did not change (have: %s, want: %s)", res[0].Calls[0].ReturnData.String(), res[1].Calls[0].ReturnData.String())
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-self-destructive-contract-produces-logs",
			About: "self destructive contract produces logs",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{
							common.Address{0xc2}: OverrideAccount{
								Code:    selfDestructor(),
								Balance: newRPCBalance(2000000),
							},
						},
						Calls: []TransactionArgs{{
							From:  &common.Address{0xc0},
							To:    &common.Address{0xc2},
							Input: hex2Bytes("83197ef0"), //destroy()
						}},
					}},
					TraceTransfers: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-no-fields-call",
			About: "make a call with no fields",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						Calls: []TransactionArgs{{}},
					}},
					TraceTransfers:         true,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-only-from-transaction",
			About: "make a call with only from field",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						Calls: []TransactionArgs{{
							From: &common.Address{0xc0},
						}},
					}},
					TraceTransfers: true,
				}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-only-from-to-transaction",
			About: "make a call with only from and to fields",
			Run: func(ctx context.Context, t *T) error {
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						Calls: []TransactionArgs{{
							From: &common.Address{0xc0},
							To:   &common.Address{0xc1},
						}},
					}},
					TraceTransfers: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-big-block-state-calls-array",
			About: "Have a block state calls with 300 blocks",
			Run: func(ctx context.Context, t *T) error {
				calls := make([]CallBatch, 300)
				params := ethSimulateOpts{BlockStateCalls: calls}
				res := make([]blockResult, 0)
				t.rpc.Call(&res, "eth_simulateV1", params, "latest")
				return nil
			},
		},
		{
			Name:  "ethSimulate-move-ecrecover-and-call-old-and-new",
			About: "move ecrecover and try calling the moved and non-moved version",
			Run: func(ctx context.Context, t *T) error {
				ecRecoverAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000001"))
				ecRecoverMovedToAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000123456"))
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{{
						StateOverrides: &StateOverride{ // move ecRecover and call it in new address
							ecRecoverAddress: OverrideAccount{
								MovePrecompileToAddress: &ecRecoverMovedToAddress,
							},
						},
						Calls: []TransactionArgs{
							{ // call new address with invalid params, should fail (resolve to 0x0)
								From:  &common.Address{0xc1},
								To:    &ecRecoverMovedToAddress,
								Input: hex2Bytes("4554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554480000000000000000000000000000000000000000000000000000000000"),
							},
							{ // call new address with valid params, should resolve to 0xb11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a
								From:  &common.Address{0xc1},
								To:    &ecRecoverMovedToAddress,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
							{ // call old address with invalid params, should fail (resolve to 0x0)
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("4554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554480000000000000000000000000000000000000000000000000000000000"),
							},
							{ // call old address with valid params, should resolve to 0xb11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a
								From:  &common.Address{0xc1},
								To:    &ecRecoverAddress,
								Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
							},
						},
					}},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != len(params.BlockStateCalls) {
					return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(res), len(params.BlockStateCalls))
				}
				if len(res[0].Calls) != len(params.BlockStateCalls[0].Calls) {
					return fmt.Errorf("unexpected number of call results (have: %d, want: %d)", len(res[0].Calls), len(params.BlockStateCalls[0].Calls))
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-precompile-override-block-scope",
			About: "precompile overrides (code and movePrecompileToAddress) apply only to the block in which they are specified, while account code overrides on ordinary addresses persist into later blocks",
			Run: func(ctx context.Context, t *T) error {
				identityAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000004"))
				identityMovedToAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000123456"))
				ordinaryAddress := common.Address{0xc2}
				// PUSH1 0x2a PUSH1 0 MSTORE PUSH1 0x20 PUSH1 0 RETURN
				return42Code := hex2Bytes("602a60005260206000f3")
				want42 := common.LeftPadBytes([]byte{0x2a}, 32)
				wantEcho := common.Hex2Bytes("1234")

				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							StateOverrides: &StateOverride{
								identityAddress: OverrideAccount{
									Code:                    return42Code,
									MovePrecompileToAddress: &identityMovedToAddress,
								},
								ordinaryAddress: OverrideAccount{
									Code: return42Code,
								},
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &identityAddress,
									Input: hex2Bytes("1234"),
								},
								{
									From:  &common.Address{0xc0},
									To:    &identityMovedToAddress,
									Input: hex2Bytes("1234"),
								},
								{
									From:  &common.Address{0xc0},
									To:    &ordinaryAddress,
									Input: hex2Bytes("1234"),
								},
							},
						},
						{
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &identityAddress,
									Input: hex2Bytes("1234"),
								},
								{
									From:  &common.Address{0xc0},
									To:    &identityMovedToAddress,
									Input: hex2Bytes("1234"),
								},
								{
									From:  &common.Address{0xc0},
									To:    &ordinaryAddress,
									Input: hex2Bytes("1234"),
								},
							},
						},
					},
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				if len(res) != 2 {
					return fmt.Errorf("unexpected number of block results (have: %d, want: 2)", len(res))
				}
				if len(res[0].Calls) != 3 || len(res[1].Calls) != 3 {
					return fmt.Errorf("unexpected number of call results (block 0: %d, block 1: %d, want: 3)", len(res[0].Calls), len(res[1].Calls))
				}
				// Block 1: 0x04 runs overridden code (0x2a), 0x123456 runs moved identity (0x1234), 0xc2 runs overridden code (0x2a).
				if !bytes.Equal(res[0].Calls[0].ReturnData, want42) {
					return fmt.Errorf("block 0 call 0 (0x04): unexpected return data (have: %x, want: %x)", res[0].Calls[0].ReturnData, want42)
				}
				if !bytes.Equal(res[0].Calls[1].ReturnData, wantEcho) {
					return fmt.Errorf("block 0 call 1 (moved identity): unexpected return data (have: %x, want: %x)", res[0].Calls[1].ReturnData, wantEcho)
				}
				if !bytes.Equal(res[0].Calls[2].ReturnData, want42) {
					return fmt.Errorf("block 0 call 2 (ordinary): unexpected return data (have: %x, want: %x)", res[0].Calls[2].ReturnData, want42)
				}
				// Block 2: precompile table resets, so 0x04 runs identity again (0x1234), 0x123456 has no precompile (empty return), while 0xc2 keeps its code override (0x2a).
				if !bytes.Equal(res[1].Calls[0].ReturnData, wantEcho) {
					return fmt.Errorf("block 1 call 0 (0x04 restored): unexpected return data (have: %x, want: %x)", res[1].Calls[0].ReturnData, wantEcho)
				}
				if len(res[1].Calls[1].ReturnData) != 0 {
					return fmt.Errorf("block 1 call 1 (moved destination cleared): unexpected return data (have: %x, want empty)", res[1].Calls[1].ReturnData)
				}
				if !bytes.Equal(res[1].Calls[2].ReturnData, want42) {
					return fmt.Errorf("block 1 call 2 (ordinary persists): unexpected return data (have: %x, want: %x)", res[1].Calls[2].ReturnData, want42)
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-use-as-many-features-as-possible",
			About: "try using all eth simulates features at once",
			Run: func(ctx context.Context, t *T) error {
				latestBlockNumber := t.chain.Head().Number().Int64()
				latestBlockTime := hexutil.Uint64(t.chain.Head().Time())
				prevRandDao := common.BytesToHash(*hex2Bytes("12345"))
				stateChanges := make(map[common.Hash]common.Hash)
				stateChanges[common.BytesToHash(*hex2Bytes("0000000000000000000000000000000000000000000000000000000000000000"))] = common.Hash{0x12} //slot 0 -> 0x12
				ecRecoverAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000000001"))
				ecRecoverMovedToAddress := common.BytesToAddress(*hex2Bytes("0000000000000000000000000000000000123456"))
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							BlockOverrides: &BlockOverrides{
								Number:        (*hexutil.Big)(big.NewInt(latestBlockNumber + 10)),
								Time:          getUint64Ptr(latestBlockTime + 500),
								FeeRecipient:  &common.Address{0xc2},
								PrevRandao:    &prevRandDao,
								BaseFeePerGas: (*hexutil.Big)(big.NewInt(1007)),
							},
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{Balance: newRPCBalance(900001000000)},
								common.Address{0xc1}: OverrideAccount{
									Code:    extCodeHashContract(),
									Balance: newRPCBalance(900002000000),
								},
							},
							Calls: []TransactionArgs{
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(101),
									Nonce:                getUint64Ptr(0),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(102),
									Nonce:                getUint64Ptr(1),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(103),
									Nonce:                getUint64Ptr(2),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(104),
									Nonce:                getUint64Ptr(3),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(105),
									Nonce:                getUint64Ptr(4),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(106),
									Nonce:                getUint64Ptr(5),
								},
								{
									From:                 &common.Address{0xc1},
									To:                   &common.Address{0xc2},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(106),
									Nonce:                getUint64Ptr(0),
								},
							},
						},
						{
							Calls: []TransactionArgs{
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(101),
									Nonce:                getUint64Ptr(6),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(102),
									Nonce:                getUint64Ptr(7),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(103),
									Nonce:                getUint64Ptr(8),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(104),
									Nonce:                getUint64Ptr(9),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(105),
									Nonce:                getUint64Ptr(10),
								},
								{
									From:                 &common.Address{0xc0},
									To:                   &common.Address{0xc1},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(106),
									Nonce:                getUint64Ptr(11),
								},
								{
									From:                 &common.Address{0xc1},
									To:                   &common.Address{0xc2},
									Input:                hex2Bytes(""),
									Gas:                  getUint64Ptr(21000),
									MaxFeePerGas:         *newRPCBalance(2000),
									MaxPriorityFeePerGas: *newRPCBalance(1),
									MaxFeePerBlobGas:     *newRPCBalance(0),
									Value:                *newRPCBalance(106),
									Nonce:                getUint64Ptr(1),
								},
							},
						},
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{
									Balance: newRPCBalance(900001000000),
								},
								common.Address{0xc1}: OverrideAccount{
									Code: delegateCaller(),
								},
								common.Address{0xc2}: OverrideAccount{
									Code: getBlockProperties(),
								},
							},
							Calls: []TransactionArgs{{
								From:         &common.Address{0xc0},
								To:           &common.Address{0xc1},
								Input:        hex2Bytes("5c19a95c000000000000000000000000c200000000000000000000000000000000000000"),
								Value:        *newRPCBalance(1000),
								MaxFeePerGas: *newRPCBalance(2000),
							}},
						},
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{
									Balance: newRPCBalance(900001000000),
								},
								common.Address{0xc1}: OverrideAccount{
									Code: getStorageTester(),
								},
							},
							Calls: []TransactionArgs{
								{
									From:         &common.Address{0xc0},
									To:           &common.Address{0xc1},
									Input:        hex2Bytes("7b8d56e300000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000001"), // set storage slot 0 -> 1
									MaxFeePerGas: *newRPCBalance(2000),
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc1},
									Input: hex2Bytes("7b8d56e300000000000000000000000000000000000000000000000000000000000000010000000000000000000000000000000000000000000000000000000000000002"), // set storage slot 1 -> 2

									MaxFeePerGas: *newRPCBalance(2000),
								},
							},
						},
						{
							StateOverrides: &StateOverride{
								common.Address{0xc2}: OverrideAccount{
									Code:    selfDestructor(),
									Balance: newRPCBalance(900001000000),
								},
							},
							Calls: []TransactionArgs{{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc2},
								Input: hex2Bytes("83197ef0"), //destroy()
							}},
						},
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{
									Balance: newRPCBalance(900001000000),
								},
								common.Address{0xc1}: OverrideAccount{
									Code: delegateCaller(),
								},
								common.Address{0xc2}: OverrideAccount{
									Code: getBlockProperties(),
								},
							},
							Calls: []TransactionArgs{{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Input: hex2Bytes("5c19a95c000000000000000000000000c200000000000000000000000000000000000000"),
								Value: *newRPCBalance(1000),
							}},
						},
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{
									Balance: newRPCBalance(900001000000),
								},
								common.Address{0xc2}: OverrideAccount{
									Code: blockHashCallerByteCode(),
								},
							},
							BlockOverrides: &BlockOverrides{
								Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 30)),
							},
							Calls: []TransactionArgs{
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000001"),
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000002"),
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000004"),
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000008"),
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000016"),
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000032"),
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000064"),
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000128"),
								},
								{
									From:  &common.Address{0xc0},
									To:    &common.Address{0xc2},
									Input: hex2Bytes("ee82ac5e0000000000000000000000000000000000000000000000000000000000000256"),
								},
							},
						},
						{
							StateOverrides: &StateOverride{
								common.Address{0xc0}: OverrideAccount{
									Balance: newRPCBalance(900001000000),
								},
								common.Address{0xc1}: OverrideAccount{
									Code: delegateCaller(),
								},
								common.Address{0xc2}: OverrideAccount{
									Code: getBlockProperties(),
								},
							},
							Calls: []TransactionArgs{{
								From:  &common.Address{0xc0},
								To:    &common.Address{0xc1},
								Input: hex2Bytes("5c19a95c000000000000000000000000c200000000000000000000000000000000000000"),
								Value: *newRPCBalance(1000),
							}},
						},
						{
							Calls: []TransactionArgs{ // just call ecrecover normally
								{ // call with invalid params, should fail (resolve to 0x0)
									From:  &common.Address{0xc1},
									To:    &ecRecoverAddress,
									Input: hex2Bytes("4554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554480000000000000000000000000000000000000000000000000000000000"),
								},
								{ // call with valid params, should resolve to 0xb11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a
									From:  &common.Address{0xc1},
									To:    &ecRecoverAddress,
									Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
								},
							},
						},
						{
							StateOverrides: &StateOverride{ // move ecRecover and call it in new address
								ecRecoverAddress: OverrideAccount{
									MovePrecompileToAddress: &ecRecoverMovedToAddress,
								},
							},
							Calls: []TransactionArgs{
								{ // call with invalid params, should fail (resolve to 0x0)
									From:  &common.Address{0xc1},
									To:    &ecRecoverMovedToAddress,
									Input: hex2Bytes("4554480000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000000007b45544800000000000000000000000000000000000000000000000000000000004554480000000000000000000000000000000000000000000000000000000000"),
								},
								{ // call with valid params, should resolve to 0xb11CaD98Ad3F8114E0b3A1F6E7228bc8424dF48a
									From:  &common.Address{0xc1},
									To:    &ecRecoverMovedToAddress,
									Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
								},
								{ // call with valid params, the old address, should fail as it was moved
									From:  &common.Address{0xc1},
									To:    &ecRecoverAddress,
									Input: hex2Bytes("1c8aff950685c2ed4bc3174f3472287b56d9517b9c948127319a09a7a36deac8000000000000000000000000000000000000000000000000000000000000001cb7cf302145348387b9e69fde82d8e634a0f8761e78da3bfa059efced97cbed0d2a66b69167cafe0ccfc726aec6ee393fea3cf0e4f3f9c394705e0f56d9bfe1c9"),
								},
							},
						},
					},
					TraceTransfers:         true,
					Validation:             false,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-blocknumber-increment",
			About: "blocknumbers should increment",
			Run: func(ctx context.Context, t *T) error {
				latestBlockNumber := t.chain.Head().Number().Int64()
				latestBlockTime := hexutil.Uint64(t.chain.Head().Time())
				params := ethSimulateOpts{
					BlockStateCalls: []CallBatch{
						{
							BlockOverrides: &BlockOverrides{
								Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 10)),
								Time:   getUint64Ptr(latestBlockTime + 500),
							},
						},
						{}, {}, {}, {}, {},
						{
							BlockOverrides: &BlockOverrides{
								Number: (*hexutil.Big)(big.NewInt(latestBlockNumber + 30)),
							},
						},
						{}, {}, {},
					},
					TraceTransfers:         true,
					Validation:             false,
					ReturnFullTransactions: true,
				}
				res := make([]blockResult, 0)
				if err := t.rpc.Call(&res, "eth_simulateV1", params, "latest"); err != nil {
					return err
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-unknown-block-override-key-32602",
			About: "rejects a block override key that the spec does not define (-32602)",
			Run: func(ctx context.Context, t *T) error {
				params := map[string]any{
					"blockStateCalls": []any{map[string]any{
						"blockOverrides": map[string]any{"bogusField": "0x1"},
						"calls":          []any{map[string]any{"from": common.Address{0xc0}, "to": common.Address{0xc1}}},
					}},
				}
				if err := t.rpc.Call(nil, "eth_simulateV1", params, "latest"); err == nil {
					return fmt.Errorf("expected error for unknown block override key")
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-unknown-account-override-key-32602",
			About: "rejects an account override key that the spec does not define (-32602)",
			Run: func(ctx context.Context, t *T) error {
				params := map[string]any{
					"blockStateCalls": []any{map[string]any{
						"stateOverrides": map[string]any{
							common.Address{0xc1}.Hex(): map[string]any{"balance": "0x1", "bogusField": "0x1"},
						},
						"calls": []any{map[string]any{"from": common.Address{0xc0}, "to": common.Address{0xc1}}},
					}},
				}
				if err := t.rpc.Call(nil, "eth_simulateV1", params, "latest"); err == nil {
					return fmt.Errorf("expected error for unknown account override key")
				}
				return nil
			},
		},
		{
			Name:  "ethSimulate-difficulty-override-after-merge-32602",
			About: "rejects a difficulty override for a block after the merge (-32602)",
			Run: func(ctx context.Context, t *T) error {
				params := map[string]any{
					"blockStateCalls": []any{map[string]any{
						"blockOverrides": map[string]any{"difficulty": "0x1"},
						"calls":          []any{map[string]any{"from": common.Address{0xc0}, "to": common.Address{0xc1}}},
					}},
				}
				if err := t.rpc.Call(nil, "eth_simulateV1", params, "latest"); err == nil {
					return fmt.Errorf("expected error for difficulty override after the merge")
				}
				return nil
			},
		},
	},
}

// TransactionArgs represents the arguments to construct a new transaction
// or a message call.
type TransactionArgs struct {
	From                 *common.Address `json:"from,omitempty"`
	To                   *common.Address `json:"to,omitempty"`
	Gas                  *hexutil.Uint64 `json:"gas,omitempty"`
	GasPrice             *hexutil.Big    `json:"gasPrice,omitempty"`
	MaxFeePerGas         *hexutil.Big    `json:"maxFeePerGas,omitempty"`
	MaxPriorityFeePerGas *hexutil.Big    `json:"maxPriorityFeePerGas,omitempty"`
	MaxFeePerBlobGas     *hexutil.Big    `json:"maxFeePerBlobGas,omitempty"`
	BlobVersionedHashes  *[]common.Hash  `json:"blobVersionedHashes,omitempty"`
	Value                *hexutil.Big    `json:"value,omitempty"`
	Nonce                *hexutil.Uint64 `json:"nonce,omitempty"`

	// We accept "data" and "input" for backwards-compatibility reasons.
	// "input" is the newer name and should be preferred by clients.
	// Issue detail: https://github.com/ethereum/go-ethereum/issues/15628
	Data  *hexutil.Bytes `json:"data,omitempty"`
	Input *hexutil.Bytes `json:"input,omitempty"`

	// Introduced by AccessListTxType transaction.
	AccessList *types.AccessList `json:"accessList,omitempty"`
	ChainID    *hexutil.Big      `json:"chainId,omitempty"`

	// Introduced by SetCodeTxType transaction.
	AuthorizationList []types.SetCodeAuthorization `json:"authorizationList,omitempty"`
}

// BlockOverrides is a set of header fields to override.
type BlockOverrides struct {
	Number        *hexutil.Big    `json:"number,omitempty"`
	Time          *hexutil.Uint64 `json:"time,omitempty"`
	GasLimit      *hexutil.Uint64 `json:"gasLimit,omitempty"`
	FeeRecipient  *common.Address `json:"feeRecipient,omitempty"`
	PrevRandao    *common.Hash    `json:"prevRandao,omitempty"`
	BaseFeePerGas *hexutil.Big    `json:"baseFeePerGas,omitempty"`
	BlobBaseFee   *hexutil.Big    `json:"blobBaseFee,omitempty"`
}

// OverrideAccount indicates the overriding fields of account during the execution
// of a message call.
// Note, state and stateDiff can't be specified at the same time. If state is
// set, message execution will only use the data in the given state. Otherwise
// if statDiff is set, all diff will be applied first and then execute the call
// message.
type OverrideAccount struct {
	Nonce                   *hexutil.Uint64              `json:"nonce,omitempty"`
	Code                    *hexutil.Bytes               `json:"code,omitempty"`
	Balance                 **hexutil.Big                `json:"balance,omitempty"`
	State                   *map[common.Hash]common.Hash `json:"state,omitempty"`
	StateDiff               *map[common.Hash]common.Hash `json:"stateDiff,omitempty"`
	MovePrecompileToAddress *common.Address              `json:"movePrecompileToAddress,omitempty"`
}

// StateOverride is the collection of overridden accounts.
type StateOverride map[common.Address]OverrideAccount

// ethSimulateOpts is the wrapper for ethSimulate parameters.
type ethSimulateOpts struct {
	BlockStateCalls        []CallBatch `json:"blockStateCalls,omitempty"`
	TraceTransfers         bool        `json:"traceTransfers,omitempty"`
	Validation             bool        `json:"validation,omitempty"`
	ReturnFullTransactions bool        `json:"returnFullTransactions,omitempty"`
}

// CallBatch is a batch of calls to be simulated sequentially.
type CallBatch struct {
	BlockOverrides *BlockOverrides   `json:"blockOverrides,omitempty"`
	StateOverrides *StateOverride    `json:"stateOverrides,omitempty"`
	Calls          []TransactionArgs `json:"calls,omitempty"`
}

type blockResult struct {
	Number        hexutil.Uint64 `json:"number"`
	Hash          common.Hash    `json:"hash"`
	Time          hexutil.Uint64 `json:"timestamp"`
	GasLimit      hexutil.Uint64 `json:"gasLimit"`
	GasUsed       hexutil.Uint64 `json:"gasUsed"`
	FeeRecipient  common.Address `json:"feeRecipient"`
	BaseFeePerGas *hexutil.Big   `json:"baseFeePerGas"`
	PrevRandao    *common.Hash   `json:"prevRandao,omitempty"`
	Calls         []callResult   `json:"calls"`
}

type callResult struct {
	ReturnData hexutil.Bytes  `json:"ReturnData"`
	Logs       []*types.Log   `json:"logs"`
	Transfers  []transfer     `json:"transfers,omitempty"`
	GasUsed    hexutil.Uint64 `json:"gasUsed"`
	MaxUsedGas hexutil.Uint64 `json:"maxUsedGas"`
	Status     hexutil.Uint64 `json:"status"`
	Error      errorResult    `json:"error,omitempty"`
}

type errorResult struct {
	Code    *big.Int `json:"code"`
	Message *string  `json:"message"`
}

type transfer struct {
	From  common.Address `json:"from"`
	To    common.Address `json:"to"`
	Value *big.Int       `json:"value"`
}

// simulateDelegationAuth signs an EIP-7702 authorization that delegates a pre-funded
// account with no code to 0xc1, at the account's nonce in the head state.
func simulateDelegationAuth(t *T) (common.Address, types.SetCodeAuthorization, error) {
	authority, _ := t.chain.GetSender(3)
	account := t.chain.state[authority]
	if len(account.Code) != 0 {
		return common.Address{}, types.SetCodeAuthorization{}, fmt.Errorf("sender %s has code", authority)
	}
	auth, err := t.chain.SignAuth(authority, types.SetCodeAuthorization{
		ChainID: *uint256.MustFromBig(t.chain.Config().ChainID),
		Address: common.Address{0xc1},
		Nonce:   account.Nonce,
	})
	return authority, auth, err
}

// simulateFreshAuthorityAuth signs an EIP-7702 authorization to 0xc1 from a fixed key whose
// address is not in the head state.
func simulateFreshAuthorityAuth(t *T) (common.Address, types.SetCodeAuthorization, error) {
	key, err := crypto.ToECDSA(common.LeftPadBytes([]byte{0x77, 0x02}, 32))
	if err != nil {
		return common.Address{}, types.SetCodeAuthorization{}, err
	}
	authority := crypto.PubkeyToAddress(key.PublicKey)
	if _, exists := t.chain.state[authority]; exists {
		return common.Address{}, types.SetCodeAuthorization{}, fmt.Errorf("authority %s exists in the head state", authority)
	}
	auth, err := types.SignSetCode(key, types.SetCodeAuthorization{
		ChainID: *uint256.MustFromBig(t.chain.Config().ChainID),
		Address: common.Address{0xc1},
	})
	return authority, auth, err
}

// simulateReceiptsEqualHash simulates two calls to a contract that logs its caller, from
// 0xc0 and from 0xc2, in the blocks that batches returns. It sends the request twice: with
// equal gas limits, so the two transaction hashes are equal, and with a different gas limit
// in the last call. Both responses must have the same receipts.
func simulateReceiptsEqualHash(ctx context.Context, t *T, batches func(first, last TransactionArgs) []CallBatch) error {
	type result struct {
		ReceiptsRoot common.Hash    `json:"receiptsRoot"`
		LogsBloom    types.Bloom    `json:"logsBloom"`
		GasUsed      hexutil.Uint64 `json:"gasUsed"`
		Transactions []common.Hash  `json:"transactions"`
		Calls        []callResult   `json:"calls"`
	}
	run := func(lastGas hexutil.Uint64) ([]result, error) {
		var (
			gas     = hexutil.Uint64(100000)
			emitter = common.Address{0xc1}
			first   = TransactionArgs{From: &common.Address{0xc0}, To: &emitter, Gas: &gas}
			last    = TransactionArgs{From: &common.Address{0xc2}, To: &emitter, Gas: &lastGas}
			blocks  = batches(first, last)
			res     []result
		)
		blocks[0].StateOverrides = &StateOverride{
			// CALLER PUSH0 PUSH0 LOG1 STOP
			emitter: OverrideAccount{Code: hex2Bytes("335f5fa100")},
		}
		err := t.rpc.CallContext(ctx, &res, "eth_simulateV1", ethSimulateOpts{BlockStateCalls: blocks}, "latest")
		return res, err
	}
	equal, err := run(100000)
	if err != nil {
		return err
	}
	control, err := run(100001)
	if err != nil {
		return err
	}
	if len(equal) != len(control) {
		return fmt.Errorf("unexpected number of results (have: %d, want: %d)", len(equal), len(control))
	}
	var equalHashes, controlHashes []common.Hash
	for i := range equal {
		for j, call := range equal[i].Calls {
			if call.Status != 1 || len(call.Logs) != 1 {
				return fmt.Errorf("block %d call %d: unexpected result (status: %d, logs: %d)", i, j, call.Status, len(call.Logs))
			}
		}
		equalHashes = append(equalHashes, equal[i].Transactions...)
		controlHashes = append(controlHashes, control[i].Transactions...)
		if equal[i].ReceiptsRoot != control[i].ReceiptsRoot {
			return fmt.Errorf("block %d: receiptsRoot differs from the control (have: %s, want: %s)", i, equal[i].ReceiptsRoot, control[i].ReceiptsRoot)
		}
		if equal[i].LogsBloom != control[i].LogsBloom || equal[i].GasUsed != control[i].GasUsed {
			return fmt.Errorf("block %d: logsBloom or gasUsed differs from the control", i)
		}
	}
	if len(equalHashes) != 2 || equalHashes[0] != equalHashes[1] {
		return fmt.Errorf("expected two equal transaction hashes, have %v", equalHashes)
	}
	if len(controlHashes) != 2 || controlHashes[0] == controlHashes[1] {
		return fmt.Errorf("expected two different transaction hashes in the control, have %v", controlHashes)
	}
	return nil
}

// returnWordCode is runtime code that returns the given value as a 32-byte word:
// PUSH1 <value> PUSH1 0 MSTORE PUSH1 32 PUSH1 0 RETURN.
func returnWordCode(value byte) string {
	return fmt.Sprintf("60%02x60005260206000f3", value)
}

// returnWord is the hex of a 32-byte word holding the given value.
func returnWord(value byte) string {
	return fmt.Sprintf("%064x", value)
}

// checkReturnData checks that the call at idx succeeded and returned the given hex data.
func checkReturnData(calls []callResult, idx int, want string) error {
	if calls[idx].Status != 1 {
		return fmt.Errorf("call %d: unexpected status (have: %d, want: 1)", idx, calls[idx].Status)
	}
	if have := common.Bytes2Hex(calls[idx].ReturnData); have != want {
		return fmt.Errorf("call %d: unexpected return data (have: %s, want: %s)", idx, have, want)
	}
	return nil
}

func newRPCBalance(balance int) **hexutil.Big {
	rpcBalance := (*hexutil.Big)(big.NewInt(int64(balance)))
	return &rpcBalance
}

func hex2Bytes(str string) *hexutil.Bytes {
	rpcBytes := hexutil.Bytes(common.Hex2Bytes(str))
	return &rpcBytes
}

// TxpoolStatus stores a list of all tests against the method.
var TxpoolStatus = MethodTests{
	"txpool_status",
	[]Test{
		{
			Name:     "get-status",
			About:    "retrieves the transaction pool status",
			SpecOnly: true,
			Run: func(ctx context.Context, t *T) error {
				var result struct {
					Pending hexutil.Uint `json:"pending"`
					Queued  hexutil.Uint `json:"queued"`
				}
				if err := t.rpc.CallContext(ctx, &result, "txpool_status"); err != nil {
					return err
				}
				return nil
			},
		},
	},
}

// TxpoolContent stores a list of all tests against the method.
var TxpoolContent = MethodTests{
	"txpool_content",
	[]Test{
		{
			Name:     "get-content",
			About:    "retrieves the transaction pool content",
			SpecOnly: true,
			Run: func(ctx context.Context, t *T) error {
				var result struct {
					Pending map[common.Address]map[string]any `json:"pending"`
					Queued  map[common.Address]map[string]any `json:"queued"`
				}
				if err := t.rpc.CallContext(ctx, &result, "txpool_content"); err != nil {
					return err
				}
				return nil
			},
		},
	},
}

// TxpoolContentFrom stores a list of all tests against the method.
var TxpoolContentFrom = MethodTests{
	"txpool_contentFrom",
	[]Test{
		{
			Name:     "get-content-from-address",
			About:    "retrieves pending transactions from a specific address",
			SpecOnly: true,
			Run: func(ctx context.Context, t *T) error {
				var result struct {
					Pending map[string]any `json:"pending"`
					Queued  map[string]any `json:"queued"`
				}
				// Use a known address from the test chain
				addr := common.HexToAddress("0x0000000000000000000000000000000000000000")
				if err := t.rpc.CallContext(ctx, &result, "txpool_contentFrom", addr); err != nil {
					return err
				}
				return nil
			},
		},
	},
}
