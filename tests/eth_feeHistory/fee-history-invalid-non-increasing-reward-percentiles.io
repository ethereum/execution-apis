// rejects non-increasing rewardPercentiles
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"eth_feeHistory","params":["0x1","0x3c",[50,50]]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"invalid reward percentile: #0:50.000000 \u003e= #1:50.000000"}}
--
let r = messages[1].response;
if (r.error === undefined)
    throw new Error("expected an error for non-increasing rewardPercentiles");
