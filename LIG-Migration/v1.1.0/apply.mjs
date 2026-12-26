import { createHash } from 'node:crypto';
import { cpSync, existsSync, mkdirSync, lstatSync, readlinkSync, readFileSync, unlinkSync, writeFileSync } from 'node:fs';
import { dirname, isAbsolute, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const Directory = dirname(fileURLToPath(import.meta.url));
const [Mode, SourceRoot, WorkRoot] = process.argv.slice(2);
if (!['record', 'apply'].includes(Mode) || !SourceRoot || !WorkRoot) {
  throw new Error('Usage: node apply.mjs record|apply <official-v1.1.0-source> <separate-work-tree>');
}
const Source = resolve(SourceRoot);
const Work = resolve(WorkRoot);
if (Source === Work) throw new Error('공식 원본과 작업 공간을 분리하십시오.');
const Digest = (value) => createHash('sha256').update(value).digest('hex');
const Read = (path) => readFileSync(path, 'utf8').replaceAll('\r\n', '\n');
// Upstream ships a dangling relative test fixture link. Hash its target text
// and never follow links when validating or deleting a patch target.
const ReadSource = (path) => lstatSync(path).isSymbolicLink() ? readlinkSync(path) : Read(path);
const Lines = (value) => value.match(/[^\n]*\n|[^\n]+$/g) ?? [];
const SafePath = (root, name) => {
  const path = resolve(root, name);
  const part = relative(root, path);
  if (part.startsWith('..') || isAbsolute(part)) throw new Error(`Path escapes source tree: ${name}`);
  return path;
};
const ManifestPath = join(Directory, 'patches.json');
if (Mode === 'record') {
  const Targets = JSON.parse(Read(join(Directory, 'targets.json')));
  const Files = {};
  for (const name of Targets) {
    const original = name.startsWith('mcp/')
      ? Read(SafePath(resolve(Directory, '../../RAGFlow-MCP-LIG'), name.slice(4)))
      : ReadSource(SafePath(Source, name));
    const outputPath = SafePath(Work, name);
    if (!existsSync(outputPath)) {
      Files[name] = { source_sha256: Digest(original), delete: true };
      continue;
    }
    const output = Read(outputPath);
    const before = Lines(original);
    const after = Lines(output);
    let start = 0;
    while (start < before.length && start < after.length && before[start] === after[start]) start++;
    let tail = 0;
    while (tail < before.length - start && tail < after.length - start && before.at(-1-tail) === after.at(-1-tail)) tail++;
    Files[name] = { source_sha256: Digest(original), output_sha256: Digest(output), start, end: before.length-tail, lines: after.slice(start, after.length-tail) };
  }
  writeFileSync(ManifestPath, JSON.stringify({ version: 'v1.1.0', files: Files }, null, 2)+'\n');
} else {
  const Manifest = JSON.parse(Read(ManifestPath));
  if (Manifest.version !== 'v1.1.0') throw new Error('Unsupported source version');
  const Prepared = [];
  for (const [name, spec] of Object.entries(Manifest.files)) {
    const path = SafePath(Work, name);
    const original = ReadSource(path);
    if (Digest(original) !== spec.source_sha256) throw new Error(`Wrong v1.1.0 source: ${name}`);
    if (spec.delete === true) {
      Prepared.push([path, null]);
      continue;
    }
    if (lstatSync(path).isSymbolicLink()) throw new Error(`Cannot write through link: ${name}`);
    const lines = Lines(original);
    lines.splice(spec.start, spec.end-spec.start, ...spec.lines);
    const output = lines.join('');
    if (Digest(output) !== spec.output_sha256) throw new Error(`Invalid patch: ${name}`);
    Prepared.push([path, output]);
  }
  // 모든 원본 해시 검사를 통과한 뒤에만 변경합니다.
  for (const [path, output] of Prepared) {
    if (output === null) unlinkSync(path);
    else writeFileSync(path, output);
  }
  cpSync(join(Directory, 'overlay'), Work, { recursive: true });
  const BrandRoot = resolve(Directory, '../../LIG-UI/overlay');
  mkdirSync(join(Work, 'web/src/brand'), { recursive: true });
  for (const name of ['brand-login-shell.tsx', 'brand-logo.tsx', 'brand-video.tsx', 'brand.css', 'config.ts']) {
    cpSync(join(BrandRoot, 'src/brand', name), join(Work, 'web/src/brand', name));
  }
  if (!existsSync(join(BrandRoot, 'public/brand'))) throw new Error('브랜드 로컬 자산이 없습니다.');
  cpSync(join(BrandRoot, 'public/brand'), join(Work, 'web/public/brand'), { recursive: true });
  console.log(`Applied ${Prepared.length} hash-pinned v1.1.0 patches in the isolated work tree.`);
}
