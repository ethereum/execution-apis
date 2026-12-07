// checks that blobBaseFee is exposed when validation is omitted
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"eth_simulateV1","params":[{"blockStateCalls":[{"calls":[{"from":"0xc000000000000000000000000000000000000000","input":"0x4a5f5260205ff3"}]}]},"latest"]}
<< {"jsonrpc":"2.0","id":1,"result":"0x0"}
