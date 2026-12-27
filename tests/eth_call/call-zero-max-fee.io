// calls with a zero maxFeePerGas and no maxPriorityFeePerGas at a block with a non-zero base fee. The call runs with a gas price of zero.
>> {"jsonrpc":"2.0","id":1,"method":"eth_call","params":[{"from":"0x0c2c51a0990aee1d73c1228de158688341557508","maxFeePerGas":"0x0","to":"0x0100000000000000000000000000000000000000"},"latest"]}
<< {"jsonrpc":"2.0","id":1,"result":"0x"}
