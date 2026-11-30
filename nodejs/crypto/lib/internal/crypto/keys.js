'use strict';

// warp: what node's lib takes from lib/internal/crypto/keys.js: the KeyObject classes, which are
// the crypto module's (nodejs/crypto, crypto.js), so a key node's lib makes (X509Certificate's
// publicKey) is the same kind of object the crypto module gives and takes.

module.exports = internalBinding('crypto').keyObjects();
