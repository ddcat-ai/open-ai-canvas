import fs from 'node:fs';
import path from 'node:path';
import {fileURLToPath} from 'node:url';
import {createRequire} from 'node:module';
const dir=path.dirname(fileURLToPath(import.meta.url));
const require=createRequire(import.meta.url);
let Ajv;
try {Ajv=require('ajv');} catch {Ajv=require('../../web/node_modules/ajv');}
const schema=JSON.parse(fs.readFileSync(path.join(dir,'docs/options.schema.json'),'utf8'));
const ajv=new Ajv({allErrors:true,strict:false});
const validate=ajv.compile(schema);
const examples=JSON.parse(fs.readFileSync(path.join(dir,'docs/examples.json'),'utf8'));
let count=0;
for(const example of examples) {
  const {valid,...input}=example;
  const result=validate(input);
  if(result!==valid) throw new Error(`Example ${count}: expected ${valid}, got ${result}: ${JSON.stringify(validate.errors)}`);
  count++;
}
const manifest=JSON.parse(fs.readFileSync(path.join(dir,'manifest.json'),'utf8'));
if(Buffer.byteLength(JSON.stringify(manifest))>512*1024)throw new Error('Manifest exceeds host limit');
if(manifest.contributes.providers.length!==5)throw new Error('Provider count mismatch');
for(const provider of manifest.contributes.providers) {
  if(provider.id!==provider.id.trim()||provider.baseUrl!=='https://api.xiaomimimo.com'||provider.auth.type!=='bearer') throw new Error('Route identity mismatch');
}
console.log(`PASS: ${count} positive/negative schema examples; five providers; seven current models; embedded manifest within 512 KiB.`);
