'use strict';

// warp: the event loop's task queues (nodejs/eventloop/taskqueue.js) own nextTick and
// queueMicrotask; this is the name node's lib requires them by.

module.exports = {
  queueMicrotask: globalThis.queueMicrotask,
  nextTick: (...args) => process.nextTick(...args),
};
