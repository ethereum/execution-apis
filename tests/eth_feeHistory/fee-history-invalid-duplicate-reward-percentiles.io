// Reward percentiles must be strictly increasing.
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"eth_feeHistory","params":["0x1","latest",[50,50]]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"invalid reward percentile: #0:50.000000 \u003e= #1:50.000000"}}
--
if (!messages[1].response.error)
    throw new Error("expected duplicate reward percentiles to be rejected");
