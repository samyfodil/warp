'use strict';
// Writes zlibconstants.json, node v23.11.1's internalBinding('constants').zlib (Infinity as null).
// Run with that node: node --expose-internals zlibconstants.gen.js
const { internalBinding } = require('internal/test/binding');
const fs = require('fs');
const path = require('path');

const c = internalBinding('constants').zlib;
fs.writeFileSync(path.join(__dirname, 'zlibconstants.json'), JSON.stringify(c, null, 1) + '\n');
