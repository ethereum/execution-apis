// requests the status of a pending transaction whose fee cap reaches the base fee
// speconly: client response is only checked for schema validity.
>> {"jsonrpc":"2.0","id":1,"method":"eth_sendRawTransaction","params":["0x02f86c870c72dd9d5e883e800183bc7ac882520894aa000000000000000000000000000000000000000180c001a055442733112874ee1b274420f775df11e786d1d1852bef602d67bf8ed527326ea076533f2c2ee3d57ae87b770b9d18e8c44d13ade08ad6b76d59649c64c49348ec"]}
<< {"jsonrpc":"2.0","id":1,"result":"0xbbe51a5b59b921505cba7dde6f1be524da49030b2555cd882d8237b8bbe34a0b"}
>> {"jsonrpc":"2.0","id":2,"method":"eth_getTransactionByHash","params":["0xbbe51a5b59b921505cba7dde6f1be524da49030b2555cd882d8237b8bbe34a0b"]}
<< {"jsonrpc":"2.0","id":2,"result":{"blockHash":null,"blockNumber":null,"blockTimestamp":null,"from":"0x2d389075be5be9f2246ad654ce152cf05990b209","gas":"0x5208","gasPrice":"0xbc7ac8","maxFeePerGas":"0xbc7ac8","maxPriorityFeePerGas":"0x1","hash":"0xbbe51a5b59b921505cba7dde6f1be524da49030b2555cd882d8237b8bbe34a0b","input":"0x","nonce":"0x0","to":"0xaa00000000000000000000000000000000000000","transactionIndex":null,"value":"0x1","type":"0x2","accessList":[],"chainId":"0xc72dd9d5e883e","v":"0x1","r":"0x55442733112874ee1b274420f775df11e786d1d1852bef602d67bf8ed527326e","s":"0x76533f2c2ee3d57ae87b770b9d18e8c44d13ade08ad6b76d59649c64c49348ec","yParity":"0x1"}}
>> {"jsonrpc":"2.0","id":3,"method":"txpool_transactionStatus","params":["0xbbe51a5b59b921505cba7dde6f1be524da49030b2555cd882d8237b8bbe34a0b"]}
<< {"jsonrpc":"2.0","id":3,"result":{"status":"pending"}}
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
