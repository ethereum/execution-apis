// requests the status of a pending transaction whose fee cap is far below the base fee
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"eth_sendRawTransaction","params":["0x02f86c870c72dd9d5e883e80018312d8e282520894aa000000000000000000000000000000000000000180c080a06aa39ef80d621e021421c29b775d0341b1325b232e1e0c9a0519dd03b0457dd7a064967b63a853842a7517cef52a3b52c5c5110ab007b483b795646060f9fc48b5"]}
<< {"jsonrpc":"2.0","id":1,"result":"0xb5e43738f0f13c5d06543b3312c1a2a06cf36f08dcaf4fa205d2547e1c0f0e7d"}
>> {"jsonrpc":"2.0","id":2,"method":"eth_getTransactionByHash","params":["0xb5e43738f0f13c5d06543b3312c1a2a06cf36f08dcaf4fa205d2547e1c0f0e7d"]}
<< {"jsonrpc":"2.0","id":2,"result":{"blockHash":null,"blockNumber":null,"blockTimestamp":null,"from":"0x3ae75c08b4c907eb63a8960c45b86e1e9ab6123c","gas":"0x5208","gasPrice":"0x12d8e2","maxFeePerGas":"0x12d8e2","maxPriorityFeePerGas":"0x1","hash":"0xb5e43738f0f13c5d06543b3312c1a2a06cf36f08dcaf4fa205d2547e1c0f0e7d","input":"0x","nonce":"0x0","to":"0xaa00000000000000000000000000000000000000","transactionIndex":null,"value":"0x1","type":"0x2","accessList":[],"chainId":"0xc72dd9d5e883e","v":"0x0","r":"0x6aa39ef80d621e021421c29b775d0341b1325b232e1e0c9a0519dd03b0457dd7","s":"0x64967b63a853842a7517cef52a3b52c5c5110ab007b483b795646060f9fc48b5","yParity":"0x0"}}
>> {"jsonrpc":"2.0","id":3,"method":"txpool_transactionStatus","params":["0xb5e43738f0f13c5d06543b3312c1a2a06cf36f08dcaf4fa205d2547e1c0f0e7d"]}
<< {"jsonrpc":"2.0","id":3,"result":{"status":"pending","withheld":"lowfee","minFeeCaps":[{"maxFeePerGas":"0xa4f78e"}]}}
--

let hash, inPool;
for (let i = 0; i + 1 < messages.length; i += 2) {
    const req = messages[i].send, resp = messages[i + 1].response;
    if (req.method === "eth_sendRawTransaction") {
        hash = resp.result;
    } else if (req.method === "eth_getTransactionByHash") {
        inPool = resp.result !== null && resp.result.blockHash === null;
    } else if (req.method === "txpool_transactionStatus") {
        if (req.params[0] !== hash) {
            throw new Error("the submission returned " + hash + ", not the hash of the transaction sent");
        }
        const status = resp.result;
        if (status === null) {
            if (inPool) {
                throw new Error("no status for a transaction the pool holds");
            }
            continue;
        }
        if (status.status === "queued" && (status.withheld !== undefined || status.minFeeCaps !== undefined)) {
            throw new Error("withheld or minFeeCaps on a queued transaction");
        }
        if ((status.withheld === "lowfee") !== (status.minFeeCaps !== undefined)) {
            throw new Error("minFeeCaps must come exactly with lowfee");
        }
    }
}
