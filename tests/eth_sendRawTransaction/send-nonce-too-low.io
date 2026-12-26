// sends a transaction with a nonce below the sender's state nonce
>> {"jsonrpc":"2.0","id":1,"method":"eth_sendRawTransaction","params":["0xf8698083bc78d58261a894aa000000000000000000000000000000000000000a808718e5bb3abd10a0a0185fadfda50bdd65b5139ea70da71849809b6291802a300af96983db932f1b47a02819021dc9b68f9de4543f4f7744f44c1d5c95d292ee44faefdc26e70c6875cf"]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":1,"message":"nonce too low: next nonce 272, tx nonce 0"}}
