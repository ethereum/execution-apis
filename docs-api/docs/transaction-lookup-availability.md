# Transaction lookup availability

This draft resolves the transaction lookup portion of [#1034](https://github.com/ethereum/execution-apis/issues/1034).
The proposed allocation of error `4445` requires client agreement.

Apply the following rules in order. A known result is useful even while unrelated
history is being indexed. A lookup error concerns the node's ability to answer;
it does not establish whether the transaction was broadcast or executed.

| Condition | `eth_getTransactionByHash` | `eth_getTransactionReceipt` |
| --- | --- | --- |
| Canonical record and requested data available | Canonical transaction | Canonical receipt |
| Canonical inclusion known; requested data pruned, even while unrelated history is indexing | Error `4444` | Error `4444` |
| No canonical record found; transaction in pool | Pending transaction | `null` |
| No record found; served history's transaction index incomplete | Error `4445` | Error `4445` |
| Index complete; relevant history unavailable due to pruning | Error `4444` | Error `4444` |
| Complete index and available history establish absence | `null` | `null` |

If the index proves a canonical inclusion but the requested transaction or receipt
has been pruned, return `4444`. A known orphaned block must never be returned as
a canonical inclusion. Indexing and pruning errors do not permit returning stale
canonical metadata after a reorganization.

A lookup contains no block range. If pruning prevents a node from distinguishing
an unknown hash from a pruned transaction, this proposal deliberately returns
`4444` rather than claiming absence. Nodes that retain an adequate historical
index can still return `null` when that index proves absence. Whether this cost
to callers of non-archive nodes is acceptable needs explicit client agreement.

No retry delay is implied by either code. `4445` can be retried when indexing has
advanced; `4444` generally requires a node that retains the requested history.
An error must not trigger an automatic resubmission of a transaction.

The accompanying schema tests validate that both methods accept both error codes
and reject unallocated codes. They do not simulate a client's pruning or indexing
state. End-to-end fixture generation requires a client with the agreed semantics
and controllable index/pruning state. Block-by-hash methods remain a separate
decision because their indexes and availability are different.
