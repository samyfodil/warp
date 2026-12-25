// node derqueues.js <keys dir>: the error queues of the DER readers node's key parsing calls, on a
// queue already holding pre errors with marks set on it, one case a line: reader, input,
// passphrase, pre, marks, result, errors. An input is hex DER, or @file for the DER of a file in the
// keys dir (its first PEM block's, for a PEM file).
const fs = require("fs");
const path = require("path");
const p = require("./probe.node");
const dir = process.argv[2];

const input = (spec) => {
  if (!spec.startsWith("@")) return Buffer.from(spec, "hex");
  const data = fs.readFileSync(path.join(dir, spec.slice(1)), "latin1");
  const m = data.match(/-----BEGIN [^-]+-----\n(?:[^\n]*: [^\n]*\n)*\n?([A-Za-z0-9+/=\n]+)-----END/);
  return m ? Buffer.from(m[1], "base64") : Buffer.from(data, "latin1");
};
const render = (line) => {
  const pre = line.match(/\[(pre\d+)\]$/);
  if (pre) return pre[1];
  const m = line.match(/^(.*?):(.*) @/);
  return `${m[1]}::${m[2]}`;
};

const bodies = ["67617262616765", "3000", "3005020100", "3082ffff00", "020100", "300c020101020101020101020101",
  "@rsa.pkcs8.der", "@rsa.pkcs1.pem", "@ec.sec1.pem", "@rsa.pub.pem", "@rsa.pkcs8.aes256.pem"];
const queues = [[0, 0], [2, 0], [2, 1], [2, 2], [13, 0]];
const cases = [];
for (const body of bodies) {
  for (const op of ["privbio", "p8bio", "pubkey", "rsapub"]) cases.push([op, body, "-"]);
  for (const pass of ["-", "secret", "wrong"]) cases.push(["p8encbio", body, pass]);
}
for (const [op, spec, pass] of cases) {
  for (const [pre, marks] of queues) {
    const r = p.run(op, input(spec), pass === "-" ? undefined : pass, "", pre, marks);
    console.log([op, spec, pass, pre, marks, r[0].split(" ")[0], ...r.slice(1).map(render)].join("\t"));
  }
}
