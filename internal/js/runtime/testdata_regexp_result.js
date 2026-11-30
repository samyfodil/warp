// Match-result and leading-run differential (docs/50, TestRegExpResultNode): the exec result array's
// whole observable surface -- elements, index/input/groups, property order and attributes, array-ness,
// what later writes do to it -- and execs of patterns that begin with a class run and a literal, over
// subjects with several literal occurrences, from every lastIndex. testdata_regexp_result.txt is this
// program's value under node 26 -- regenerate it with
//   node -p 'eval(require("fs").readFileSync("internal/vm/testdata_regexp_result.js","utf8"))' \
//     > internal/vm/testdata_regexp_result.txt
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
  function show(m) {
    if (m === null) return "null";
    var parts = [];
    for (var i = 0; i < m.length; i++) parts.push(m[i] === undefined ? "-" : esc(m[i]));
    return m.index + ":" + parts.join("|");
  }
  function desc(o, k) {
    var d = Object.getOwnPropertyDescriptor(o, k);
    if (!d) return k + "=none";
    return k + "=" + (d.writable ? "w" : "") + (d.enumerable ? "e" : "") + (d.configurable ? "c" : "");
  }
  // 1. The result's shape, for a match with a non-participating group.
  var s = "please write to john.smith_42@example.com before friday";
  var m = /(\w+)@(\w+)\.(com)?(x)?/.exec(s);
  out.push(show(m));
  out.push(Array.isArray(m) + " " + m.length + " " + (m.input === s) + " " + m.groups + " " + typeof m[4]);
  out.push(Object.keys(m).join(","));
  out.push(Object.getOwnPropertyNames(m).join(","));
  out.push(JSON.stringify(m));
  out.push([desc(m, "0"), desc(m, "4"), desc(m, "index"), desc(m, "input"), desc(m, "groups"), desc(m, "length")].join(" "));
  out.push((4 in m) + " " + m.hasOwnProperty(4) + " " + m.indexOf(undefined) + " " + m.lastIndexOf("smith_42"));
  out.push(Object.getPrototypeOf(m) === Array.prototype ? "proto ok" : "proto bad");
  var ks = []; for (var k in m) ks.push(k); out.push(ks.join(","));
  // 2. What writes do to a fresh result: grow it, add named keys past the direct ones, delete, freeze.
  var m2 = /(\w+)@(\w+)/.exec(s);
  m2.push("p"); m2[7] = "q"; m2.extra = 1; m2.a = 2; m2.b = 3; m2.c = 4; m2.d = 5; m2.e = 6;
  delete m2.index;
  out.push(m2.length + " " + show(m2) + " " + Object.keys(m2).join(","));
  var m3 = /(\w+)@/.exec(s); m3.length = 1; out.push(m3.length + " " + m3[0] + " " + m3[1]);
  var m4 = /(\w+)@/.exec(s); Object.freeze(m4); out.push(Object.isFrozen(m4) + " " + desc(m4, "input"));
  var m5 = /(\w+)@(\w+)/.exec(s); m5.sort(); out.push(m5.join("|") + " " + m5.slice(1).join("|") + " " + m5.concat([1]).length);
  out.push(/(\w+)@(\w+)/.exec(s).map(function (x) { return x.length; }).join(","));
  out.push(/(\w+)@(\w+)/.exec(s).reverse().join(","));
  out.push(String(/(\w+)@(\w+)/.exec(s)) + " " + /(\w+)@(\w+)/.exec(s).toString().length);
  // Element reads that would trust the array's format: a sum loop over strings concatenates.
  function sumAll(a) { var r = 0; for (var i = 0; i < a.length; i = i + 1) { r = r + a[i]; } return r; }
  var sa = "", ia = 0;
  for (var i = 0; i < 40; i++) { var d = /(\d)(\d)?-(x)?/.exec("n " + i + "-y"); sa = sumAll(d); ia = ia + d.indexOf(undefined) + d.index; }
  out.push(sa + " " + ia);
  // 3. Identity: every exec is a new array with new strings; the input is the subject itself.
  var a = /(\w+)@/.exec(s), b = /(\w+)@/.exec(s);
  out.push((a !== b) + " " + (a[1] === b[1]) + " " + (a.input === b.input));
  // 4. Many results kept alive at once (the collector sees each cell on its own).
  var keep = [];
  for (var i = 0; i < 300; i++) keep.push(/(\w+)@(\w+)\.com/.exec(s + " " + i + "x" + i + "@y" + i + ".com"));
  var tot = 0; for (var i = 0; i < keep.length; i++) tot += keep[i].index + keep[i][1].length + keep[i][2].length + keep[i].input.length;
  out.push(tot + " " + keep[299].join("|"));
  // 5. Leading-run patterns over subjects with several literal occurrences, every lastIndex, g and y.
  var P = [
    ["(\\w+)@(\\w+)\\.com", ""], ["\\w+@\\w+", "g"], ["(\\w+)@(\\w+)\\.com", "y"], ["\\d{3}-(\\d{4})", "g"],
    ["(\\d{2,3})-x", "g"], ["([^=]+)=(\\w*)", "g"], ["(a*)b", "g"], ["(a+?)b+", "g"], ["(a{0,2})b(c|d)", "g"],
    ["(?:(\\w+))@(x|\\w+\\.)", "g"], ["(x*?)y", "g"], ["(\\w{2,})@", "g"], ["\\s*,", "g"], ["(\\d+)\\.(\\d+)", "g"],
    ["(\\w+)@(\\w+)\\.com|z", "g"], ["(a+)ba+b", "g"], ["(\\w+)@(\\w+)\\.com", "gu"], ["(\\w+)@(\\w+)", "gm"],
  ];
  var S = [
    s, "a@b@c.com", "@@x.com", "x@", "@", "ab@cd ef@gh.com", "555-1234 12-x 1234-x 99-x", "aab aaab ab b abc abd",
    "k=v, x=, =y", "1.5 22.75 .5 3.", "abc,ab,,a  ,", "xy xxy y", "aabaab ab aaba", "a.b@c.d@e.com", "1-2-3",
    "", "ab", "z@", "éx@y.com a@b.com", "smith@example.com", "q@x. w@ab.cd",
  ];
  for (var pi = 0; pi < P.length; pi++) {
    for (var si = 0; si < S.length; si++) {
      var re = new RegExp(P[pi][0], P[pi][1]), str = S[si], line = pi + "," + si;
      if (re.global || re.sticky) {
        for (var li = 0; li <= str.length; li++) {
          re.lastIndex = li;
          var r = re.exec(str);
          line += " " + li + ">" + show(r) + "/" + re.lastIndex;
        }
      } else {
        line += " " + show(re.exec(str));
      }
      out.push(line);
    }
  }
  // 6. The literal forms the compiler fuses, in a loop (the gap-map shape and its neighbours).
  var n = 0, last = "";
  for (var i = 0; i < 40; i++) {
    var mm = /(\w+)@(\w+)\.com/.exec(i % 3 ? s : "x " + i + "@b.com y@" + i + ".com");
    n = n + mm[1].length + mm[2].length + mm.index;
    last = show(mm);
  }
  out.push(n + " " + last);
  return out.join("\n");
})()
