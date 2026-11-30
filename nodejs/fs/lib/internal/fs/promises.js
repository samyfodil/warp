'use strict';

// warp: what node's lib takes from lib/internal/fs/promises.js: the fs.promises API (`exports`),
// FileHandle and its kRef / kUnref, which are fs.js's (nodejs/fs).

module.exports = internalBinding('fs_internals').promises;
