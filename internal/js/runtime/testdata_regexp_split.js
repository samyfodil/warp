// `s.split(/re/)` differential (docs/50, TestRegExpSplitNode): the fused literal split against node, over
// separators that match empty, carry captures, are sticky/global/unicode, over empty and non-ASCII
// subjects, non-String receivers (the method guard refuses), and with String.prototype.split,
// RegExp.prototype[Symbol.split], exec, the flags getters, constructor and @@species patched (the fused
// op builds the literal and runs split's own steps). testdata_regexp_split.txt is this program's value
// under node 26 -- regenerate it with
//   node -p 'eval(require("fs").readFileSync("internal/vm/testdata_regexp_split.js","utf8"))' \
//     > internal/vm/testdata_regexp_split.txt
(function(){
  var out = [];
  function esc(s) {
    if (typeof s !== "string") return String(s);
    var o = "";
    for (var k = 0; k < s.length; k++) {
      var c = s.charCodeAt(k);
      o += (c >= 32 && c < 127) ? s[k] : "\\u" + ("000" + c.toString(16)).slice(-4);
    }
    return o;
  }
  function show(a) {
    if (!Array.isArray(a)) return "not an array: " + esc(String(a));
    var p = [];
    for (var i = 0; i < a.length; i++) p.push(a[i] === undefined ? "-" : esc(a[i]));
    return a.length + "[" + p.join("|") + "]";
  }
  var S = ["alpha,beta,gamma,delta,", "", ",", ",,", "a", "a,b", " a , b ,c", "xé,y,😀,z", "abc",
    "1,2;3 4", "aXbxc", "line1\nline2\r\nline3", "😀😁", "a,,b,,"];
  for (var i = 0; i < S.length; i++) {
    var s = S[i];
    out.push(i + " , " + show(s.split(/,/)));
    out.push(i + " ,+ " + show(s.split(/,+/)));
    out.push(i + " (,) " + show(s.split(/(,)/)));
    out.push(i + " e " + show(s.split(/(?:)/)));
    out.push(i + " u " + show(s.split(/(?:)/u)));
    out.push(i + " sp " + show(s.split(/\s*[,;]\s*|\s/)));
    out.push(i + " x " + show(s.split(/x/i)));
    out.push(i + " y " + show(s.split(/,/y)));
    out.push(i + " g " + show(s.split(/,/g)));
    out.push(i + " nl " + show(s.split(/\r?\n/)));
    out.push(i + " cap " + show(s.split(/(a)|(b)/)));
    out.push(i + " $ " + show(s.split(/$/m)));
  }
  // The gap-map shape, in a loop, and the result's own surface.
  var t = "alpha,beta,gamma,delta,".repeat(9), n = 0, last;
  for (var i = 0; i < 30; i++) { last = t.split(/,/); n += last.length + last[i % last.length].length; }
  out.push(n + " " + show(last.slice(0, 5)) + " " + Array.isArray(last) + " " + Object.keys(last).length);
  var r1 = t.split(/,/), r2 = t.split(/,/);
  out.push((r1 !== r2) + " " + (r1[0] === r2[0]) + " " + Object.getPrototypeOf(r1).constructor.name + " " + JSON.stringify(Object.getOwnPropertyDescriptor(r1, "3")));
  r1.push("z"); r1[40] = "q"; out.push(r1.length + " " + (39 in r1) + " " + r1.indexOf("q"));
  // Element reads that would trust the array's format: a sum loop over strings concatenates.
  function sumAll(a) { var r = 0; for (var i = 0; i < a.length; i = i + 1) { r = r + a[i]; } return r; }
  function lens(a) { var r = 0; for (var i = 0; i < a.length; i = i + 1) { r = r + a[i].length; } return r; }
  var sa = "", la = 0;
  for (var i = 0; i < 40; i++) { var d = (i + ",1,2,30").split(/,/); sa = sumAll(d); la = la + lens(d) + d.indexOf("2"); }
  out.push(sa + " " + la);
  // Many pieces (several allocation chunks), many results alive at once.
  var big = "ab,".repeat(150) + "x", bs = big.split(/,/);
  out.push(bs.length + " " + bs[0] + " " + bs[149] + " " + bs[150] + " " + bs.join("").length + " " + bs.lastIndexOf("ab"));
  var keepS = [], tl = 0;
  for (var i = 0; i < 60; i++) keepS.push((big + i).split(/,/));
  for (var i = 0; i < keepS.length; i++) tl += keepS[i].length + keepS[i][150].length + keepS[i][i].length;
  out.push(tl + " " + keepS[59][150]);
  // Receivers the guard refuses: a number, a String object, an object with toString, null.
  out.push(show((12321).split ? "no" : "-"));
  out.push(show(String.prototype.split.call(12321, /2/)));
  out.push(show(new String("a,b").split(/,/)));
  try { null.split(/,/); } catch (e) { out.push(e.constructor.name); }
  var o = { split: function (sep) { return "own split " + sep.source; } };
  out.push(o.split(/,/));
  // Patches, each undone after use: the fused op must see them at call time.
  var saved = String.prototype.split;
  String.prototype.split = function (sep) { return "patched " + sep.source + " " + (sep instanceof RegExp); };
  out.push("a,b".split(/,/));
  String.prototype.split = saved;
  out.push(show("a,b".split(/,/)));
  var ss = RegExp.prototype[Symbol.split];
  RegExp.prototype[Symbol.split] = function (str, lim) { return "sym " + this.source + " " + this.lastIndex + " " + str + " " + lim; };
  out.push("a,b".split(/,/));
  RegExp.prototype[Symbol.split] = ss;
  var se = RegExp.prototype.exec, calls = 0;
  RegExp.prototype.exec = function (str) { calls++; return se.call(this, str); };
  out.push(show("a,b,c".split(/,/)) + " exec calls " + calls);
  RegExp.prototype.exec = se;
  var fg = Object.getOwnPropertyDescriptor(RegExp.prototype, "flags");
  Object.defineProperty(RegExp.prototype, "flags", { get: function () { return "i"; }, configurable: true });
  out.push(show("aXbx".split(/x/)));
  Object.defineProperty(RegExp.prototype, "flags", fg);
  var sp = Object.getOwnPropertyDescriptor(RegExp, Symbol.species);
  Object.defineProperty(RegExp, Symbol.species, { get: function () { return function (re, fl) { out.push("species " + re.source + " " + fl); return new RegExp("b", fl); }; }, configurable: true });
  out.push(show("abcabc".split(/a/)));
  Object.defineProperty(RegExp, Symbol.species, sp);
  out.push(show("abcabc".split(/a/)));
  // A receiver getter on String.prototype.split runs at the GET, before the separator.
  var order = [];
  Object.defineProperty(String.prototype, "split", { get: function () { order.push("get"); return saved; }, configurable: true });
  out.push(show("a,b".split((order.push("arg"), /,/))) + " " + order.join(","));
  Object.defineProperty(String.prototype, "split", { value: saved, writable: true, configurable: true });
  out.push(show("q,r".split(/,/)));
  return out.join("\n");
})()
