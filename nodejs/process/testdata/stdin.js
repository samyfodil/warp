// process.stdin on a pipe (stdin.stdin is what it carries): a Readable that starts paused, read
// line by line with readline's async iterator, then 'end' and 'close'. (Run with stdin a pipe.)
const { Readable } = require('stream');
const readline = require('readline');

const stdin = process.stdin;
print('stdin', stdin instanceof Readable, stdin.fd, stdin.isTTY, stdin.readableFlowing, stdin.readable,
      stdin.writable, process.stdin === stdin);

(async () => {
  const rl = readline.createInterface({ input: stdin, crlfDelay: Infinity });
  const lines = [];
  for await (const line of rl) lines.push(line);
  print('lines', lines.length, JSON.stringify(lines));
  print('ended', stdin.readableEnded);
})();
stdin.on('end', () => print('stdin end'));
