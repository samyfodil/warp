// Writes builtinsconfig_<os>_<arch>.json: internalBinding('builtins').config, the serialized
// config.gypi of the node release running this, on its platform, from which process.config is
// parsed. Run with the node release this layer ports, on each platform recorded:
//
//	node --expose-internals builtinsconfig.gen.js
'use strict';
const fs = require('fs');
const path = require('path');
const { internalBinding } = require('internal/test/binding');
const file = path.join(__dirname, `builtinsconfig_${process.platform}_${process.arch}.json`);
fs.writeFileSync(file, JSON.stringify({ node: process.version, config: internalBinding('builtins').config }) + '\n');
