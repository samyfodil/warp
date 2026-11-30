'use strict';

// warp: the transfer-mode marking of Node v23.11.1's lib/internal/worker/js_transferable.js.
// There are no workers or MessagePorts, so nothing reads the mark yet, but objects carry it as
// they do in node.

const {
  privateSymbols: {
    transfer_mode_private_symbol,
  },
} = internalBinding('util');

const kDisallowCloneAndTransfer = 0;
const kTransferable = 1;
const kCloneable = 2;

function markTransferMode(obj, cloneable = false, transferable = false) {
  if ((typeof obj !== 'object' && typeof obj !== 'function') || obj === null)
    return;  // This object is a primitive and therefore already untransferable.
  let mode = kDisallowCloneAndTransfer;
  if (cloneable) mode |= kCloneable;
  if (transferable) mode |= kTransferable;
  obj[transfer_mode_private_symbol] = mode;
}

module.exports = {
  markTransferMode,
  kClone: Symbol('messaging_clone_symbol'),
  kDeserialize: Symbol('messaging_deserialize_symbol'),
  kTransfer: Symbol('messaging_transfer_symbol'),
  kTransferList: Symbol('messaging_transfer_list_symbol'),
};
