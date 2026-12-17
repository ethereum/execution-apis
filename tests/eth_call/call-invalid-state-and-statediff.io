// Rejects state and stateDiff on the same account, even when both maps are empty.
>> {"jsonrpc":"2.0","id":1,"method":"eth_call","params":[{"to":"0x00000000000000000000000000000000000c0de1"},"0x38",{"0x00000000000000000000000000000000000c0de1":{"state":{},"stateDiff":{}}}]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"account 0x00000000000000000000000000000000000c0dE1 has both 'state' and 'stateDiff'"}}
