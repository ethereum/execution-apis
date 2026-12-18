// traces two calls that set and clear a slot. The first pays state gas from gas_left. The second reports negative stateGasUsed.
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"debug_traceCall","params":[{"from":"0x0c2c51a0990aee1d73c1228de158688341557508","gas":"0x100000","to":"0x00000000000000000000000000000000000000c1"},"latest",{"stateOverrides":{"0x00000000000000000000000000000000000000c1":{"code":"0x5f5f5f5f5f60c25af1505f5f5f5f5f60c25af15000","state":{}},"0x00000000000000000000000000000000000000c2":{"code":"0x6001541560015500","state":{}}},"tracer":"callTracer"}]}
<< {"jsonrpc":"2.0","id":1,"result":{"from":"0x0c2c51a0990aee1d73c1228de158688341557508","gas":"0x100000","gasUsed":"0x5f7a","to":"0x00000000000000000000000000000000000000c1","input":"0x","calls":[{"from":"0x00000000000000000000000000000000000000c1","gas":"0xf7abb","gasUsed":"0x1ae31","to":"0x00000000000000000000000000000000000000c2","input":"0x","value":"0x0","regularGasUsed":"0x2fb1","stateGasUsed":"0x17e80","stateGasReservoir":"0x0","type":"CALL"},{"from":"0x00000000000000000000000000000000000000c1","gas":"0xdd2d0","gasUsed":"0xd1","to":"0x00000000000000000000000000000000000000c2","input":"0x","value":"0x0","regularGasUsed":"0xd1","stateGasUsed":"-0x17e80","stateGasReservoir":"0x0","type":"CALL"}],"value":"0x0","regularGasUsed":"0x7758","stateGasUsed":"0x0","gasRefund":"0x17de","stateGasReservoir":"0x0","type":"CALL"}}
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
