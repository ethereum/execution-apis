# JSON-RPC request validation

This text proposes the E1, E2 and P1–P3 rules in
[#1049](https://github.com/ethereum/execution-apis/issues/1049). It applies to
the JSON-RPC methods outside the Engine API, whose binding is specified
separately. Narrowing previously accepted inputs requires the v1 compatibility
decision. The HTTP binding (E3) remains outside this change.

The `jsonrpc` member MUST be the string `"2.0"`. Missing, null, numeric, or
different string versions MUST produce `-32600`. When a response is required,
its ID MUST preserve the request's string, number, or null ID. Method names
MUST match exactly; changing case or trimming whitespace is not permitted.
An unknown name MUST produce `-32601`.

A server MUST reject the following parameter values with `-32602` before
running the method:

- Unprefixed quantities where `uint` is required, except the compatibility
  decisions concerning fee-history block counts and filter identifiers.
- JSON numbers where a block number or tag is required, and block tags with
  incorrect letter case.
- Strings where booleans are required.
- Values that do not encode exactly 32 bytes where `hash32` is required.
- Null for a required parameter whose schema excludes null.
- A parameter-object member whose JSON type is not allowed by its schema.
  Null-valued object members require their own schema-specific handling.

For batches these rules apply to individual requests. Notifications follow
JSON-RPC's notification rules and MUST NOT receive responses merely because
their method or parameters are invalid. The new `.io` fixtures cover individual
calls; they do not claim batch or notification conformance coverage.

The fixture generator sends raw JSON so its RPC library cannot repair malformed
envelopes. Fixture scripts compare error codes and IDs while allowing client
error-message wording to differ. The checker continues to reject a method-not-found
response for a correctly named method declared in the specification. Strict
argument checking still rejects malformed requests; ordinary negative-fixture
checking requires the appropriate error instead of treating invalid input as a
fixture loading failure.

## Hive rollout dependency

The `rpc-compat` simulator builds its checker from the
`github.com/ethereum/execution-apis/tools` version in
`simulators/ethereum/rpc-compat/go.mod`. Selecting these fixtures with the
Docker build's `branch` argument does **not** update that Go dependency.
The older checker rejects unknown method names before it can validate their
expected `-32601` responses.

Before enabling `request_validation` in scheduled Hive runs, update that tools
dependency to a revision containing this checker change, regenerate `go.sum`,
and rebuild the simulator. Coordinate that update with the fixture merge;
do not interpret results from the old checker as client conformance results.
The v1/client agreement for the proposed request rules is a separate gate.

For pre-merge testing, check out this branch locally and use an uncommitted
`go.mod` replacement in Hive's `simulators/ethereum/rpc-compat` directory:

```sh
go mod edit -replace github.com/ethereum/execution-apis/tools=/absolute/path/to/execution-apis/tools
go mod tidy
go test ./...
go build .
```

Use the same execution-apis checkout for the generated specification and
fixtures. After merge, remove the replacement and pin the merged tools commit
with `go get github.com/ethereum/execution-apis/tools@<merged-commit>`; commit
the resulting module files in Hive. Rebuild the simulator image before rerunning.

`TestRequestValidationFixturesThroughChecker` replays all 14 stored fixtures
through the checker and their scripts. This verifies checker/fixture integration,
not a live client run. Live Hive results must separately record the Hive commit,
tools revision, fixture revision and each client revision.
