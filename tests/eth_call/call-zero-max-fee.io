// runs init code that returns GASPRICE, with a zero maxFeePerGas and no maxPriorityFeePerGas at a block with a non-zero base fee. The call runs with a gas price of zero, so it returns zero.
>> {"jsonrpc":"2.0","id":1,"method":"eth_call","params":[{"from":"0x0c2c51a0990aee1d73c1228de158688341557508","input":"0x3a5f5260205ff3","maxFeePerGas":"0x0"},"latest"]}
<< {"jsonrpc":"2.0","id":1,"result":"0x0000000000000000000000000000000000000000000000000000000000000000"}
