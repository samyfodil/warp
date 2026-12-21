// node keytypequeues.js <keys dir>: as derqueues.js, the error queues of DSA, DH, X9.42 DH and
// RSA-PSS keys broken one way or another, made from crypto's testdata keys: their PrivateKeyInfo
// through PEM_read_bio_PrivateKey (pempriv, as a PRIVATE KEY block) and EVP_PKCS82PKEY (p8bio),
// their SubjectPublicKeyInfo through d2i_PUBKEY (pubkey).
const fs = require("fs");
const path = require("path");
const crypto = require("crypto");
const p = require("./probe.node");
const dir = process.argv[2];

const render = (line) => {
  const pre = line.match(/\[(pre\d+)\]$/);
  if (pre) return pre[1];
  const m = line.match(/^(.*?):(.*) @/);
  return `${m[1]}::${m[2]}`;
};

const tlv = (tag, ...parts) => {
  const body = Buffer.concat(parts);
  let len = Buffer.from([body.length]);
  if (body.length >= 128) {
    let h = body.length.toString(16);
    if (h.length % 2) h = "0" + h;
    const b = Buffer.from(h, "hex");
    len = Buffer.concat([Buffer.from([0x80 | b.length]), b]);
  }
  return Buffer.concat([Buffer.from([tag]), len, body]);
};
const seq = (...parts) => tlv(0x30, ...parts);
const octet = (b) => tlv(0x04, b);
const bits = (b) => tlv(0x03, Buffer.from([0]), b);
const hex = (h) => Buffer.from(h, "hex");
const int = (n) => {
  let h = n.toString(16);
  if (h.length % 2) h = "0" + h;
  let b = Buffer.from(h, "hex");
  if (b[0] & 0x80) b = Buffer.concat([Buffer.from([0]), b]);
  return tlv(0x02, b);
};
const children = (der) => {
  const out = [];
  for (let i = 0; i < der.length;) {
    let len = der[i + 1];
    let hl = 2;
    if (len & 0x80) {
      const n = len & 0x7f;
      len = parseInt(der.subarray(i + 2, i + 2 + n).toString("hex"), 16);
      hl = 2 + n;
    }
    out.push({ tag: der[i], der: der.subarray(i, i + hl + len), body: der.subarray(i + hl, i + hl + len) });
    i += hl + len;
  }
  return out;
};
const big = (c) => BigInt("0x" + (c.body.toString("hex") || "0"));

const oids = {
  dsa: hex("06072a8648ce380401"),
  dh: hex("06092a864886f70d010301"),
  dhx: hex("06072a8648ce3e0201"),
  rsa: hex("06092a864886f70d010101"),
  pss: hex("06092a864886f70d01010a"),
  sha256: hex("0609608648016503040201"),
  md5: hex("06082a864886f70d0205"),
  mgf1: hex("06092a864886f70d010108"),
  unknown: hex("06032a0304"),
};
const nul = hex("0500");

// The parts of a PrivateKeyInfo PEM file: its algorithm's parameters and its key's content.
const info = (f) => {
  const der = crypto.createPrivateKey(fs.readFileSync(path.join(dir, f))).export({ format: "der", type: "pkcs8" });
  const [, alg, key] = children(children(der)[0].body);
  const [, param] = children(alg.body);
  return { param: param && param.der, fields: param && children(param.body), key: key.body };
};
const pkcs8 = (oid, param, key) => seq(int(0), seq(oid, ...(param ? [param] : [])), octet(key));
const spki = (oid, param, key) => seq(seq(oid, ...(param ? [param] : [])), bits(key));

const dsa = info("dsa1024.pem");
const [dp, dq, dg] = dsa.fields.map(big);
const dsaParams = (pp, qq, gg) => seq(...[pp, qq, gg].filter((v) => v !== undefined).map(int));
const dh = info("dh.pem");
const [hp, hg] = dh.fields.map(big);
const dhx = info("dhx.pem");
const pss = info("rsa-pss.pem");
const rsaKey = pss.key;
const pssParams = (...fields) => seq(...fields);
const hashAlg = (oid, param) => tlv(0xa0, seq(oid, ...(param ? [param] : [])));
const mgfAlg = (oid, param) => tlv(0xa1, seq(oid, ...(param ? [param] : [])));
const salt = (n) => tlv(0xa2, n < 0 ? hex("0201ff") : int(n));
const trailer = (n) => tlv(0xa3, int(n));

