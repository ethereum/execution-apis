// Error: Nonce too low (-38010)
>> {"jsonrpc":"2.0","id":1,"method":"eth_simulateV1","params":[{"blockStateCalls":[{"blockOverrides":{"baseFeePerGas":"0x0"},"stateOverrides":{"0xc100000000000000000000000000000000000000":{"nonce":"0xa"}},"calls":[{"from":"0xc100000000000000000000000000000000000000","to":"0xc100000000000000000000000000000000000000","nonce":"0x0"}]}],"validation":true},"latest"]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":-38010,"message":"err: nonce too low: address 0xc100000000000000000000000000000000000000, tx: 0 state: 10 (supplied gas 50000000)"}}
