// 공식 v1.1.0 원본에 patches.json과 overlay/를 다시 적용한 결과가 RAGFlow/ 소스와 같은지 확인한다.
// 사용: node verify-patches.mjs <official-v1.1.0-source>
import assert from 'node:assert/strict';
import { cpSync, existsSync, lstatSync, readlinkSync, symlinkSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync } from 'node:fs';
import { isUtf8 } from 'node:buffer';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const Directory = dirname(fileURLToPath(import.meta.url));
const Source = resolve(process.argv[2] ?? '');
if (!process.argv[2] || !existsSync(Source)) throw new Error('Usage: node verify-patches.mjs <official-v1.1.0-source>');
const Expected = resolve(Directory, '../../RAGFlow');
const Work = mkdtempSync(join(tmpdir(), 'lig-v110-verify-'));
const Targets = JSON.parse(readFileSync(join(Directory, 'targets.json'), 'utf8'));
const BrandFiles = ['brand-login-shell.tsx', 'brand-logo.tsx', 'brand-video.tsx', 'brand.css', 'config.ts'];
const sameText = (a, b) => a.equals(b) || (isUtf8(a) && isUtf8(b) && a.toString('utf8').replaceAll('\r\n', '\n') === b.toString('utf8').replaceAll('\r\n', '\n'));
// 공식 소스에는 대상이 없는 심볼릭 링크가 있어 링크는 링크 값으로 비교한다.
const readEntry = (path) => lstatSync(path).isSymbolicLink() ? Buffer.from(readlinkSync(path)) : readFileSync(path);

try {
  for (const name of Targets) {
    const source = name.startsWith('mcp/') ? resolve(Directory, '../../RAGFlow-MCP-LIG', name.slice(4)) : join(Source, name);
    mkdirSync(dirname(join(Work, name)), { recursive: true });
    if (lstatSync(source).isSymbolicLink()) symlinkSync(readlinkSync(source), join(Work, name));
    else cpSync(source, join(Work, name));
  }
  execFileSync(process.execPath, [join(Directory, 'apply.mjs'), 'apply', Source, Work], { stdio: 'inherit' });

  for (const name of Targets.filter((n) => !n.startsWith('mcp/'))) {
    const actual = join(Work, name);
    const expected = join(Expected, name);
    assert.equal(!!lstatSync(actual, { throwIfNoEntry: false }), !!lstatSync(expected, { throwIfNoEntry: false }), name);
    if (existsSync(expected)) assert(sameText(readFileSync(actual), readFileSync(expected)), name);
  }
  const OverlayRoot = join(Directory, 'overlay');
  const overlayFiles = (directory, prefix = '') => readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
    assert(!entry.isSymbolicLink(), `Overlay must not contain symbolic links: ${prefix}${entry.name}`);
    const name = `${prefix}${entry.name}`;
    return entry.isDirectory() ? overlayFiles(join(directory, entry.name), `${name}/`) : [name];
  });
  const Added = overlayFiles(OverlayRoot);
  for (const name of Added) assert(sameText(readFileSync(join(Work, name)), readFileSync(join(Expected, name))), `overlay/${name}`);
  for (const name of BrandFiles) assert(sameText(readFileSync(join(Work, 'web/src/brand', name)), readFileSync(join(Expected, 'web/src/brand', name))), `brand/${name}`);

  // A passing target-only check must not hide edits omitted from targets.json.
  const Managed = new Set([...Targets, ...Added, ...BrandFiles.map((n) => `web/src/brand/${n}`)]);
  const Unlisted = [];
  let Unchanged = 0;
  const visit = (directory, prefix = '') => {
    for (const entry of readdirSync(directory, { withFileTypes: true })) {
      if (entry.name === "node_modules") continue;
      const name = `${prefix}${entry.name}`;
      if (entry.isDirectory()) { visit(join(directory, entry.name), `${name}/`); continue; }
      if (Managed.has(name)) continue;
      const expected = join(Expected, name);
      if (!lstatSync(expected, { throwIfNoEntry: false })) { Unlisted.push(`Deleted: ${name}`); continue; }
      if (!sameText(readEntry(join(directory, entry.name)), readEntry(expected))) Unlisted.push(name);
      Unchanged++;
    }
  };
  visit(Source);
  assert.deepEqual(Unlisted, [], 'Upstream changes must be recorded or restored, not omitted');
  console.log(`PASS: all ${Targets.length} hash-pinned source patches reproduce RAGFlow/.`);
  console.log(`PASS: all ${Added.length} overlay files reproduce RAGFlow/.`);
  console.log(`PASS: ${Unchanged} other upstream files have no unlisted changes.`);
} finally {
  rmSync(Work, { recursive: true, force: true });
}