const privs = {
  "dsa ok": pkcs8(oids.dsa, dsa.param, dsa.key),
  "dsa null params": pkcs8(oids.dsa, nul, dsa.key),
  "dsa no params": pkcs8(oids.dsa, null, dsa.key),
  "dsa no g": pkcs8(oids.dsa, dsaParams(dp, dq), dsa.key),
  "dsa key octets": pkcs8(oids.dsa, dsa.param, octet(hex("0102"))),
  "dsa negative key": pkcs8(oids.dsa, dsa.param, hex("0201ff")),
  "dsa even p": pkcs8(oids.dsa, dsaParams(dp + 1n, dq, dg), dsa.key),
  "dsa zero p": pkcs8(oids.dsa, dsaParams(0n, dq, dg), dsa.key),
  "dsa trailing": pkcs8(oids.dsa, dsa.param, Buffer.concat([dsa.key, hex("0500")])),
  "dh ok": pkcs8(oids.dh, dh.param, dh.key),
  "dh null params": pkcs8(oids.dh, nul, dh.key),
  "dh no params": pkcs8(oids.dh, null, dh.key),
  "dh no g": pkcs8(oids.dh, seq(int(hp)), dh.key),
  "dh length": pkcs8(oids.dh, seq(int(hp), int(hg), int(256)), dh.key),
  "dh small p": pkcs8(oids.dh, seq(int((1n << 255n) + 1n), int(2n)), dh.key),
  "dh even p": pkcs8(oids.dh, seq(int(hp + 1n), int(hg)), dh.key),
  "dh huge p": pkcs8(oids.dh, seq(int((1n << 10001n) + 1n), int(2n)), dh.key),
  "dh key octets": pkcs8(oids.dh, dh.param, octet(hex("0102"))),
  "dh negative key": pkcs8(oids.dh, dh.param, hex("0201ff")),
  "dhx ok": pkcs8(oids.dhx, dhx.param, dhx.key),
  "dhx pkcs3 params": pkcs8(oids.dhx, dh.param, dh.key),
  "dh x942 params": pkcs8(oids.dh, dhx.param, dhx.key),
  "pss ok": pkcs8(oids.pss, pss.param, rsaKey),
  "pss null params": pkcs8(oids.pss, nul, rsaKey),
  "pss empty params": pkcs8(oids.pss, seq(), rsaKey),
  "pss unknown hash": pkcs8(oids.pss, pssParams(hashAlg(oids.unknown, nul)), rsaKey),
  "pss md5": pkcs8(oids.pss, pssParams(hashAlg(oids.md5, nul)), rsaKey),
  "pss hash no null": pkcs8(oids.pss, pssParams(hashAlg(oids.sha256)), rsaKey),
  "pss unknown mgf": pkcs8(oids.pss, pssParams(mgfAlg(oids.unknown, seq(oids.sha256, nul))), rsaKey),
  "pss mgf1 no params": pkcs8(oids.pss, pssParams(mgfAlg(oids.mgf1)), rsaKey),
  "pss mgf1 unknown hash": pkcs8(oids.pss, pssParams(mgfAlg(oids.mgf1, seq(oids.unknown))), rsaKey),
  "pss negative salt": pkcs8(oids.pss, pssParams(salt(-1)), rsaKey),
  "pss trailer 2": pkcs8(oids.pss, pssParams(trailer(2)), rsaKey),
  "pss bad params": pkcs8(oids.pss, seq(int(1)), rsaKey),
  "pss key octets": pkcs8(oids.pss, pss.param, octet(hex("0102"))),
  "rsa key octets": pkcs8(oids.rsa, nul, octet(hex("0102"))),
};

const dsaPub = crypto.createPublicKey(fs.readFileSync(path.join(dir, "dsa1024.pem"))).export({ format: "der", type: "spki" });
const dsaY = children(children(children(dsaPub)[0].body)[1].body.subarray(1))[0];
const dhPub = crypto.createPublicKey(fs.readFileSync(path.join(dir, "dh.pem"))).export({ format: "der", type: "spki" });
const dhY = children(children(children(dhPub)[0].body)[1].body.subarray(1))[0];
const pssPub = crypto.createPublicKey(fs.readFileSync(path.join(dir, "rsa-pss.pem"))).export({ format: "der", type: "spki" });
const rsaPub = children(children(pssPub)[0].body)[1].body.subarray(1);
const pubs = {
  "dsa ok": spki(oids.dsa, dsa.param, dsaY.der),
  "dsa null params": spki(oids.dsa, nul, dsaY.der),
  "dsa no params": spki(oids.dsa, null, dsaY.der),
  "dsa octet params": spki(oids.dsa, octet(hex("01")), dsaY.der),
  "dsa no g": spki(oids.dsa, dsaParams(dp, dq), dsaY.der),
  "dsa key octets": spki(oids.dsa, dsa.param, octet(hex("01"))),
  "dsa negative key": spki(oids.dsa, dsa.param, hex("0201ff")),
  "dh ok": spki(oids.dh, dh.param, dhY.der),
  "dh null params": spki(oids.dh, nul, dhY.der),
  "dh no g": spki(oids.dh, seq(int(hp)), dhY.der),
  "dh small p": spki(oids.dh, seq(int(5n), int(2n)), int(3n)),
  "dh key octets": spki(oids.dh, dh.param, octet(hex("01"))),
  "dhx pkcs3 params": spki(oids.dhx, dh.param, dhY.der),
  "pss ok": spki(oids.pss, pss.param, rsaPub),
  "pss null params": spki(oids.pss, nul, rsaPub),
  "pss no params": spki(oids.pss, null, rsaPub),
  "pss unknown hash": spki(oids.pss, pssParams(hashAlg(oids.unknown, nul)), rsaPub),
  "pss unknown mgf": spki(oids.pss, pssParams(mgfAlg(oids.unknown, seq(oids.sha256, nul))), rsaPub),
};

const queues = [[0, 0], [2, 1]];
const pem = (der) => Buffer.from(`-----BEGIN PRIVATE KEY-----\n${der.toString("base64").match(/.{1,64}/g).join("\n")}\n-----END PRIVATE KEY-----\n`);
const cases = [];
for (const [name, der] of Object.entries(privs)) {
  cases.push(["pempriv", name, pem(der), der]);
  cases.push(["p8bio", name, der, der]);
}
for (const [name, der] of Object.entries(pubs)) cases.push(["pubkey", name, der, der]);
for (const [op, name, input, der] of cases) {
  for (const [pre, marks] of queues) {
    const r = p.run(op, input, undefined, "", pre, marks);
    console.log([op, der.toString("hex"), name, pre, marks, r[0].split(" ")[0], ...r.slice(1).map(render)].join("\t"));
  }
}
