// Nothing an 'exit' listener schedules runs.
process.on('exit', (c) => {
  print('exit', c);
  process.nextTick(() => print('tick in exit'));
  setTimeout(() => print('timer in exit'));
});
print('main');
