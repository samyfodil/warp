// A node program for `warp -node`: a relative require, core modules, the tick queue, promises,
// setImmediate, argv, and an exit code set through process.exitCode and read in 'exit'.
const fs = require('fs');
const path = require('path');
const util = require('util');
const Greeter = require('./lib/greet');

console.log('args', process.argv.slice(2).join(' '), path.basename(process.argv[1]));
const g = new Greeter();
g.on('hi', (n) => console.log('hi', n));
g.hi('warp');
const text = fs.readFileSync(path.join(__dirname, 'lib', 'greet.js'), 'utf8');
console.log(util.format('%s has %d lines', 'greet.js', text.split('\n').length - 1));
console.log(Buffer.from('warp').toString('hex'));
Promise.resolve().then(() => console.log('promise'));
process.nextTick(() => console.log('tick'));
setImmediate(() => console.log('immediate'));
process.on('exit', (code) => console.log('exit', code));
process.exitCode = 3;
