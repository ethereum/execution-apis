// sends a transaction with gas below the intrinsic minimum
>> {"jsonrpc":"2.0","id":1,"method":"eth_sendRawTransaction","params":["0xf8678083bc78d50194aa000000000000000000000000000000000000000a808718e5bb3abd10a0a06a76f24ca3d6e9c726e6d76f64295e8f43981ea2f5fa8f0c69b5ac4454689702a0770c4939d710fd1e3fc8a214d6d78b4086d6a11ac37777bf49476d3079a59e5a"]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":800,"message":"intrinsic gas too low: have 1, want 21000"}}
