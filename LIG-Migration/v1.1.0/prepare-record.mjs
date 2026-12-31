// 현재 LIG 소스(RAGFlow/)와 공식 v1.1.0 원본을 비교해 targets.json과 overlay/를 만든다.
// 사용: node prepare-record.mjs <official-v1.1.0-source>
// 이후 `node apply.mjs record <official-v1.1.0-source> ../../RAGFlow`로 patches.json을 기록한다.
import { execFileSync } from 'node:child_process';
import { existsSync, lstatSync, mkdirSync, readdirSync, readFileSync, readlinkSync, rmSync, writeFileSync } from 'node:fs';
import { isUtf8 } from 'node:buffer';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const Directory = dirname(fileURLToPath(import.meta.url));
const Source = resolve(process.argv[2] ?? '');
const Ours = resolve(Directory, '../../RAGFlow');
if (!process.argv[2] || !existsSync(Source)) throw new Error('Usage: node prepare-record.mjs <official-v1.1.0-source>');

// apply.mjs가 LIG-UI/overlay에서 직접 복사하는 브랜드 파일은 overlay와 targets에서 제외한다.
const BrandSources = ['brand-login-shell.tsx', 'brand-logo.tsx', 'brand-video.tsx', 'brand.css', 'config.ts'].map((n) => `web/src/brand/${n}`);
const IsBrandAsset = (name) => BrandSources.includes(name) || name.startsWith('web/public/brand/');
const BinaryExtensions = /\.(png|jpe?g|gif|webp|ico|woff2?|ttf|otf|mp4|webm|zip|gz|tar|so|a|bin|pdf|docx|xlsx|pptx)$/i;
// 공식 소스에는 대상이 없는 심볼릭 링크가 있어 링크는 따라가지 않고 링크 값으로 비교한다.
const present = (path) => !!lstatSync(path, { throwIfNoEntry: false });
const normalized = (path) => {
  if (lstatSync(path).isSymbolicLink()) return Buffer.from(readlinkSync(path));
  const bytes = readFileSync(path);
  if (BinaryExtensions.test(path) || bytes.includes(0) || !isUtf8(bytes)) return bytes;
  return Buffer.from(bytes.toString('utf8').replaceAll('\r\n', '\n'));
};

const listed = execFileSync('git', ['-C', Ours, 'ls-files', '-co', '--exclude-standard', '-z'], { maxBuffer: 1 << 29 })
  .toString('utf8').split('\0').filter(Boolean).filter((name) => present(join(Ours, name)));
const oursFiles = new Set(listed);

const targets = [];
const overlay = [];
for (const name of listed) {
  if (IsBrandAsset(name)) continue;
  const official = join(Source, name);
  if (!present(official)) { overlay.push(name); continue; }
  if (!normalized(join(Ours, name)).equals(normalized(official))) targets.push(name);
}
// 공식 파일을 LIG가 지운 경우는 명시적 삭제 대상이다.
const walk = (root, prefix = '') => readdirSync(root, { withFileTypes: true }).flatMap((entry) => {
  if (entry.name === "node_modules") return [];
  const name = `${prefix}${entry.name}`;
  return entry.isDirectory() ? walk(join(root, entry.name), `${name}/`) : [name];
});
for (const name of walk(Source)) {
  if (!oursFiles.has(name) && !IsBrandAsset(name)) targets.push(name);
}
targets.sort();
// RAGFlow-MCP-LIG 소스는 RAGFlow 공식 버전과 무관하므로 v1.0.0 기록을 그대로 이어받는다.
const mcp = JSON.parse(readFileSync(join(Directory, '../v1.0.0/targets.json'), 'utf8')).filter((n) => n.startsWith('mcp/'));
writeFileSync(join(Directory, 'targets.json'), JSON.stringify([...targets, ...mcp], null, 2) + '\n');

rmSync(join(Directory, 'overlay'), { recursive: true, force: true });
for (const name of overlay) {
  const destination = join(Directory, 'overlay', name);
  mkdirSync(dirname(destination), { recursive: true });
  writeFileSync(destination, normalized(join(Ours, name)));
}
console.log(`targets ${targets.length} (+${mcp.length} mcp), overlay ${overlay.length}`);
