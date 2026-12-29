// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"eth_blockNumber ","params":[]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"the method eth_blockNumber  does not exist/is not available"}}
--

const request = messages[0].send;
const response = messages[1].response;
if (response.jsonrpc !== "2.0" || response.id !== request.id ||
    !response.error || response.error.code !== -32601 || "result" in response) {
  throw new Error("expected error -32601 with the original request ID");
}
