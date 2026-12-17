// traces TSTORE, TLOAD, MCOPY, BLOBHASH and BLOBBASEFEE, each in its own child call with the default struct logger, at the last block before Cancun
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"debug_traceCall","params":[{"from":"0x0c2c51a0990aee1d73c1228de158688341557508","gas":"0x100000","to":"0x00000000000000000000000000000000000000c1"},"0x29",{"stateOverrides":{"0x00000000000000000000000000000000000000c1":{"code":"0x6000600060006000600060d1614000f1506000600060006000600060d2614000f1506000600060006000600060d3614000f1506000600060006000600060d4614000f1506000600060006000600060d5614000f15000"},"0x00000000000000000000000000000000000000d1":{"code":"0x600160005d00"},"0x00000000000000000000000000000000000000d2":{"code":"0x60005c5000"},"0x00000000000000000000000000000000000000d3":{"code":"0x6001600060005e00"},"0x00000000000000000000000000000000000000d4":{"code":"0x6000495000"},"0x00000000000000000000000000000000000000d5":{"code":"0x4a5000"}}}]}
<< {"jsonrpc":"2.0","id":1,"result":{"gas":116035,"failed":false,"returnValue":"0x","structLogs":[{"pc":0,"op":"PUSH1","gas":1027576,"gasCost":3,"depth":1,"stack":[]},{"pc":2,"op":"PUSH1","gas":1027573,"gasCost":3,"depth":1,"stack":["0x0"]},{"pc":4,"op":"PUSH1","gas":1027570,"gasCost":3,"depth":1,"stack":["0x0","0x0"]},{"pc":6,"op":"PUSH1","gas":1027567,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0"]},{"pc":8,"op":"PUSH1","gas":1027564,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0"]},{"pc":10,"op":"PUSH1","gas":1027561,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0"]},{"pc":12,"op":"PUSH2","gas":1027558,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd1"]},{"pc":15,"op":"CALL","gas":1027555,"gasCost":18984,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd1","0x4000"]},{"pc":0,"op":"PUSH1","gas":16384,"gasCost":3,"depth":2,"stack":[]},{"pc":2,"op":"PUSH1","gas":16381,"gasCost":3,"depth":2,"stack":["0x1"]},{"pc":4,"op":"opcode 0x5d not defined","gas":16378,"gasCost":0,"depth":2,"error":"invalid opcode: TSTORE","stack":["0x1","0x0"]},{"pc":16,"op":"POP","gas":1008571,"gasCost":2,"depth":1,"stack":["0x0"]},{"pc":17,"op":"PUSH1","gas":1008569,"gasCost":3,"depth":1,"stack":[]},{"pc":19,"op":"PUSH1","gas":1008566,"gasCost":3,"depth":1,"stack":["0x0"]},{"pc":21,"op":"PUSH1","gas":1008563,"gasCost":3,"depth":1,"stack":["0x0","0x0"]},{"pc":23,"op":"PUSH1","gas":1008560,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0"]},{"pc":25,"op":"PUSH1","gas":1008557,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0"]},{"pc":27,"op":"PUSH1","gas":1008554,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0"]},{"pc":29,"op":"PUSH2","gas":1008551,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd2"]},{"pc":32,"op":"CALL","gas":1008548,"gasCost":18984,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd2","0x4000"]},{"pc":0,"op":"PUSH1","gas":16384,"gasCost":3,"depth":2,"stack":[]},{"pc":2,"op":"opcode 0x5c not defined","gas":16381,"gasCost":0,"depth":2,"error":"invalid opcode: TLOAD","stack":["0x0"]},{"pc":33,"op":"POP","gas":989564,"gasCost":2,"depth":1,"stack":["0x0"]},{"pc":34,"op":"PUSH1","gas":989562,"gasCost":3,"depth":1,"stack":[]},{"pc":36,"op":"PUSH1","gas":989559,"gasCost":3,"depth":1,"stack":["0x0"]},{"pc":38,"op":"PUSH1","gas":989556,"gasCost":3,"depth":1,"stack":["0x0","0x0"]},{"pc":40,"op":"PUSH1","gas":989553,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0"]},{"pc":42,"op":"PUSH1","gas":989550,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0"]},{"pc":44,"op":"PUSH1","gas":989547,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0"]},{"pc":46,"op":"PUSH2","gas":989544,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd3"]},{"pc":49,"op":"CALL","gas":989541,"gasCost":18984,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd3","0x4000"]},{"pc":0,"op":"PUSH1","gas":16384,"gasCost":3,"depth":2,"stack":[]},{"pc":2,"op":"PUSH1","gas":16381,"gasCost":3,"depth":2,"stack":["0x1"]},{"pc":4,"op":"PUSH1","gas":16378,"gasCost":3,"depth":2,"stack":["0x1","0x0"]},{"pc":6,"op":"opcode 0x5e not defined","gas":16375,"gasCost":0,"depth":2,"error":"invalid opcode: MCOPY","stack":["0x1","0x0","0x0"]},{"pc":50,"op":"POP","gas":970557,"gasCost":2,"depth":1,"stack":["0x0"]},{"pc":51,"op":"PUSH1","gas":970555,"gasCost":3,"depth":1,"stack":[]},{"pc":53,"op":"PUSH1","gas":970552,"gasCost":3,"depth":1,"stack":["0x0"]},{"pc":55,"op":"PUSH1","gas":970549,"gasCost":3,"depth":1,"stack":["0x0","0x0"]},{"pc":57,"op":"PUSH1","gas":970546,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0"]},{"pc":59,"op":"PUSH1","gas":970543,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0"]},{"pc":61,"op":"PUSH1","gas":970540,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0"]},{"pc":63,"op":"PUSH2","gas":970537,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd4"]},{"pc":66,"op":"CALL","gas":970534,"gasCost":18984,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd4","0x4000"]},{"pc":0,"op":"PUSH1","gas":16384,"gasCost":3,"depth":2,"stack":[]},{"pc":2,"op":"opcode 0x49 not defined","gas":16381,"gasCost":0,"depth":2,"error":"invalid opcode: BLOBHASH","stack":["0x0"]},{"pc":67,"op":"POP","gas":951550,"gasCost":2,"depth":1,"stack":["0x0"]},{"pc":68,"op":"PUSH1","gas":951548,"gasCost":3,"depth":1,"stack":[]},{"pc":70,"op":"PUSH1","gas":951545,"gasCost":3,"depth":1,"stack":["0x0"]},{"pc":72,"op":"PUSH1","gas":951542,"gasCost":3,"depth":1,"stack":["0x0","0x0"]},{"pc":74,"op":"PUSH1","gas":951539,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0"]},{"pc":76,"op":"PUSH1","gas":951536,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0"]},{"pc":78,"op":"PUSH1","gas":951533,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0"]},{"pc":80,"op":"PUSH2","gas":951530,"gasCost":3,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd5"]},{"pc":83,"op":"CALL","gas":951527,"gasCost":18984,"depth":1,"stack":["0x0","0x0","0x0","0x0","0x0","0xd5","0x4000"]},{"pc":0,"op":"opcode 0x4a not defined","gas":16384,"gasCost":0,"depth":2,"error":"invalid opcode: BLOBBASEFEE","stack":[]},{"pc":84,"op":"POP","gas":932543,"gasCost":2,"depth":1,"stack":["0x0"]},{"pc":85,"op":"STOP","gas":932541,"gasCost":0,"depth":1,"stack":[]}]}}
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
