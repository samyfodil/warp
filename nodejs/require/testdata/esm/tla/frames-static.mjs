await null;
const k = async () => { await null; return new Error('static').stack; };
print((await k()).split(import.meta.url).join('S'));
