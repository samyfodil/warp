// An ES module main entry point (.js under "type": "module"): imports across formats, top-level
// await on the event loop, and the exit status through process.exitCode.
import { greet } from 'greeter';
import { shout, viaRequire } from '#util';
import data from './lib/data.json' with { type: 'json' };
import { basename } from 'node:path';
import { createHash, randomUUID } from 'node:crypto';

console.log(greet('import'), viaRequire, shout('util'), data.version);
console.log(basename(import.meta.filename), process.argv.slice(2).join(','));
console.log(createHash('sha256').update('warp').digest('hex'), randomUUID().length, crypto.getRandomValues(new Uint8Array(4)).length);
console.log(typeof require, typeof module, typeof exports, typeof __filename);
const later = await new Promise((resolve) => setTimeout(() => resolve('after a timer'), 5));
console.log(later);
process.exitCode = 4;
