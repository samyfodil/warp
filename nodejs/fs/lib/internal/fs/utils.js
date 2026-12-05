'use strict';

// warp: the parts of node's lib/internal/fs/utils.js that node's lib files use. They
// are fs.js's own (nodejs/fs), which follows node's utils; this module is where node's lib finds
// them.

module.exports = internalBinding('fs_internals').utils;
