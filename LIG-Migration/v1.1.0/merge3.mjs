// 3-way 재생성: base=공식 v1.0.0, ours=현재 LIG 소스(RAGFlow/), theirs=공식 v1.1.0.
// 사용: node merge3.mjs <v1.0.0-source> <v1.1.0-source> <work-tree> [ours-tree]
// ours-tree 기본값은 이 저장소의 RAGFlow/이며, v1.0.0 기반 LIG 소스를 가리켜야 한다
// (예: `git archive afb36ef RAGFlow`로 푼 디렉터리).
// work-tree는 v1.1.0 복사본이어야 하며, 충돌 파일은 마커가 남고 conflicts.json에 기록된다.
import { execFileSync, spawnSync } from 'node:child_process';
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { tmpdir } from 'node:os';

const Directory = dirname(fileURLToPath(import.meta.url));
const [Base, Theirs, Work, OursArg] = process.argv.slice(2).map((p) => p && resolve(p));
if (!Base || !Theirs || !Work) throw new Error('Usage: node merge3.mjs <v1.0.0> <v1.1.0> <work>');
const Ours = OursArg ?? resolve(Directory, '../../RAGFlow');
const Targets = JSON.parse(readFileSync(join(Directory, '../v1.0.0/targets.json'), 'utf8')).filter((n) => !n.startsWith('mcp/'));
const norm = (p) => readFileSync(p, 'utf8').replaceAll('\r\n', '\n');
const tmp = mkdtempSync(join(tmpdir(), 'm3-'));
const result = { clean: [], unchanged_upstream: [], conflict: [], ours_deleted: [], upstream_deleted: [], binary_or_missing: [] };
for (const name of Targets) {
  const b = join(Base, name), o = join(Ours, name), t = join(Theirs, name), w = join(Work, name);
  if (!existsSync(o)) {
    (existsSync(t) ? result.ours_deleted : result.upstream_deleted).push(name);
    if (existsSync(w)) rmSync(w);
    continue;
  }
  if (!existsSync(t)) { result.upstream_deleted.push(name); continue; }
  const bt = norm(b), ot = norm(o), tt = norm(t);
  if (bt === tt) { mkdirSync(dirname(w), { recursive: true }); writeFileSync(w, ot); result.unchanged_upstream.push(name); continue; }
  const files = ['b', 'o', 't'].map((k, i) => { const f = join(tmp, k); writeFileSync(f, [bt, ot, tt][i]); return f; });
  const r = spawnSync('git', ['merge-file', '-p', '--diff3', '-L', 'LIG-v1.0.0', '-L', 'official-v1.0.0', '-L', 'official-v1.1.0', files[1], files[0], files[2]], { encoding: 'utf8', maxBuffer: 1 << 28 });
  mkdirSync(dirname(w), { recursive: true });
  writeFileSync(w, r.stdout);
  (r.status === 0 ? result.clean : result.conflict).push(name);
}
rmSync(tmp, { recursive: true, force: true });
writeFileSync(join(Directory, 'conflicts.json'), JSON.stringify(result, null, 2) + '\n');
for (const [k, v] of Object.entries(result)) console.log(k, v.length);
