// sweep(names): each cipher through getCipherInfo (by name, upper-cased name and NID, with key and
// IV lengths to test), encryption and decryption of several lengths in one piece and streamed,
// padding off, AEAD tags and AAD, and the errors of its mode. ciphers.js and ciphers_legacy.js run it.
'use strict';
const crypto = require('crypto');

const show = (label, f) => {
  try {
    print(label, f());
  } catch (e) {
    print(label, 'throws', e.name, e.code, e.message);
  }
};
const bytes = (n, seed) => Buffer.from(Array.from({ length: n }, (_, i) => (i * 29 + seed * 7 + 1) & 0xff));
const hash = (b) => b.length + ':' + crypto.createHash('sha256').update(b).digest('hex').slice(0, 12);

function lengths(info, name) {
  if (/wrap-pad$/.test(name)) return [1, 8, 9, 20];
  if (info.mode === 'wrap') return name.includes('aes') ? [0, 16, 24, 40] : [8, 16, 24];
  if (info.mode === 'xts') return [16, 17, 33, 64];
  if (info.mode === 'ccm') return [0, 1, 16, 33];
  return [0, 1, 15, 16, 17, 47, 64];
}

function sweep(names) {
  for (const name of names) {
    const info = crypto.getCipherInfo(name);
    print(name, JSON.stringify(info));
    if (!info) continue;
    const up = crypto.getCipherInfo(name.toUpperCase());
    const byNid = crypto.getCipherInfo(info.nid);
    print(' same', JSON.stringify(up) === JSON.stringify(info), JSON.stringify(byNid) === JSON.stringify(info));
    const kl = info.keyLength;
    const ivl = info.ivLength || 0;
    for (const o of [{ keyLength: kl }, { keyLength: kl + 1 }, { keyLength: 1 }, { ivLength: ivl }, { ivLength: ivl + 1 },
      { ivLength: 1 }, { keyLength: kl, ivLength: 16 }]) {
      print(' info', JSON.stringify(o), JSON.stringify(crypto.getCipherInfo(name, o)));
    }
    const aead = ['gcm', 'ccm', 'ocb'].includes(info.mode) || info.nid === 1018;
    // des3-wrap draws a random IV (RFC 3217), and RC4 with an empty key reads past it: only the
    // lengths of those are the same from run to run.
    const h = info.nid === 246 ? (b) => String(b.length) : hash;
    const hkey = [5, 97].includes(info.nid) ? (b) => String(b.length) : h;
    const key = bytes(kl, 1);
    const iv = ivl ? bytes(ivl, 2) : null;
    const opts = aead ? { authTagLength: 16 } : undefined;
    const aad = bytes(13, 3);
    const encrypt = (data, { pad = true, withAAD = false, k = key, i = iv, o = opts } = {}) => {
      const c = crypto.createCipheriv(name, k, i, o);
      if (!pad) c.setAutoPadding(false);
      if (withAAD) c.setAAD(aad, { plaintextLength: data.length });
      const ct = Buffer.concat([c.update(data), c.final()]);
      return { ct, tag: aead ? c.getAuthTag() : null };
    };
    const decrypt = (ct, tag, { pad = true, withAAD = false, k = key, i = iv, o = opts } = {}) => {
      const d = crypto.createDecipheriv(name, k, i, o);
      if (!pad) d.setAutoPadding(false);
      if (tag) d.setAuthTag(tag);
      if (withAAD) d.setAAD(aad, { plaintextLength: ct.length });
      return Buffer.concat([d.update(ct), d.final()]);
    };
    for (const n of lengths(info, name)) {
      const plain = bytes(n, 4);
      show(` ${n}`, () => {
        const { ct, tag } = encrypt(plain);
        return [h(ct), tag ? tag.toString('hex') : '-', decrypt(ct, tag).equals(plain)].join(' ');
      });
      if (aead) {
        show(` ${n} aad`, () => {
          const { ct, tag } = encrypt(plain, { withAAD: true });
          return [h(ct), tag.toString('hex'), decrypt(ct, tag, { withAAD: true }).equals(plain)].join(' ');
        });
      }
      if (info.blockSize > 1 && n % info.blockSize === 0) {
        show(` ${n} nopad`, () => {
          const { ct } = encrypt(plain, { pad: false });
          return [h(ct), decrypt(ct, null, { pad: false }).equals(plain)].join(' ');
        });
      }
    }
    show(' streamed', () => {
      const plain = bytes(info.mode === 'wrap' ? 48 : 64, 5);
      const c = crypto.createCipheriv(name, key, iv, opts);
      const parts = [];
      for (let i = 0; i < plain.length; i += 7) parts.push(c.update(plain.subarray(i, i + 7)));
      parts.push(c.final());
      const whole = Buffer.concat(parts);
      return [h(whole), parts.map((p) => p.length).join('+')].join(' ');
    });
    show(' streamed decrypt', () => {
      const plain = bytes(48, 6);
      const { ct, tag } = encrypt(plain);
      const d = crypto.createDecipheriv(name, key, iv, opts);
      if (tag) d.setAuthTag(tag);
      const parts = [];
      for (let i = 0; i < ct.length; i += 5) parts.push(d.update(ct.subarray(i, i + 5)));
      parts.push(d.final());
      return [Buffer.concat(parts).equals(plain), parts.map((p) => p.length).join('+')].join(' ');
    });
    show(' key short', () => h(encrypt(bytes(16, 7), { k: bytes(kl - 1, 1) }).ct));
    show(' key long', () => h(encrypt(bytes(16, 7), { k: bytes(kl + 1, 1) }).ct));
    show(' key empty', () => hkey(encrypt(bytes(16, 7), { k: Buffer.alloc(0) }).ct));
    show(' iv long', () => h(encrypt(bytes(16, 7), { i: bytes(ivl + 1, 2) }).ct));
    show(' iv short', () => h(encrypt(bytes(16, 7), { i: bytes(Math.max(ivl - 1, 0), 2) }).ct));
    show(' iv null', () => h(encrypt(bytes(16, 7), { i: null }).ct));
    show(' iv 16', () => h(encrypt(bytes(16, 7), { i: bytes(16, 2) }).ct));
    show(' decrypt junk', () => h(decrypt(bytes(32, 8), aead ? bytes(16, 9) : null)));
    show(' decrypt 5', () => h(decrypt(bytes(5, 8), aead ? bytes(16, 9) : null)));
    show(' decrypt junk nopad', () => h(decrypt(bytes(32, 8), aead ? bytes(16, 9) : null, { pad: false })));
    show(' final twice', () => {
      const c = crypto.createCipheriv(name, key, iv, opts);
      c.final();
      return c.final();
    });
    show(' update after final', () => {
      const c = crypto.createCipheriv(name, key, iv, opts);
      c.final();
      return c.update(bytes(16, 1));
    });
    show(' padding after final', () => {
      const c = crypto.createCipheriv(name, key, iv, opts);
      c.final();
      return c.setAutoPadding(false);
    });
    show(' setAAD', () => {
      const c = crypto.createCipheriv(name, key, iv, opts);
      c.setAAD(aad, { plaintextLength: 16 });
      return h(Buffer.concat([c.update(bytes(16, 1)), c.final()]));
    });
    show(' getAuthTag', () => {
      const c = crypto.createCipheriv(name, key, iv, opts);
      c.update(bytes(16, 1));
      c.final();
      return c.getAuthTag();
    });
    show(' two updates', () => {
      const c = crypto.createCipheriv(name, key, iv, opts);
      return [c.update(bytes(16, 1)), c.update(bytes(16, 2)), c.final()].map(h).join(' ');
    });
    if (aead) {
      show(' no tag len', () => h(encrypt(bytes(16, 7), { o: {} }).ct));
      for (const t of [0, 1, 4, 6, 8, 12, 15, 17]) {
        show(` tag ${t}`, () => {
          const { ct, tag } = encrypt(bytes(16, 7), { o: { authTagLength: t } });
          return [h(ct), tag.toString('hex'), decrypt(ct, tag, { o: { authTagLength: t } }).equals(bytes(16, 7))].join(' ');
        });
      }
      const { ct, tag } = encrypt(bytes(20, 7));
      show(' bad tag', () => {
        const bad = Buffer.from(tag);
        bad[3] ^= 0x40;
        return h(decrypt(ct, bad));
      });
      show(' no tag', () => h(decrypt(ct, null)));
      show(' short tag', () => h(decrypt(ct, tag.subarray(0, 12))));
      show(' short tag no len', () => h(decrypt(ct, tag.subarray(0, 12), { o: {} })));
      show(' tag twice', () => {
        const d = crypto.createDecipheriv(name, key, iv, opts);
        d.setAuthTag(tag);
        return d.setAuthTag(tag);
      });
      show(' tag on cipher', () => crypto.createCipheriv(name, key, iv, opts).setAuthTag(tag));
      show(' tag after update', () => {
        const d = crypto.createDecipheriv(name, key, iv, opts);
        d.update(ct);
        d.setAuthTag(tag);
        return h(d.final());
      });
      show(' aad after update', () => {
        const c = crypto.createCipheriv(name, key, iv, opts);
        c.update(bytes(16, 1));
        c.setAAD(aad, { plaintextLength: 16 });
        return h(c.final());
      });
      show(' aad no length', () => {
        const c = crypto.createCipheriv(name, key, iv, opts);
        c.setAAD(aad);
        return h(Buffer.concat([c.update(bytes(16, 1)), c.final()]));
      });
      show(' aad wrong length', () => {
        const c = crypto.createCipheriv(name, key, iv, opts);
        c.setAAD(aad, { plaintextLength: 15 });
        return h(Buffer.concat([c.update(bytes(16, 1)), c.final()]));
      });
      show(' aad twice', () => {
        const c = crypto.createCipheriv(name, key, iv, opts);
        c.setAAD(aad, { plaintextLength: 16 });
        c.setAAD(aad, { plaintextLength: 16 });
        const out = h(Buffer.concat([c.update(bytes(16, 1)), c.final()]));
        return out + ' ' + c.getAuthTag().toString('hex');
      });
      for (const n of [1, 7, 8, 11, 12, 13, 15, 16, 17, 64]) {
        show(` iv ${n}`, () => {
          const { ct, tag } = encrypt(bytes(16, 7), { i: bytes(n, 2) });
          return [h(ct), tag.toString('hex'), decrypt(ct, tag, { i: bytes(n, 2) }).equals(bytes(16, 7))].join(' ');
        });
      }
    }
  }
}

module.exports = { sweep, show, bytes };
