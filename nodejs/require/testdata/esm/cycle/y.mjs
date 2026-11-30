import { x, xy } from './x.mjs';
export const y = 'y';
export let early;
try { early = typeof xy; } catch (e) { early = e.constructor.name; }
