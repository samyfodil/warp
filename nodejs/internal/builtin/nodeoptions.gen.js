// Writes nodeoptions.json: node's command-line option table (src/node_options.cc) as the node
// running this reports it with no flags: every option's default value, its description, the
// aliases, and the types a config file takes. Run with the node release this layer ports:
//
//	node --expose-internals nodeoptions.gen.js > nodeoptions.json
//
// and on darwin and Windows, whose builds iterate the table in other orders, into
// nodeoptions_darwin.json and nodeoptions_windows.json.
'use strict';
const { internalBinding } = require('internal/test/binding');
const o = internalBinding('options');
const info = o.getCLIOptionsInfo();
const values = o.getCLIOptionsValues();
// The flag this run needs, not the default.
values['--expose-internals'] = false;
values['--no-expose-internals'] = true;
const out = {
  node: process.version,
  values,
  options: [...info.options.entries()],
  aliases: [...info.aliases.entries()],
  envInputType: [...o.getEnvOptionsInputType().entries()],
};
process.stdout.write(JSON.stringify(out, null, 1) + '\n');
