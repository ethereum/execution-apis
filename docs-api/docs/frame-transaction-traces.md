# Frame transaction traces

This page specifies how the `debug_trace*` and `trace_*` methods render an [EIP-8141](https://eips.ethereum.org/EIPS/eip-8141) frame
transaction. It is provisional until at least two clients implement it.

A frame transaction has no single top-level call. Each frame runs as its own
top-level call, in frame order. The trace keeps one tree per transaction by
putting every frame under one synthetic root call. Tooling that walks `calls`
or `traceAddress` recursively therefore picks up all frames with no change.

The per-frame fields of the receipt (`payer`, `frameReceipts`) are the source of
truth for frame status, payer, and per-dimension gas. A trace repeats only the
execution gas of each frame. A consumer joins frame `i` of the trace to
`frameReceipts[i]` by index. `calls[i].gasUsed` is not `frameReceipts[i].gasUsed`,
which also includes state gas.

## Terms

- `ENTRY_POINT` is `0x00000000000000000000000000000000000000aa`, as defined by
  EIP-8141.
- The resolved target of a frame is `frame.target`, or `tx.sender` when
  `frame.target` is empty.
- The gas limit of a frame is `frame.limits.execution`.
- The gas used by a frame is its `gas_used.execution` in EIP-8141, as reported
  in `frameReceipts[i].executionGasUsed`. It does not change after the frame
  completes. The gas used by a `PROOF` frame is always its gas limit, because
  EIP-8141 charges a proof frame its full `limits.execution`. State gas is
  not part of a frame's trace gas; it stays in
  `frameReceipts[i].stateGasUsed`. A frame's state gas is final only when the
  transaction ends, because EIP-8141 lets a later frame reduce an earlier
  frame's `gas_used.state`, and the `GAS` opcode never observes state gas.
- Below the root, every gas quantity a tracer reports, including each call's
  `gas` and `gasUsed`, each `vmTrace` operation's `cost` and `ex.used`, and
  each `structLogs` step's `gas` and `gasCost`, MUST count execution gas only. State gas,
  including the state part of a code deposit or of an account creation, is
  drawn from the frame's state gas and appears in no call. State gas cannot
  spill into `gas_left`, because EIP-8141 does not apply the EIP-8037
  reservoir model within frame transactions, so a nested `gasUsed` never
  includes state gas.
- The transaction gas limit is the maximum gas EIP-8141 lets the transaction
  use: the intrinsic cost plus every frame's `limits.execution` and
  `limits.state`, or the calldata floor plus
  every state limit when that is higher. It is not the sum of the frame limits
  alone, which would be lower than the receipt `gasUsed` of a transaction that
  spends its full budget.
- The caller of a frame is `tx.sender` for a `SENDER` frame, and `ENTRY_POINT`
  for a `DEFAULT`, `VERIFY`, or `PROOF` frame, or for a `POST_TX` frame where
  EIP-7906 is active.
- A frame is static when its mode runs it as a `STATICCALL`: a `VERIFY` or
  `PROOF` frame, or a `POST_TX` frame where EIP-7906 is active.

## `callTracer`

The root call frame of a frame transaction MUST be:

| field | value |
|---|---|
| `type` | `CALL` |
| `from` | `tx.sender` |
| `to` | `ENTRY_POINT` |
| `value` | `0x0` |
| `input` | `0x` |
| `gas` | the transaction gas limit |
| `gasUsed` | the receipt `gasUsed` |

The root does not count execution gas only. Its `gas` is the transaction gas
limit. Its `gasUsed` is the receipt `gasUsed`, which includes state gas and is
taken after the refund and the calldata floor are applied. The root `gasUsed`
can therefore be less than the sum of `calls[i].gasUsed`.

The EIP-8037 gas fields that `callTracer` and the opcode tracer define for
other transactions, such as `regularGasUsed`, `stateGasUsed`, `gasRefund` and
`stateGasReservoir`, do not apply to frame transactions. Consumers read
per-dimension gas from `frameReceipts[i]`.

The root `calls` MUST have exactly one entry per entry of `tx.frames`, in frame
order. `calls[i]` is frame `i`:

| field | value |
|---|---|
| `type` | `STATICCALL` for a static frame, `CALL` otherwise |
| `from` | the caller of the frame |
| `to` | the resolved target |
| `value` | `frame.value`, omitted for a static frame |
| `input` | `frame.data` |
| `gas` | the gas limit of the frame |
| `gasUsed` | the gas used by the frame |

The `input` of a `PROOF` frame is its `frame.data`, the claim and the proof.

Calls made by the frame are nested under `calls[i]` as for any call frame.

Status and errors:

- `calls[i]` has an `error` if and only if `frameReceipts[i].status` is not
  `1`.
- A skipped frame (`frameReceipts[i].status` is `2`) has `error` set to
  `frame skipped`, `gasUsed` `0x0`, and no `calls`.
- A transaction that is invalid, for example because no frame approved a
  payer or a `VERIFY` or `PROOF` frame failed, has no receipt. A method that
  traces this transaction alone, such as `trace_rawTransaction`, returns an
  error, not a trace. A method that traces a block returns that error in the
  entry of this transaction.
- A frame that fails before it enters the EVM is still rendered from the
  transaction fields, with the error that ended it.
- A frame that succeeds without entering the EVM is rendered from the
  transaction fields with no `output` and no `calls`. A frame runs default code
  when its resolved target is neither a protocol verifier nor an active
  precompile and either has the empty code hash or, for a frame that is not a
  `PROOF` frame, is delegated to the default code. Such a frame does not enter
  the EVM. This includes a `SENDER` or `DEFAULT` frame that calls an address
  with no code. A frame that is not a `PROOF` frame and targets an active
  precompile also runs without EVM code. A `PROOF` frame cannot succeed through
  default code. A `PROOF` frame that targets a protocol verifier is evaluated
  natively and does not enter the EVM. A `PROOF` frame that targets a contract
  verifier enters the EVM like any other frame.
- A frame that halts exceptionally after it enters the EVM, for example out of
  gas, has `gasUsed` equal to its gas limit, because EIP-8141 consumes its
  entire execution gas pool.
- The root has an `error` if and only if the receipt `status` is `0`. Its
  message is not specified.

Logs, when `withLog` is set:

- The logs of `calls[i]` and its nested calls MUST equal `frameReceipts[i].logs`.
- A frame rolled back by a failed atomic batch keeps status `1` in its receipt
  and has no logs, so its trace shows no logs and no `error`.

With `onlyTopCall`, the result is the root and its frame entries, without the
calls nested under them. This is an exception, for frame transactions only, to
the `CallTracerConfig` rule that reports the root only: each frame is a
top-level call, and the synthetic root alone has no call data.

## `trace_*`

The same tree is used in parity encoding:

- The trace at `traceAddress` `[]` is a `call` from `tx.sender` to
  `ENTRY_POINT` with `value` `0x0`, `input` `0x`, `action.gas` equal to the
  transaction gas limit, `result.gasUsed` equal to the receipt `gasUsed`, and
  `subtraces` equal to the number of frames.
- Frame `i` is at `traceAddress` `[i]`, and its nested calls are at
  `[i, ...]`.
- For frame `i`, `callType` is `staticcall` for a static frame and `call`
  otherwise. `from`, `to`, `input`, and `action.gas` follow the `callTracer`
  rules above, `value` is `frame.value` (`0x0` for a static frame, as for any
  `staticcall`), and `result.gasUsed` is the gas used by the frame.
- A frame that reverts has `error` `Reverted` and keeps its `result`, with
  `result.gasUsed` equal to the gas used by the frame and `result.output`
  equal to its revert data.
- A skipped frame, or a frame that fails before it enters the EVM, has its
  `action` and `error`, no `result`, and no subtraces, as for a call that fails
  before it executes. A skipped frame has `error` `frame skipped`. This label
  extends the `trace_*` failure labels for frame transactions only.
- A frame that succeeds without entering the EVM has its `action` and
  `result`, with `result.output` `0x`, and no subtraces.
- A frame that halts exceptionally after it enters the EVM, for example out of
  gas, has its `action` and `error`, and no `result`, as for any call that
  halts exceptionally.
- The root has an `error` if and only if the receipt `status` is `0`, as in
  `callTracer`. Its message is not specified. A failed root keeps its
  `result`, with `result.gasUsed` equal to the receipt `gasUsed` and
  `result.output` `0x`.

Because the root and every frame whose caller is `ENTRY_POINT` name
`ENTRY_POINT`, `trace_filter` with `toAddress` `[ENTRY_POINT]` returns the root
of every frame transaction, and `fromAddress` `[ENTRY_POINT]` returns every
frame except `SENDER` frames.

In `vmTrace`, the root has `code` `0x` and one synthetic operation per frame
that entered the EVM, in frame order. The `pc` of a synthetic operation is the
frame index, not a position in code, its `cost` is the frame gas limit, its
`ex.used` is `cost` minus the gas used by the frame, and its `sub` is the
frame's own `vmTrace`. Its `op` is `STATICCALL` for a static frame and `CALL`
otherwise, its `ex.push` is `[]`, and its `ex.mem` and `ex.store` are `null`.
Its `ex.used` is the frame's own unused execution gas rather than the root's
remaining gas. A frame that did not enter the EVM, whether skipped, failed, or
run as default code, has no operation.

In `stateDiff`, the transaction is one unit: it includes the payer's fee debit,
the beneficiary's fee credit, and the transaction's nonce consumption (the
sender's nonce, or its `NONCE_MANAGER` slots under EIP-8250), as for any
transaction.

## Opcode tracer

With no named tracer, `structLogs` holds the steps of every frame that entered
the EVM, in frame order. Each frame starts at `depth` `1`, as a top-level call
does. A frame that did not enter the EVM, whether skipped, failed, or run as
default code, adds no steps. `gas` is the receipt `gasUsed`, and `failed` is
`true` if and only if the receipt `status` is `0`. `returnValue` is `0x`,
because no single frame's return data is the transaction's. Consumers that need
frame boundaries read them from `callTracer`.

## `prestateTracer`

A frame transaction has no `to` and creates no contract from the sender nonce.
Besides `tx.sender` and the block beneficiary, the state it touches MUST
include:

- the resolved target of every frame, whether or not the frame ran, except a
  protocol verifier that a `PROOF` frame targets, since native verification
  reads no state;
- the payer, which is charged at approval even when the approving frame runs
  default code and never enters the EVM;
- where EIP-8250 is active and the transaction uses keyed nonces, every
  `NONCE_MANAGER` storage slot it consumes.

It MUST NOT include `ENTRY_POINT`, or an address derived from `tx.sender` and
its nonce, unless execution touched it.

In `diffMode`, the payer's fee debit appears in `pre` and `post` as the fee
debit of any other transaction's sender does. A keyed nonce consumed by the
transaction appears as a change to its `NONCE_MANAGER` slot, not to the nonce
of `tx.sender`.

## Transaction object

Wherever a frame transaction is returned as a transaction object, such as by
`eth_getTransactionByHash` or by `eth_getBlockByHash` with full transactions,
its `gas` MUST be the transaction gas limit. It therefore equals the root
`gas` of the transaction's `callTracer` trace.

## Example

A sponsored transaction with a `PROOF` frame for `SECP256K1_VERIFIER`, a
`VERIFY` frame for the sender, a `VERIFY` frame for the payer, and a `SENDER`
frame that reverts:

```json
{
  "type": "CALL",
  "from": "0x1111111111111111111111111111111111111111",
  "to": "0x00000000000000000000000000000000000000aa",
  "value": "0x0",
  "gas": "0x8a180",
  "gasUsed": "0x117d0",
  "input": "0x",
  "error": "frame failed",
  "calls": [
    {
      "type": "STATICCALL",
      "from": "0x00000000000000000000000000000000000000aa",
      "to": "0x00000000000000000000000000000000000081a1",
      "gas": "0xc1c",
      "gasUsed": "0xc1c",
      "input": "0x2020000000000000000000000000666666666666666666666666666666666666666600000000000000000000000000000000000000000000000000000000000000000144444444444444444444444444444444444444444444444444444444444444445555555555555555555555555555555555555555555555555555555555555555"
    },
    {
      "type": "STATICCALL",
      "from": "0x00000000000000000000000000000000000000aa",
      "to": "0x1111111111111111111111111111111111111111",
      "gas": "0x30d40",
      "gasUsed": "0x5208",
      "input": "0x"
    },
    {
      "type": "STATICCALL",
      "from": "0x00000000000000000000000000000000000000aa",
      "to": "0x2222222222222222222222222222222222222222",
      "gas": "0x30d40",
      "gasUsed": "0x61a8",
      "input": "0x"
    },
    {
      "type": "CALL",
      "from": "0x1111111111111111111111111111111111111111",
      "to": "0x3333333333333333333333333333333333333333",
      "value": "0x0",
      "gas": "0x186a0",
      "gasUsed": "0x2710",
      "input": "0xa9059cbb",
      "error": "execution reverted"
    }
  ]
}
```

The transaction has no signature list. The proof frame carries the claim that
the owner `0x6666...6666` of the contract account `0x1111...1111` signed the
signature hash, with an all-zero 32-byte `msg` that stands for that hash, and a
65-byte proof, so the intrinsic cost is `12532`. The sender `VERIFY` frame tests
the claim with `HASCLAIM`. The frame limits are `[3100, 0]`, `[200000, 0]`,
`[200000, 0]`, and `[100000, 50000]`. The reverted frame keeps no state gas and
no refund, so the receipt `gasUsed` is `12532 + 3100 + 56000`. Its receipt has
`payer` `0x2222...2222` and `frameReceipts[3].status` `0`. The root `error`
message is not specified; `frame failed` is illustrative.
