import assert from 'node:assert/strict';
import { cpSync, existsSync, mkdirSync, readFileSync, readdirSync, readlinkSync, lstatSync } from 'node:fs';
import { isUtf8 } from 'node:buffer';
import { dirname, join, resolve } from 'node:path';
import { execFileSync } from 'node:child_process';
const Root='F:/LIG-RAGFlow-Migration/v1.0.0';
const Source=join(Root,'ragflow-1.0.0');
const Work=join(Root,`verify-${Date.now()}`);
const Targets=JSON.parse(readFileSync(new URL('./targets.json',import.meta.url)));
for(const name of Targets) {
  const source=name.startsWith('mcp/')?resolve('RAGFlow-MCP-LIG',name.slice(4)):join(Source,name);
  mkdirSync(dirname(join(Work,name)),{recursive:true});
  cpSync(source,join(Work,name));
}
execFileSync(process.execPath,['LIG-Migration/v1.0.0/apply.mjs','apply',Source,Work],{stdio:'inherit'});
for (const name of Targets) {
  const actual = join(Work, name);
  const expected = join(Root, 'work', name);
  assert.equal(existsSync(actual), existsSync(expected), name);
  if (existsSync(expected)) assert.equal(readFileSync(actual, 'utf8').replaceAll('\r\n', '\n'), readFileSync(expected, 'utf8').replaceAll('\r\n', '\n'), name);
}
const Overlay = new URL('./overlay/', import.meta.url);
const OverlayFiles = (directory, prefix = '') => readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
  assert(!entry.isSymbolicLink(), `Overlay must not contain symbolic links: ${prefix}${entry.name}`);
  const name = `${prefix}${entry.name}`;
  return entry.isDirectory() ? OverlayFiles(new URL(`${entry.name}/`, directory), `${name}/`) : [name];
});
const Added = OverlayFiles(Overlay);
for (const name of Added) assert.deepEqual(readFileSync(join(Work, name)), readFileSync(join(Root, 'work', name)), `overlay/${name}`);
for (const name of ['brand-login-shell.tsx', 'brand-logo.tsx', 'brand-video.tsx', 'brand.css', 'config.ts']) {
  assert.deepEqual(readFileSync(join(Work, 'web/src/brand', name)), readFileSync(join(Root, 'work/web/src/brand', name)), `brand/${name}`);
}
// A passing target-only check must not hide edits omitted from targets.json.
const Managed = new Set([...Targets, ...Added]);
let Unchanged = 0;
const Unlisted = [];
function verifyUnchanged(directory, prefix = '') {
  for (const entry of readdirSync(directory, {withFileTypes:true})) {
    const name = `${prefix}${entry.name}`;
    if (entry.isDirectory()) { verifyUnchanged(join(directory,entry.name), `${name}/`); continue; }
    if (Managed.has(name)) continue;
    const actual = join(Root,'work',name), original = join(directory,entry.name);
    if (entry.isSymbolicLink()) {
      let stat;
      try { stat = lstatSync(actual); } catch { Unlisted.push(`Deleted symlink: ${name}`); continue; }
      if (!stat.isSymbolicLink() || readlinkSync(actual) !== readlinkSync(original)) Unlisted.push(`Symlink: ${name}`);
    } else {
      if (!existsSync(actual)) { Unlisted.push(`Deleted: ${name}`); continue; }
      const before=readFileSync(original), after=readFileSync(actual);
      if (!(before.equals(after) || isUtf8(before) && isUtf8(after) &&
        before.toString('utf8').replaceAll('\r\n','\n') === after.toString('utf8').replaceAll('\r\n','\n')))
        Unlisted.push(name);
    }
    Unchanged++;
  }
}
verifyUnchanged(Source);
assert.deepEqual(Unlisted, [], 'Upstream changes must be recorded or restored, not omitted');
console.log(`PASS: all ${Targets.length} hash-pinned source patches reproduce the tested work tree.`);
console.log(`PASS: all ${Added.length} overlay files reproduce the tested work tree byte-for-byte.`);
console.log(`PASS: ${Unchanged} other upstream files have no unlisted changes.`);
