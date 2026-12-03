#!/usr/bin/env node
// Lists every data-testid the E2E suite relies on (static scan).
//   node scripts/list-testids.js            -> print the catalogue
//   node scripts/list-testids.js --missing  -> ids not found anywhere under frontend/src (exit 1 if any)
const fs = require('fs');
const path = require('path');
const root = path.resolve(__dirname, '..');
const walk = (d) => fs.readdirSync(d, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? (e.name === 'node_modules' || e.name === '.auth' ? [] : walk(path.join(d, e.name))) : [path.join(d, e.name)]));
const files = [...walk(path.join(root, 'e2e/tests')), ...walk(path.join(root, 'e2e/support'))].filter((f) => f.endsWith('.ts'));
const ids = new Set();
const add = (s) => { if (s && !s.includes('${')) ids.add(s); };
for (const f of files) {
  const src = fs.readFileSync(f, 'utf8');
  for (const m of src.matchAll(/getByTestId\(\s*['"`]([^'"`]+)['"`]/g)) add(m[1]);
  for (const m of src.matchAll(/\btid\(\s*\w+\s*,\s*['"`]([^'"`]+)['"`]/g)) add(m[1]);
  for (const m of src.matchAll(/\.(?:field|btn)\(\s*['"`]([^'"`]+)['"`]/g)) add(`${m[0].startsWith('.field') ? 'field' : 'btn'}-${m[1]}`);
  for (const m of src.matchAll(/shell\.nav\(\s*['"`]([^'"`]+)['"`]/g)) add(`nav-${m[1]}`);
  for (const m of src.matchAll(/shell\.tab\(\s*['"`]([^'"`]+)['"`]/g)) add(`tab-${m[1]}`);
  for (const m of src.matchAll(/new DataList\(\s*\w+\s*,\s*['"`]([^'"`]+)['"`]/g)) { add(`list-${m[1]}`); add(`row-${m[1]}`); }
  for (const m of src.matchAll(/new Dialog\(\s*\w+\s*,\s*['"`]([^'"`]+)['"`]/g)) add(`dialog-${m[1]}`);
  for (const m of src.matchAll(/\bopen\(\s*\w+\s*,\s*['"`]([^'"`]+)['"`]/g)) add(require('child_process').execFileSync('node', ['-e', `const p=${JSON.stringify(m[1])};const c=p.replace(/^\\/+|\\/+$/g,'');console.log(c?'page-'+c.split('/').join('-'):'page-home')`]).toString().trim());
}
for (const m of ['page-admin-people-detail']) ids.add(m);
const list = [...ids].sort();
if (process.argv.includes('--missing')) {
  const fe = path.resolve(root, '../frontend/src');
  const blob = fs.existsSync(fe) ? walk(fe).filter((f) => /\.(tsx?|jsx?)$/.test(f)).map((f) => fs.readFileSync(f, 'utf8')).join('\n') : '';
  const missing = list.filter((i) => !blob.includes(i));
  missing.forEach((i) => console.log('MISSING', i));
  console.error(`${missing.length}/${list.length} test ids not found in frontend/src`);
  process.exit(missing.length ? 1 : 0);
} else list.forEach((i) => console.log(i));
