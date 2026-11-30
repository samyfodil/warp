// Writes processconfig_<os>_<arch>.json: process.config, the serialized config.gypi of the node
// release running this, on its platform. Run with the node release this layer ports, on each
// platform recorded:
//
//	node processconfig.gen.js
'use strict';
const fs = require('fs');
const path = require('path');
const file = path.join(__dirname, `processconfig_${process.platform}_${process.arch}.json`);
fs.writeFileSync(file, JSON.stringify({ node: process.version, config: process.config }) + '\n');
