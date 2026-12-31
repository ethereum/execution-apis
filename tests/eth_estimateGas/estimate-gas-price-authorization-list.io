// estimates a call to the CREATE2 deployer with gasPrice (twice the base fee) and an authorization list. The init code reverts unless GASPRICE equals gasPrice, so the estimate succeeds only if gasPrice is both maxFeePerGas and maxPriorityFeePerGas.
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"eth_estimateGas","params":[{"authorizationList":[{"chainId":"0x0","address":"0x0100000000000000000000000000000000000000","nonce":"0x0","yParity":"0x0","r":"0x0","s":"0x0"}],"from":"0x0c2c51a0990aee1d73c1228de158688341557508","gasPrice":"0x178f1a8","input":"0x00000000000000000000000000000000000000000000000000000000000000003a630178f1a814600d575f5ffd5b00","to":"0x4e59b44847b379578588920ca78fbf26c0b4956c"},"latest"]}
<< {"jsonrpc":"2.0","id":1,"result":"0x36261"}
--

if (BigInt(messages[1].response.result) <= 5000) {
    throw new Error("invalid gas estimation result");
}
