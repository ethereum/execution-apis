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
