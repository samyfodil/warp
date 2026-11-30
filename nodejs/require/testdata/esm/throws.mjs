import { rel } from "./lib/rel.mjs";
print("before", rel);
throw new TypeError("boom from esm");
