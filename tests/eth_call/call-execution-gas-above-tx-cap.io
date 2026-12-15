// Runs init code that returns 1 if more than TX_MAX_GAS_LIMIT (2^24) gas is left at its
// GAS opcode, and 0 if not. The gas limit is 40M, on an Amsterdam block. EIP-8037 caps the execution
// gas of a transaction at 2^24, but eth_call gives the whole gas limit to execution, so the result
// is 1.
>> {"jsonrpc":"2.0","id":1,"method":"eth_call","params":[{"from":"0x0c2c51a0990aee1d73c1228de158688341557508","gas":"0x2625a00","input":"0x63010000005a115f5260205ff3"},"latest"]}
<< {"jsonrpc":"2.0","id":1,"result":"0x0000000000000000000000000000000000000000000000000000000000000001"}
