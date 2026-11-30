// Writes nodeoptions.json: node's command-line option table (src/node_options.cc) as the node
// running this reports it with no flags: every option's default value, its description, the
// aliases, and the types a config file takes. Run with the node release this layer ports:
//
//	node --expose-internals nodeoptions.gen.js > nodeoptions.json
//
// and on darwin, whose build iterates the table in another order, into nodeoptions_darwin.json.
'use strict';
const { internalBinding } = require('internal/test/binding');
const o = internalBinding('options');
const info = o.getCLIOptionsInfo();
const out = {
  node: process.version,
  values: o.getCLIOptionsValues(),
  options: [...info.options.entries()],
  aliases: [...info.aliases.entries()],
  envInputType: [...o.getEnvOptionsInputType().entries()],
};
process.stdout.write(JSON.stringify(out, null, 1) + '\n');
