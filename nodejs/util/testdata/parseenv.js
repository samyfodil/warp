// util.parseEnv: node's .env parser over quotes, comments, export, multi-line values and spaces,
// and its argument check.
const { format } = require('util');
const log = (...a) => print(format(...a));
const util = require('util');
log(util.parseEnv('A=1\nB="two words"\n# c\nexport D=4\nE=\'x\\ny\'\nF="a\\nb"\nG=`tick`\n  H = spaced  \nI=val # comment\nJ'));
log(util.parseEnv('M="multi\nline"\nN=\'single \\\' q\'\nA=first\nA=second\r\nZ=crlf\r\n'));
try { util.parseEnv(1); } catch (e) { log(e.name, e.code, e.message); }
