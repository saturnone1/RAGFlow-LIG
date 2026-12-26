import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

const root = resolve(process.argv[2] ?? 'RAGFlow');
const read = (file) => readFileSync(resolve(root, file), 'utf8');
function leaves(object, prefix = '') {
  return Object.entries(object).flatMap(([key, value]) => {
    const path = prefix + key;
    return typeof value === 'object' ? leaves(value, path + '.') : [path];
  });
}
async function keys(language) {
  const url = pathToFileURL(resolve(root, 'web/src/locales', language + '.ts'));
  return leaves((await import(url)).default.translation).sort();
}
const en = await keys('en');
const ko = await keys('ko');
const missing = en.filter((key) => !ko.includes(key));
console.log({ en: en.length, ko: ko.length, missing });
assert.deepEqual(ko, en, 'English and Korean translation paths must match');
const home = read('web/src/pages/home/index.tsx');
assert.match(home, /<Recents\s*\/>[\s\S]*<Templates\s*\/>/);
assert.doesNotMatch(home, /Banner|Carousel|BrandMark|Welcome/);
assert.match(read('web/src/locales/config.ts'), /VITE_DEFAULT_LANGUAGE_CODE \|\| LanguageAbbreviation.Ko/);
assert.match(read('web/index.html'), /connect-src 'self' blob: data:/);
