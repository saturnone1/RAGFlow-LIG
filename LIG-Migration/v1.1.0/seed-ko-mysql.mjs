import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

// Existing MySQL installations may skip seeding when the schema is current.
// Only fill missing Korean metadata on matching built-ins. Preserve custom text and DSLs.
const dir = 'RAGFlow/internal/agent/templates';
const literal = (text) => "CONVERT(X'" + Buffer.from(text).toString('hex') + "' USING utf8mb4)";
console.log('START TRANSACTION;');
for (const file of readdirSync(dir).filter((f) => f.endsWith('.json'))) {
  const template = JSON.parse(readFileSync(join(dir, file), 'utf8'));
  if (!template.title?.ko || !template.description?.ko) continue;
  for (const column of ['title', 'description']) {
    const { en, ko } = template[column];
    console.log(`UPDATE canvas_template
SET ${column} = JSON_INSERT(${column}, '$.ko', ${literal(ko)})
WHERE BINARY id = BINARY ${literal(String(template.id))}
  AND JSON_VALID(${column})
  AND BINARY JSON_UNQUOTE(JSON_EXTRACT(${column}, '$.en')) = BINARY ${literal(en)}
  AND NOT JSON_CONTAINS_PATH(${column}, 'one', '$.ko');`);
  }
}
console.log('COMMIT;');
