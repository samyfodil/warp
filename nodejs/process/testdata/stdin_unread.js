// A stdin that was read and then paused does not keep the process alive: the process exits when
// its other work is done, with the rest of the pipe unread. (Run with stdin a pipe.)
const stdin = process.stdin;
print('stdin touched', stdin.fd, stdin.readableFlowing);
stdin.once('data', (c) => {
  print('got data', String(c).trim());
  stdin.pause();
  setTimeout(() => print('timer after pause, exiting'), 10);
});
