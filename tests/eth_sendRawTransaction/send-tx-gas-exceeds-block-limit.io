// sends a transaction with gasLimit exceeding the block gasLimit
>> {"jsonrpc":"2.0","id":1,"method":"eth_sendRawTransaction","params":["0xf86b8083bc78d5840bebc20194aa000000000000000000000000000000000000000a808718e5bb3abd109fa03ad08af583bb1a880ec4e86c2529ba2581a5c7c7ce99296d8cd7ae42b655056ea007254f6c746dbbb02166902ecec7ba321761fc6e62b0690836a371267920a3f5"]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":803,"message":"exceeds block gas limit"}}
