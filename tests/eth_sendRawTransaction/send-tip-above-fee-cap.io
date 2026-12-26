// sends a transaction with maxPriorityFeePerGas greater than maxFeePerGas
>> {"jsonrpc":"2.0","id":1,"method":"eth_sendRawTransaction","params":["0x02f86f870c72dd9d5e883e8083bc7ac983bc7ac88261a894aa000000000000000000000000000000000000000a80c001a05a28a7e905c07f349d442fa455a351976e4c94b11d06c549c0e23d1e484aa366a0643ccb9a31788c4d34fb82228074410d5e7446f8113bf28f58559b93b10a33cf"]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":804,"message":"max priority fee per gas higher than max fee per gas"}}
