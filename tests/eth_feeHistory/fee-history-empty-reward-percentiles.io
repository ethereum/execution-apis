// omits reward when rewardPercentiles is empty
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"eth_feeHistory","params":["0x1","0x3c",[]]}
<< {"jsonrpc":"2.0","id":1,"result":{"oldestBlock":"0x3c","baseFeePerGas":["0xbc78d4","0xa4f78e"],"gasUsedRatio":[0.00114626],"baseFeePerBlobGas":["0x1","0x1"],"blobGasUsedRatio":[0.047619047619047616]}}
--
let r = messages[1].response.result;
if (r.reward !== undefined)
    throw new Error("reward must be omitted for empty rewardPercentiles");
