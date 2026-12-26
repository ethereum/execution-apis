// re-sends a transaction that is already in the pool
>> {"jsonrpc":"2.0","id":1,"method":"eth_sendRawTransaction","params":["0xf86b8083bc78d58261a894aa000000000000000000000000000000000000000a8211118718e5bb3abd10a0a0dc922252f52c9ee7e671c4126218c7902c6bfcd19d1fd08b4008d7e6b3ea5705a018159eb2a4e66730a345c9c99ff4f730204c7bfe3d6b1907b2a839ed069cb915"]}
<< {"jsonrpc":"2.0","id":1,"result":"0x3f3cc9a61f5c67b353c2e72e4d08298fc19277c8672edb712a83c5fbb8454035"}
>> {"jsonrpc":"2.0","id":2,"method":"eth_sendRawTransaction","params":["0xf86b8083bc78d58261a894aa000000000000000000000000000000000000000a8211118718e5bb3abd10a0a0dc922252f52c9ee7e671c4126218c7902c6bfcd19d1fd08b4008d7e6b3ea5705a018159eb2a4e66730a345c9c99ff4f730204c7bfe3d6b1907b2a839ed069cb915"]}
<< {"jsonrpc":"2.0","id":2,"error":{"code":1000,"message":"already known"}}
