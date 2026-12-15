// An empty rewardPercentiles list requests fee history without rewards.
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"eth_feeHistory","params":["0x1","latest",[]]}
<< {"jsonrpc":"2.0","id":1,"result":{"oldestBlock":"0x3c","baseFeePerGas":["0xbc78d4","0xa4f78e"],"gasUsedRatio":[0.00114626],"baseFeePerBlobGas":["0x1","0x1"],"blobGasUsedRatio":[0.047619047619047616]}}
--
const result = messages[1].response.result;
if (!result || "reward" in result)
    throw new Error("expected a fee history result without a reward field");
