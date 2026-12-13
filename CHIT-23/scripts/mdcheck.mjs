// Checks JSON examples inside the contract markdown: every block parses, inline fixtures match their files,
// and every error example matches the shared error schema.
import { createRequire } from "node:module";
import { readFileSync } from "node:fs";
import { isDeepStrictEqual } from "node:util";

const [contractsDir, ajvPath] = process.argv.slice(2);
const require = createRequire(import.meta.url);
const Ajv = require(ajvPath);
const read = (p) => readFileSync(`${contractsDir}/${p}`, "utf8");
const ajv = new Ajv();
for (const f of ["template-data.v1.theme.schema.json", "resume-content.v1.schema.json", "save_resume.v1.outputs.schema.json"]) {
  { const j = JSON.parse(read(`schemas/${f}`)); delete j.$schema; ajv.addSchema(j, f); }
}

let failed = false;
const report = (ok, msg) => { if (!ok) failed = true; console.log(`${ok ? "PASS" : "FAIL"} ${msg}`); };

for (const md of ["save_resume.v1.md", "resume-content.v1.md", "template-data.v1.md"]) {
  const text = read(md);
  const re = /\(`(fixtures\/[^`]+\.json)`\):\s*\n\s*\n```json\n([\s\S]*?)\n```|```json\n([\s\S]*?)\n```/g;
  let m, n = 0;
  while ((m = re.exec(text))) {
    n++;
    const body = m[2] ?? m[3];
    let value;
    try { value = JSON.parse(body); } catch (e) { report(false, `${md} block ${n} parses: ${e.message}`); continue; }
    if (m[1]) report(isDeepStrictEqual(value, JSON.parse(read(m[1]))), `${md} block ${n} equals ${m[1]}`);
    if (value.error) report(ajv.validate("save_resume.v1.outputs.schema.json#/$defs/error", value), `${md} block ${n} is a valid error body (${value.error.code})`);
  }
  console.log(`${md}: ${n} JSON blocks`);
}
process.exit(failed ? 1 : 0);
