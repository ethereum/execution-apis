// traces SHL, SHR, SAR and EXTCODEHASH, each in its own child call with the default struct logger, at the last block before Constantinople
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"debug_traceCall","params":[{"from":"0x0c2c51a0990aee1d73c1228de158688341557508","gas":"0x100000","to":"0x00000000000000000000000000000000000000c1"},"0xb",{"stateOverrides":{"0x00000000000000000000000000000000000000c1":{"code":"0x6000600060006000600060d1614000f1506000600060006000600060d2614000f1506000600060006000600060d3614000f1506000600060006000600060d4614000f15000"},"0x00000000000000000000000000000000000000d1":{"code":"0x600160011b5000"},"0x00000000000000000000000000000000000000d2":{"code":"0x600160011c5000"},"0x00000000000000000000000000000000000000d3":{"code":"0x600160011d5000"},"0x00000000000000000000000000000000000000d4":{"code":"0x303f5000"}}}]}
<< {"jsonrpc":"2.0","id":1,"result":{"gas":89428,"failed":false,"returnValue":"0x","structLogs":[{"pc":0,"op":"PUSH1","gas":1027576,"gasCost":3,"depth":1,"stack":[]},{"pc":2,"op":"PUSH1","gas":1027573,"gasCost":3,"depth":1,"stack":["0x0"]},{"pc":4,"op":"PUSH1","gas":1027570,"gasCost":3,"depth":1,"stack":["0x0","0x0"]},{"pc":6,"op":"PUSH1","gas":1027567,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0"]},{"pc":8,"op":"PUSH1","gas":1027564,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0"]},{"pc":10,"op":"PUSH1","gas":1027561,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0"]},{"pc":12,"op":"PUSH2","gas":1027558,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd1"]},{"pc":15,"op":"CALL","gas":1027555,"gasCost":17084,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd1","0x4000"]},{"pc":0,"op":"PUSH1","gas":16384,"gasCost":3,"depth":2,"stack":[]},{"pc":2,"op":"PUSH1","gas":16381,"gasCost":3,"depth":2,"stack":["0x1"]},{"pc":4,"op":"opcode 0x1b not defined","gas":16378,"gasCost":0,"depth":2,"error":"invalid opcode: SHL","stack":["0x1","0x1"]},{"pc":16,"op":"POP","gas":1010471,"gasCost":2,"depth":1,"stack":["0x0"]},{"pc":17,"op":"PUSH1","gas":1010469,"gasCost":3,"depth":1,"stack":[]},{"pc":19,"op":"PUSH1","gas":1010466,"gasCost":3,"depth":1,"stack":["0x0"]},{"pc":21,"op":"PUSH1","gas":1010463,"gasCost":3,"depth":1,"stack":["0x0","0x0"]},{"pc":23,"op":"PUSH1","gas":1010460,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0"]},{"pc":25,"op":"PUSH1","gas":1010457,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0"]},{"pc":27,"op":"PUSH1","gas":1010454,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0"]},{"pc":29,"op":"PUSH2","gas":1010451,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd2"]},{"pc":32,"op":"CALL","gas":1010448,"gasCost":17084,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd2","0x4000"]},{"pc":0,"op":"PUSH1","gas":16384,"gasCost":3,"depth":2,"stack":[]},{"pc":2,"op":"PUSH1","gas":16381,"gasCost":3,"depth":2,"stack":["0x1"]},{"pc":4,"op":"opcode 0x1c not defined","gas":16378,"gasCost":0,"depth":2,"error":"invalid opcode: SHR","stack":["0x1","0x1"]},{"pc":33,"op":"POP","gas":993364,"gasCost":2,"depth":1,"stack":["0x0"]},{"pc":34,"op":"PUSH1","gas":993362,"gasCost":3,"depth":1,"stack":[]},{"pc":36,"op":"PUSH1","gas":993359,"gasCost":3,"depth":1,"stack":["0x0"]},{"pc":38,"op":"PUSH1","gas":993356,"gasCost":3,"depth":1,"stack":["0x0","0x0"]},{"pc":40,"op":"PUSH1","gas":993353,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0"]},{"pc":42,"op":"PUSH1","gas":993350,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0"]},{"pc":44,"op":"PUSH1","gas":993347,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0"]},{"pc":46,"op":"PUSH2","gas":993344,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd3"]},{"pc":49,"op":"CALL","gas":993341,"gasCost":17084,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd3","0x4000"]},{"pc":0,"op":"PUSH1","gas":16384,"gasCost":3,"depth":2,"stack":[]},{"pc":2,"op":"PUSH1","gas":16381,"gasCost":3,"depth":2,"stack":["0x1"]},{"pc":4,"op":"opcode 0x1d not defined","gas":16378,"gasCost":0,"depth":2,"error":"invalid opcode: SAR","stack":["0x1","0x1"]},{"pc":50,"op":"POP","gas":976257,"gasCost":2,"depth":1,"stack":["0x0"]},{"pc":51,"op":"PUSH1","gas":976255,"gasCost":3,"depth":1,"stack":[]},{"pc":53,"op":"PUSH1","gas":976252,"gasCost":3,"depth":1,"stack":["0x0"]},{"pc":55,"op":"PUSH1","gas":976249,"gasCost":3,"depth":1,"stack":["0x0","0x0"]},{"pc":57,"op":"PUSH1","gas":976246,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0"]},{"pc":59,"op":"PUSH1","gas":976243,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0"]},{"pc":61,"op":"PUSH1","gas":976240,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0"]},{"pc":63,"op":"PUSH2","gas":976237,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd4"]},{"pc":66,"op":"CALL","gas":976234,"gasCost":17084,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd4","0x4000"]},{"pc":0,"op":"ADDRESS","gas":16384,"gasCost":2,"depth":2,"stack":[]},{"pc":1,"op":"opcode 0x3f not defined","gas":16382,"gasCost":0,"depth":2,"error":"invalid opcode: EXTCODEHASH","stack":["0xd4"]},{"pc":67,"op":"POP","gas":959150,"gasCost":2,"depth":1,"stack":["0x0"]},{"pc":68,"op":"STOP","gas":959148,"gasCost":0,"depth":1,"stack":[]}]}}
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
