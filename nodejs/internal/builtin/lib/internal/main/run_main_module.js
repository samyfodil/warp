'use strict';

const {
  RegExpPrototypeExec,
} = primordials;

const {
  setupUserModules,
  markBootstrapComplete,
} = require('internal/process/pre_execution');
const { getOptionValue } = require('internal/options');
const { emitExperimentalWarning } = require('internal/util');

const isEntryURL = getOptionValue('--entry-url');
const mainEntry = prepareMainThreadExecution(!isEntryURL);

markBootstrapComplete();

// Necessary to reset RegExp statics before user code runs.
RegExpPrototypeExec(/^/, '');

if (isEntryURL) {
  emitExperimentalWarning('--entry-url');
}

/**
 * To support legacy monkey-patching of `Module.runMain`, we call `runMain` here to have the CommonJS loader begin the
 * execution of the main entry point, even if the ESM loader immediately takes over because the main entry is an ES
 * module or one of the other opt-in conditions (such as the use of `--import`) are met. Users can monkey-patch before
 * the main entry point is loaded by doing so via scripts loaded through `--require`. This monkey-patchability is
 * undesirable and should be removed once the module customization hooks provide equivalent functionality.
 */
require('internal/modules/cjs/loader').Module.runMain(mainEntry);

// warp: prepareMainThreadExecution's module part, below node's lines so theirs keep their numbers.
// warp builds the process object itself rather than running node's bootstrap/node.js, so of
// prepareExecution it runs initializeDns (dns' default result order), setupChildProcessIpcChannel
// (process.send and the channel of a forked child), initializeClusterIPC (a cluster worker's link
// to its primary), setupUserModules (the CommonJS and ES module loaders, --require and --import,
// frozen intrinsics) and patchProcessObject's resolution of the main entry.
function prepareMainThreadExecution(expandArgv1) {
  require('internal/dns/utils').initializeDns();
  require('internal/process/pre_execution').setupChildProcessIpcChannel();
  require('internal/process/pre_execution').initializeClusterIPC();
  setupUserModules();
  let entry = process.argv[1];
  if (expandArgv1 && entry && entry[0] !== '-') {
    entry = require('path').resolve(entry);
    process.argv[1] = entry;
  }
  return entry;
}
