export const order = ['dep start'];
await new Promise((r) => setTimeout(r, 1));
order.push('dep after timer');
await null;
order.push('dep end');
