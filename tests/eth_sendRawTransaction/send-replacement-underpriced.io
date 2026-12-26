// replaces a pending transaction with one that has a lower gas price
>> {"jsonrpc":"2.0","id":1,"method":"eth_sendRawTransaction","params":["0xf86b8083bc7ac88261a894aa000000000000000000000000000000000000000a8222228718e5bb3abd109fa05a3c63a2254bdf12900a961f8c9d049080495fcca685ad78094cdf99114f3e6ca011d374affc2215b08daaf0bd675153c50bdca1861092f1b5ea9b9a91080c79cd"]}
<< {"jsonrpc":"2.0","id":1,"result":"0x3c3c2b05636e2e24e6cb23f31f36b2a1ee319fc4551274cb1fbba5bb1c3ff4e5"}
>> {"jsonrpc":"2.0","id":2,"method":"eth_sendRawTransaction","params":["0xf86b8083bc7ac78261a894aa00000000000000000000000000000000000000148233338718e5bb3abd10a0a0dcfc4bf5a2a5d7921d1329cc02a83f6ea0a251e62ee06734ad081c941618869ba01f61bcd27e3f937069b78185ec4982d1c8b5e164d090a92f04fd259ef5044aca"]}
<< {"jsonrpc":"2.0","id":2,"error":{"code":1002,"message":"replacement transaction underpriced"}}
