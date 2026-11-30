// 'beforeExit' each time the loop runs dry, while its listeners schedule more; then 'exit'.
let n = 0;
process.on('beforeExit', (c) => {
  print('beforeExit', c, n);
  if (n++ < 2) setTimeout(() => print('more', n));
});
process.on('exit', (c) => print('exit', c));
