// print writes what node's harness writes: a lone surrogate as U+FFFD, a pair as its character.
print('a\ud800b', '\udc00', 'x😀y', String.fromCharCode(0xd800, 0x41));
print(['\ud800'], { toString() { return '\udfff'; } }, '\udbff􏰀');
