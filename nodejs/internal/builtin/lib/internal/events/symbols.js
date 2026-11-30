'use strict';

// warp: node's lib/internal/events/symbols.js makes kFirstEventParam here; this port makes it in
// Go (builtin.EventSymbols), where the events module, which is not loaded through this loader,
// takes the same symbol.

module.exports = internalBinding('event_symbols');
