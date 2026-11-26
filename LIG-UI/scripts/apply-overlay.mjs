import { cpSync, readFileSync, writeFileSync } from 'node:fs';
import { createHash } from 'node:crypto';
import { dirname, join, resolve, relative, isAbsolute } from 'node:path';
import { fileURLToPath } from 'node:url';

const [webRoot, overlayRoot] = process.argv.slice(2);
if (!webRoot || !overlayRoot) throw new Error('Usage: node apply-overlay.mjs <web-root> <overlay-root>');
const root = resolve(webRoot);
const directory = resolve(dirname(fileURLToPath(import.meta.url)), '../patches');
const manifest = JSON.parse(readFileSync(join(directory, 'manifest.json'), 'utf8'));
if (manifest.version !== 'v0.27.2') throw new Error('Unsupported UI patch version');
const digest = (content) => createHash('sha256').update(content).digest('hex');
const prepared = [];
for (const [name, spec] of Object.entries(manifest.files)) {
  const path = resolve(root, name);
  const rel = relative(root, path);
  if (rel.startsWith('..') || isAbsolute(rel)) throw new Error(`UI patch escapes source root: ${name}`);
  const original = readFileSync(path, 'utf8').replace(/\r\n/g, '\n');
  if (digest(original) !== spec.source_sha256) throw new Error(`Unsupported RAGFlow v0.27.2 web source: ${name}`);
  const lines = original.match(/[^\n]*\n|[^\n]+$/g) ?? [];
  for (const edit of [...spec.edits].reverse()) lines.splice(edit.start, edit.end - edit.start, ...edit.lines);
  const output = lines.join('');
  if (digest(output) !== spec.output_sha256) throw new Error(`Invalid UI patch output: ${name}`);
  prepared.push([path, output]);
}
for (const [path, output] of prepared) writeFileSync(path, output, 'utf8');
cpSync(overlayRoot, root, { recursive: true, force: true });
console.log(`Applied ${prepared.length} verified UI patches for v0.27.2`);
