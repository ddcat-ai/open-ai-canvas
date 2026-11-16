import { readFile } from 'node:fs/promises';
import Ajv from '../../web/node_modules/ajv/lib/ajv.js';

const schema = JSON.parse(await readFile(new URL('./docs/options.schema.json', import.meta.url), 'utf8'));
const document = await readFile(new URL('./docs/interface.md', import.meta.url), 'utf8');
const ajv = new Ajv({ allErrors: true });
ajv.addSchema(schema, 'wan3-options');
let checked = 0;
for (const match of document.matchAll(/```json\n([\s\S]*?)\n```/g)) {
  let request;
  try { request = JSON.parse(match[1]); } catch { continue; }
  if (!request.providerOptions) continue;
  for (const [providerID, options] of Object.entries(request.providerOptions)) {
    const branch = providerID.endsWith('-native') ? 'native' : 'flat';
    const validate = ajv.compile({ $ref: `wan3-options#/definitions/${branch}` });
    if (!validate(options)) throw new Error(`${providerID} example failed: ${JSON.stringify(validate.errors)}`);
    checked += 1;
  }
}
if (checked !== 2) throw new Error(`expected two complete request examples, got ${checked}`);
const manifestBytes = await readFile(new URL('./manifest.json', import.meta.url));
if (manifestBytes.length > 512 * 1024) throw new Error('manifest exceeds host 512 KiB limit');
console.log(`schema validated ${checked} complete documentation examples; manifest ${manifestBytes.length}/524288 bytes`);
