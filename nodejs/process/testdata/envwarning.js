// process.env's warning for a value other than a string, number or boolean (DEP0104, under
// --pending-deprecation: envwarning_pending.js) and Decipheriv's for a GCM tag shorter than 16
// bytes with no authTagLength (DEP0182) are one warning: node's Environment::EmitProcessEnvWarning
// lets the first through, once.
const crypto = require('crypto');
process.on('warning', (w) => print('warning', w.name, w.code, w.message));
process.env.ZZ_ENV_WARNING = {};
print('env', process.env.ZZ_ENV_WARNING);
const shortTag = (n) => {
  const d = crypto.createDecipheriv('aes-128-gcm', Buffer.alloc(16), Buffer.alloc(12));
  return d.setAuthTag(Buffer.alloc(n)) !== undefined;
};
print('tag 16', shortTag(16));
print('tag 8', shortTag(8));
print('tag 12', shortTag(12));
process.env.ZZ_ENV_WARNING = [];
delete process.env.ZZ_ENV_WARNING; // it is the test process's own environment
setTimeout(() => print('done'), 0);
