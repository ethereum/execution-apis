// estimates a contract creation on an Osaka block that needs a gas limit of 2^24 + 1, above the EIP-7825 cap. The creation reverts at 2^24, so the client returns the revert error.
>> {"jsonrpc":"2.0","id":1,"method":"eth_estimateGas","params":[{"from":"0xaa00000000000000000000000000000000000000","input":"0x5a6300ff2f7d116014575b6127105a11600a57005b60205ffd"},"0x38"]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":3,"message":"execution reverted","data":"0x0000000000000000000000000000000000000000000000000000000000000000"}}
