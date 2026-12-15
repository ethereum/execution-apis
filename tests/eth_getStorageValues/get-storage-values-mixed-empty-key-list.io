// requests one address with a storage key and another with an empty list of storage keys; the empty list is answered with an empty list
>> {"jsonrpc":"2.0","id":1,"method":"eth_getStorageValues","params":[{"0x7dcd17433742f4c0ca53122ab541d0ba67fc27df":["0x0000000000000000000000000000000000000000000000000000000000000000"],"0xc1cadaffffffffffffffffffffffffffffffffff":[]},"latest"]}
<< {"jsonrpc":"2.0","id":1,"result":{"0x7dcd17433742f4c0ca53122ab541d0ba67fc27df":["0x0000000000000000000000000000000000000000000000000000000000000033"],"0xc1cadaffffffffffffffffffffffffffffffffff":[]}}
