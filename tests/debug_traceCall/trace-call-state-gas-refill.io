// traces two calls to a contract that toggles a storage slot at Amsterdam; the first SSTORE has a positive stateGasCost, the second a negative one, and the refill raises the stateGasReservoir of the next step
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"debug_traceCall","params":[{"from":"0x0c2c51a0990aee1d73c1228de158688341557508","gas":"0x100000","to":"0x00000000000000000000000000000000000000c1"},"0x3c",{"stateOverrides":{"0x00000000000000000000000000000000000000c1":{"code":"0x6000600060006000600060c262040000f1506000600060006000600060c262040000f15000"},"0x00000000000000000000000000000000000000c2":{"code":"0x6001541560015500"}}}]}
<< {"jsonrpc":"2.0","id":1,"result":{"gas":24452,"failed":false,"returnValue":"0x","structLogs":[{"pc":0,"op":"PUSH1","gas":1033576,"gasCost":3,"depth":1,"stack":[]},{"pc":2,"op":"PUSH1","gas":1033573,"gasCost":3,"depth":1,"stack":["0x0"]},{"pc":4,"op":"PUSH1","gas":1033570,"gasCost":3,"depth":1,"stack":["0x0","0x0"]},{"pc":6,"op":"PUSH1","gas":1033567,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0"]},{"pc":8,"op":"PUSH1","gas":1033564,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0"]},{"pc":10,"op":"PUSH1","gas":1033561,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0"]},{"pc":12,"op":"PUSH3","gas":1033558,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xc2"]},{"pc":16,"op":"CALL","gas":1033555,"gasCost":265144,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xc2","0x40000"]},{"pc":0,"op":"PUSH1","gas":262144,"gasCost":3,"depth":2,"stack":[]},{"pc":2,"op":"SLOAD","gas":262141,"gasCost":2100,"depth":2,"stack":["0x1"],"storage":{"0x0000000000000000000000000000000000000000000000000000000000000001":"0x0000000000000000000000000000000000000000000000000000000000000000"}},{"pc":3,"op":"ISZERO","gas":260041,"gasCost":3,"depth":2,"stack":["0x0"]},{"pc":4,"op":"PUSH1","gas":260038,"gasCost":3,"depth":2,"stack":["0x1"]},{"pc":6,"op":"SSTORE","gas":260035,"gasCost":10100,"stateGasCost":97920,"depth":2,"stack":["0x1","0x1"],"storage":{"0x0000000000000000000000000000000000000000000000000000000000000001":"0x0000000000000000000000000000000000000000000000000000000000000001"}},{"pc":7,"op":"STOP","gas":152015,"gasCost":0,"depth":2,"stack":[]},{"pc":17,"op":"POP","gas":920426,"gasCost":2,"depth":1,"stack":["0x1"]},{"pc":18,"op":"PUSH1","gas":920424,"gasCost":3,"depth":1,"stack":[]},{"pc":20,"op":"PUSH1","gas":920421,"gasCost":3,"depth":1,"stack":["0x0"]},{"pc":22,"op":"PUSH1","gas":920418,"gasCost":3,"depth":1,"stack":["0x0","0x0"]},{"pc":24,"op":"PUSH1","gas":920415,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0"]},{"pc":26,"op":"PUSH1","gas":920412,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0"]},{"pc":28,"op":"PUSH1","gas":920409,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0"]},{"pc":30,"op":"PUSH3","gas":920406,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xc2"]},{"pc":34,"op":"CALL","gas":920403,"gasCost":262244,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xc2","0x40000"]},{"pc":0,"op":"PUSH1","gas":262144,"gasCost":3,"depth":2,"stack":[]},{"pc":2,"op":"SLOAD","gas":262141,"gasCost":100,"depth":2,"stack":["0x1"],"storage":{"0x0000000000000000000000000000000000000000000000000000000000000001":"0x0000000000000000000000000000000000000000000000000000000000000001"}},{"pc":3,"op":"ISZERO","gas":262041,"gasCost":3,"depth":2,"stack":["0x1"]},{"pc":4,"op":"PUSH1","gas":262038,"gasCost":3,"depth":2,"stack":["0x0"]},{"pc":6,"op":"SSTORE","gas":262035,"gasCost":100,"stateGasCost":-97920,"depth":2,"stack":["0x0","0x1"],"storage":{"0x0000000000000000000000000000000000000000000000000000000000000001":"0x0000000000000000000000000000000000000000000000000000000000000000"},"refund":10000},{"pc":7,"op":"STOP","gas":261935,"gasCost":0,"stateGasReservoir":97920,"depth":2,"stack":[],"refund":10000},{"pc":35,"op":"POP","gas":1018014,"gasCost":2,"depth":1,"stack":["0x1"],"refund":10000},{"pc":36,"op":"STOP","gas":1018012,"gasCost":0,"depth":1,"stack":[],"refund":10000}],"regularGasUsed":30564,"stateGasUsed":0,"gasRefund":6112}}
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
