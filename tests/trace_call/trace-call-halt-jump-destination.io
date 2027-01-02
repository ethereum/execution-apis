// JUMP to an invalid destination reports cost 0 even though gas metering succeeded
// Standalone until geth reports cost 0 for faults after metering.
>> {"jsonrpc":"2.0","id":1,"method":"trace_call","params":[{"gas":"0x186a0","input":"0x600556"},["trace","vmTrace"],"0x38"]}
<< {"jsonrpc":"2.0","id":1,"result":{"output":"0x","trace":[{"action":{"from":"0x0000000000000000000000000000000000000000","gas":"0xb766","init":"0x600556","value":"0x0","creationMethod":"create"},"result":null,"error":"Bad jump destination","subtraces":0,"traceAddress":[],"type":"create"}],"stateDiff":null,"vmTrace":{"code":"0x600556","ops":[{"pc":0,"cost":3,"ex":{"used":46947,"push":["0x5"],"mem":null,"store":null},"sub":null,"op":"PUSH1"},{"pc":2,"cost":0,"ex":null,"sub":null,"op":"JUMP"}]}}}
