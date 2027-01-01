package spec_test

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/execution-apis/tools/spec"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/ethereum/go-ethereum/core/txpool/blobpool"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/crypto/kzg4844"
	"github.com/ethereum/go-ethereum/eth"
	"github.com/ethereum/go-ethereum/eth/catalyst"
	"github.com/ethereum/go-ethereum/eth/ethconfig"
	"github.com/ethereum/go-ethereum/node"
	"github.com/ethereum/go-ethereum/p2p"
	"github.com/ethereum/go-ethereum/params"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/holiman/uint256"
)

// Exercise the real Geth Engine API, pool and cache. Only cell 0 is inserted;
// the full blob is used to construct valid test data but never given to Geth.
// Clear is a test-only storage control, not a simulation of custody-change
// timing or a JSON-RPC method. The identical request is replayed after eviction.
func TestGethBlobAvailabilityAfterLastCellRemoved(t *testing.T) {
	s, err := spec.Load("../../openrpc.json")
	if err != nil {
		t.Fatal("run make build before testing: ", err)
	}
	key, err := crypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	config := *params.MergedTestChainConfig
	stack, err := node.New(&node.Config{DataDir: t.TempDir(), P2P: p2p.Config{NoDiscovery: true, MaxPeers: 0, ListenAddr: ""}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stack.Close() })
	cfg := ethconfig.Defaults
	cfg.SyncMode = ethconfig.FullSync
	cfg.Genesis = &core.Genesis{
		Config: &config, Difficulty: common.Big0,
		Alloc: types.GenesisAlloc{
			crypto.PubkeyToAddress(key.PublicKey): {Balance: new(big.Int).Lsh(big.NewInt(1), 100)},
		},
	}
	backend, err := eth.New(stack, &cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := stack.Start(); err != nil {
		t.Fatal(err)
	}
	backend.SetSynced()

	blob := kzg4844.Blob{1}
	commitment, err := kzg4844.BlobToCommitment(&blob)
	if err != nil {
		t.Fatal(err)
	}
	proofs, err := kzg4844.ComputeCellProofs(&blob)
	if err != nil {
		t.Fatal(err)
	}
	cells, err := kzg4844.ComputeCells([]kzg4844.Blob{blob})
	if err != nil {
		t.Fatal(err)
	}
	hash := common.Hash(kzg4844.CalcBlobHashV1(sha256.New(), &commitment))
	custody := types.NewCustodyBitmap([]uint64{0})
	tx := types.MustSignNewTx(key, types.LatestSigner(&config), &types.BlobTx{
		ChainID: uint256.MustFromBig(config.ChainID), Gas: 21000,
		GasTipCap: uint256.NewInt(1), GasFeeCap: uint256.NewInt(10000000000),
		BlobFeeCap: uint256.NewInt(1000), Value: uint256.NewInt(0),
		BlobHashes: []common.Hash{hash},
	})
	if err := backend.BlobTxPool().AddPooledTx(&blobpool.BlobTxForPool{
		Tx: tx,
		CellSidecar: &types.BlobTxCellSidecar{
			Version: types.BlobSidecarVersion1, Custody: custody,
			Cells: []kzg4844.Cell{cells[0]}, Commitments: []kzg4844.Commitment{commitment}, Proofs: proofs,
		},
	}); err != nil {
		t.Fatal(err)
	}
	if got := backend.BlobTxPool().GetCustody(tx.Hash()); got == nil || *got != custody {
		t.Fatalf("expected exactly cell 0 in custody, got %v", got)
	}

	server := rpc.NewServer()
	t.Cleanup(server.Stop)
	if err := server.RegisterName("engine", catalyst.NewConsensusAPIWithoutHeartbeat(backend)); err != nil {
		t.Fatal(err)
	}
	client := rpc.DialInProc(server)
	t.Cleanup(client.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	query := func(mask types.CustodyBitmap) json.RawMessage {
		t.Helper()
		var result json.RawMessage
		if err := client.CallContext(ctx, &result, "engine_getBlobsV4", []common.Hash{hash}, mask); err != nil {
			t.Fatal(err)
		}
		request, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": 1, "method": "engine_getBlobsV4", "params": []any{[]common.Hash{hash}, mask},
		})
		if err != nil {
			t.Fatal(err)
		}
		checker := spec.NewChecker(s)
		checker.SetCheckArgs(true)
		if err := checker.Request(request); err != nil {
			t.Fatal(err)
		}
		if err := checker.Response(append(append([]byte(`{"jsonrpc":"2.0","id":1,"result":`), result...), '}')); err != nil {
			t.Fatal(err)
		}
		return result
	}
	// Positive control: the one retained cell really is serviceable.
	var served []struct {
		Cells  []*string `json:"blob_cells"`
		Proofs []*string `json:"proofs"`
	}
	if err := json.Unmarshal(query(custody), &served); err != nil {
		t.Fatal(err)
	}
	if len(served) != 1 || len(served[0].Cells) != 1 || served[0].Cells[0] == nil || len(served[0].Proofs) != 1 || served[0].Proofs[0] == nil {
		t.Fatal("retained cell and proof were not serviceable")
	}
	selection := types.NewCustodyBitmap([]uint64{64})
	const partial = `[{"blob_cells":[null],"proofs":[null]}]`
	if got := string(query(selection)); got != partial {
		t.Fatalf("before removing last cell: got %s, want %s", got, partial)
	}
	t.Logf("before removing last cell: %s", partial)
	backend.BlobTxPool().Clear()
	if backend.BlobTxPool().GetCustody(tx.Hash()) != nil {
		t.Fatal("pool still contains the removed transaction")
	}
	// Allow the real cache to evict any entry it loaded before Clear. A stale
	// partial response is allowed only during this bounded cache-drain period.
	for {
		got := string(query(selection))
		if got == `[null]` {
			t.Logf("after removing last cell: %s", got)
			break
		}
		if got != partial {
			t.Fatalf("after removing last cell: unexpected response %s", got)
		}
		select {
		case <-ctx.Done():
			t.Fatal("last cell remained serviceable after pool removal: ", ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
	if got := string(query(custody)); got != `[null]` {
		t.Fatalf("removed cell is still serviceable: %s", got)
	}
}
