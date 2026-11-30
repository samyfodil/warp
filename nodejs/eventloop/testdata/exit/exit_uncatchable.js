// process.exit() cannot be caught, and no finally block runs.
process.on('exit', (c) => print('exit', c));
try {
  process.exit(3);
} catch (e) {
  print('caught exit');
} finally {
  print('finally');
}
print('after');
