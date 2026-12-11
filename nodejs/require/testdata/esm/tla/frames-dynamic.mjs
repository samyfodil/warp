await null;
print(new Error('dynamic').stack.split(import.meta.url).join('D'));
