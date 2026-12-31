// estimates init code that reverts unless GASPRICE is zero, with a zero maxFeePerGas and no maxPriorityFeePerGas at a block with a non-zero base fee. The request runs with a gas price of zero, so the estimate succeeds.
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"eth_estimateGas","params":[{"from":"0x0c2c51a0990aee1d73c1228de158688341557508","input":"0x3a630000000014600d575f5ffd5b00","maxFeePerGas":"0x0"},"latest"]}
<< {"jsonrpc":"2.0","id":1,"result":"0x336bc"}
--

if (BigInt(messages[1].response.result) <= 5000) {
    throw new Error("invalid gas estimation result");
}
