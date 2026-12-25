import { spawn } from 'node:child_process';
import { createWriteStream, readFileSync } from 'node:fs';
import { pipeline } from 'node:stream/promises';
const child = spawn('docker', ['exec', '-i', 'lig-ragflow-ragflow-cpu-1', '/ragflow/.venv/bin/python', '-', 'export'], { stdio: ['pipe', 'pipe', 'inherit'] });
child.stdin.end(readFileSync(new URL('./storage-snapshot.py', import.meta.url)));
const done = new Promise((resolve, reject) => child.once('exit', code => code === 0 ? resolve() : reject(new Error(`Snapshot export failed (${code})`))));
await Promise.all([pipeline(child.stdout, createWriteStream('F:/LIG-RAGFlow-Migration/v1.0.0/snapshots/minio-current.tar', { flags: 'wx' })), done]);
console.log('Read-only current-object snapshot saved outside the repository.');
