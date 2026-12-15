// creates an access list for a transfer on a block before Berlin. The request is invalid because EIP-2930 is not active.
>> {"jsonrpc":"2.0","id":1,"method":"eth_createAccessList","params":[{"from":"0x0c2c51a0990aee1d73c1228de158688341557508","to":"0x0100000000000000000000000000000000000000"},"0x17"]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"failed to apply transaction: 0x21db5b7c7048a3c2fe743092f84310b20644d859e91ed5ceb12f32b73ac6e6a2 err: transaction type not supported: access list tx (sender 0x0c2c51a0990AeE1d73C1228de158688341557508)"}}
