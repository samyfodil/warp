// Cycles across CommonJS and ES modules.
import { fromB, early } from './cycle/b.cjs';
print('cjs cycle under import', fromB, early);

import { a1 } from './cycle/a1.mjs';
print('require(esm) in a cycle', a1);

import r from './cycle/r.cjs';
print('require(esm) of a module importing its requirer', r.seen);

import { x, xy } from './cycle/x.mjs';
import { early as yEarly } from './cycle/y.mjs';
print('esm cycle', x, xy(), yEarly);
