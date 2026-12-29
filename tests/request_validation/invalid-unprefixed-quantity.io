// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"eth_getTransactionByBlockNumberAndIndex","params":["latest","1"]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"invalid argument 1: json: cannot unmarshal hex string without 0x prefix into Go value of type hexutil.Uint"}}
--

const request = messages[0].send;
const response = messages[1].response;
if (response.jsonrpc !== "2.0" || response.id !== request.id ||
    !response.error || response.error.code !== -32602 || "result" in response) {
  throw new Error("expected error -32602 with the original request ID");
}
