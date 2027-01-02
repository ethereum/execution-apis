// CALLDATASIZE needs 2 gas with 1 left and reports cost 0
>> {"jsonrpc":"2.0","id":1,"method":"trace_call","params":[{"gas":"0xcf1b","input":"0x36"},["trace","vmTrace"],"0x38"]}
<< {"jsonrpc":"2.0","id":1,"result":{"output":"0x","trace":[{"action":{"from":"0x0000000000000000000000000000000000000000","gas":"0x1","init":"0x36","value":"0x0","creationMethod":"create"},"result":null,"error":"Out of gas","subtraces":0,"traceAddress":[],"type":"create"}],"stateDiff":null,"vmTrace":{"code":"0x36","ops":[{"pc":0,"cost":0,"ex":null,"sub":null,"op":"CALLDATASIZE"}]}}}
