// process.stdin's 'data' events with setEncoding, pause() stopping the flow and resume() restarting
// it, and read() in paused mode; an untouched stdin would not keep the process alive, and a paused
// one does not either once nothing reads it. (Run with stdin a pipe carrying stdin_data.stdin.)
let total = 0;
let chunks = 0;
process.stdin.setEncoding('utf8');
process.stdin.on('data', (s) => {
  chunks++;
  total += s.length;
  if (chunks === 1) {
    process.stdin.pause();
    print('paused', process.stdin.isPaused(), typeof s);
    setTimeout(() => {
      print('resuming');
      process.stdin.resume();
    }, 20);
  }
});
process.stdin.on('end', () => {
  print('total chars', total, 'at least one chunk', chunks >= 1);
});
