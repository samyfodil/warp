for (const v of ['abc', 1.5, true, 2 ** 53, '']) {
  try {
    process.exitCode = v;
    print('set', v, process.exitCode);
  } catch (e) {
    print(e.code, e.message);
  }
}
process.exitCode = null;
print(process.exitCode);
process.exitCode = 2;
process.exitCode = undefined;
print(process.exitCode, process._exiting);
