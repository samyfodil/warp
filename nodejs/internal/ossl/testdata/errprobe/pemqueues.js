// node t6.js <keys dir>: PEM_read_bio_PrivateKey's error queues, on a queue already holding pre
// errors with marks set on it, one case a line: input, passphrase, pre, marks, result, errors.
const fs = require("fs");
const path = require("path");
const p = require("./probe.node");
const dir = process.argv[2];

const wrap = (label, hex) => {
  const b64 = Buffer.from(hex, "hex").toString("base64");
  return `-----BEGIN ${label}-----\n${b64 ? b64.match(/.{1,64}/g).join("\n") + "\n" : ""}-----END ${label}-----\n`;
};
const input = (spec) => Buffer.from(spec.split(";").map((part) => {
  if (part.startsWith("@")) return fs.readFileSync(path.join(dir, part.slice(1)), "latin1");
  const [label, hex] = part.split("=");
  return wrap(label, hex);
}).join(""), "latin1");
const render = (line) => {
  const pre = line.match(/\[(pre\d+)\]$/);
  if (pre) return pre[1];
  const m = line.match(/^(.*?):(.*) @/);
  return `${m[1]}::${m[2]}`;
};

const bodies = ["67617262616765", "3000", "3005020100", "3082ffff00", "020100", "300c020101020101020101020101"];
const labels = ["RSA PUBLIC KEY", "RSA PRIVATE KEY", "PRIVATE KEY", "EC PRIVATE KEY", "DSA PRIVATE KEY",
  "ENCRYPTED PRIVATE KEY", "PUBLIC KEY", "CERTIFICATE", "X9.42 DH PARAMETERS", "FOO"];
const queues = [[0, 0], [2, 0], [2, 1], [2, 2], [13, 0]];
const cases = [];
for (const body of bodies) for (const label of labels) cases.push([`${label}=${body}`, "-"]);
for (const f of ["rsa.pkcs1.pem", "rsa.pkcs8.pem", "ec.sec1.pem", "rsa.pub.pem"]) cases.push([`@${f}`, "-"]);
for (const f of ["rsa.pkcs1.enc.pem", "rsa.pkcs8.aes256.pem", "ec.pkcs8.3des.pem", "ed.pkcs8.aes128.pem"]) {
  for (const pass of ["-", "secret", "wrong"]) cases.push([`@${f}`, pass]);
}
cases.push(["RSA PRIVATE KEY=67617262616765;@rsa.pkcs8.pem", "-"]);
cases.push(["FOO=3000;@ec.sec1.pem", "-"]);
for (const [spec, pass] of cases) {
  for (const [pre, marks] of queues) {
    const r = p.run("pempriv", input(spec), pass === "-" ? undefined : pass, "", pre, marks);
    console.log([spec, pass, pre, marks, r[0].split(" ")[0], ...r.slice(1).map(render)].join("\t"));
  }
}
