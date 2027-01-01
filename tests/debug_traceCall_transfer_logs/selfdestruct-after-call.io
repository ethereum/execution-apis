// EIP-7708 transfer log placement: selfdestruct-after-call
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"debug_traceCall","params":[{"from":"0x1000000000000000000000000000000000000001","gas":"0x100000","to":"0x1000000000000000000000000000000000000002","value":"0x0"},"latest",{"stateOverrides":{"0x1000000000000000000000000000000000000001":{"balance":"0x100000000000000000"},"0x1000000000000000000000000000000000000002":{"balance":"0x5","code":"0x6000600060006000600073100000000000000000000000000000000000000361fffff150731000000000000000000000000000000000000003ff","nonce":"0x0"},"0x1000000000000000000000000000000000000003":{"code":"0x00"}},"tracer":"callTracer","tracerConfig":{"withLog":true}}]}
<< {"jsonrpc":"2.0","id":1,"result":{"from":"0x1000000000000000000000000000000000000001","gas":"0x100000","gasUsed":"0x59f2","to":"0x1000000000000000000000000000000000000002","input":"0x","calls":[{"from":"0x1000000000000000000000000000000000000002","gas":"0xffff","gasUsed":"0x0","to":"0x1000000000000000000000000000000000000003","input":"0x","value":"0x0","regularGasUsed":"0x0","stateGasUsed":"0x0","stateGasReservoir":"0x0","type":"CALL"},{"from":"0x1000000000000000000000000000000000000002","gas":"0x0","gasUsed":"0x0","to":"0x1000000000000000000000000000000000000003","input":"0x","value":"0x5","regularGasUsed":"0x0","stateGasUsed":"0x0","stateGasReservoir":"0x0","type":"SELFDESTRUCT"}],"logs":[{"address":"0xfffffffffffffffffffffffffffffffffffffffe","topics":["0xddf252ad1be2c89b69c2b068fc378daa952ba7f163c4a11628f55a4df523b3ef","0x0000000000000000000000001000000000000000000000000000000000000002","0x0000000000000000000000001000000000000000000000000000000000000003"],"data":"0x0000000000000000000000000000000000000000000000000000000000000005","index":"0x0","position":"0x1"}],"value":"0x0","regularGasUsed":"0x59f2","stateGasUsed":"0x0","gasRefund":"0x0","stateGasReservoir":"0x0","type":"CALL"}}
--

let method;
for (const m of messages) {
    if (m.send) {
        method = m.send.method;
        continue;
    }
    if (!method.startsWith("debug_trace")) continue;
    if (m.response.error) throw new Error("unexpected error response: " + JSON.stringify(m.response.error));
    const result = m.response.result;
    openrpc.validate("#/components/schemas/CallFrame", result);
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
