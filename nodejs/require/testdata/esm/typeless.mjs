import { detected } from "./typeless/esm.js";
import cjs from "./typeless/cjs.js";
import { createRequire } from "node:module";
const require = createRequire(import.meta.url);
print(detected, cjs.cjs, require("./typeless/req.js").viaRequire);
