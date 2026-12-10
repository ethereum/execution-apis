// creates an access list with an empty blobVersionedHashes list and no maxFeePerBlobGas. The request is invalid at every fork.
>> {"jsonrpc":"2.0","id":1,"method":"eth_createAccessList","params":[{"blobVersionedHashes":[],"from":"0x0c2c51a0990aee1d73c1228de158688341557508","to":"0x0100000000000000000000000000000000000000"},"latest"]}
<< {"jsonrpc":"2.0","id":1,"error":{"code":-32000,"message":"failed to apply transaction: 0x1decf72d7a7f6d785ff997d19ea58958f6a93a115c048fcea77cf8e1edfc518c err: blob transaction missing blob hashes"}}
