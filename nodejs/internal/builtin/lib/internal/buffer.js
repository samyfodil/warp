'use strict';

// warp: FastBuffer, node's Buffer constructor without Buffer()'s argument handling: new
// FastBuffer(arrayBuffer, byteOffset, length) is a Buffer view of the ArrayBuffer, new
// FastBuffer(n) a new zeroed Buffer of n bytes; markAsUntransferable and isMarkedAsUntransferable,
// node's.

const { ReflectConstruct, ObjectSetPrototypeOf, Uint8Array } = primordials;
const { Buffer } = require('buffer');

function FastBuffer(bufferOrLength, byteOffset, length) {
  return ReflectConstruct(Uint8Array, arguments, FastBuffer);
}
FastBuffer.prototype = Buffer.prototype;
ObjectSetPrototypeOf(FastBuffer, Uint8Array);

const {
  privateSymbols: {
    untransferable_object_private_symbol,
  },
} = internalBinding('util');

function markAsUntransferable(obj) {
  if ((typeof obj !== 'object' && typeof obj !== 'function') || obj === null)
    return;  // This object is a primitive and therefore already untransferable.
  obj[untransferable_object_private_symbol] = true;
}

// This simply checks if the object is marked as untransferable and doesn't
// check whether we are able to transfer it.
function isMarkedAsUntransferable(obj) {
  if (obj == null)
    return false;
  // Private symbols are not inherited.
  return obj[untransferable_object_private_symbol] !== undefined;
}

module.exports = {
  FastBuffer,
  markAsUntransferable,
  isMarkedAsUntransferable,
};
