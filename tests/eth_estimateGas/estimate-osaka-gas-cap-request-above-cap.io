// estimates a contract creation on an Osaka block with gas 2^25 in the request. The request is valid, the client uses 2^24 in its place, and the estimate is 2^24.
>> {"jsonrpc":"2.0","id":1,"method":"eth_estimateGas","params":[{"from":"0xaa00000000000000000000000000000000000000","gas":"0x2000000","input":"0x5a6300ff2f7c116014575b6127105a11600a57005b60205ffd"},"0x38"]}
<< {"jsonrpc":"2.0","id":1,"result":"0x1000000"}
