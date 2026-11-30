'use strict';
const util = require('util');

const a = new URL('https://a:b@x.com:8080/p?q=1#h');
const b = new URL('http://y/');
print(util.inspect(a, { showHidden: true }));
print(util.inspect(a, { showHidden: true }));
print(util.inspect(b, { showHidden: true }));
print(util.inspect({ a, b }, { showHidden: true, depth: 3 }));
