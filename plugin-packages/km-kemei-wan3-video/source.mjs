import { writeFile, readFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

// Only generates this package; execution remains the host's declarative DSL.
const root = dirname(fileURLToPath(import.meta.url));
const id = 'km-kemei-wan3-video';
const R = (path) => ({ $ref: path });
const O = (key) => R(`request.providerOptions.${id}.${key}`);
const op = (name, ...args) => ({ [`$${name}`]: args });
const eq = (a, b) => op('eq', a, b);
const ne = (a, b) => op('ne', a, b);
const and = (...args) => op('and', ...args);
const or = (...args) => op('or', ...args);
const not = (x) => ({ $not: x });
const len = (x) => ({ $len: x });
const gt = (a, b) => op('gt', a, b);
const coal = (...args) => op('coalesce', ...args);
const iff = (condition, then, otherwise = null) => ({ $if: { condition, then, else: otherwise } });
const omit = (x) => ({ $omitEmpty: x });
const map = (from, expression, as = 'm') => ({ $map: { from, as, in: expression } });
const filter = (from, where, as = 'm') => ({ $filter: { from, as, where } });
const cat = (...arrays) => op('concatArrays', ...arrays);
const sort = (x) => ({ $sortByOrder: x });
const upper = (x) => ({ $upper: x });
const lower = (x) => ({ $lower: x });
const resolution = (x) => upper({ $trim: x });
const present = (x) => ne(omit(x), null);
const count = (from, roles) => len(filter(from, op('in', R('m.type'), roles)));
const has = (from, roles) => gt(count(from, roles), 0);
const canonical = {
  model: R('request.model'), prompt: R('request.prompt'),
  duration: coal(R('request.output.duration'), omit(iff(ne(R('request.duration'), 0), R('request.duration')))),
  resolution: coal(R('request.output.resolution'), R('request.resolution')),
  ratio: coal(R('request.output.aspectRatio'), R('request.aspectRatio')),
  generate_audio: or(eq(R('request.output.generateAudio'), true), eq(R('request.generateAudio'), true)),
  watermark: or(eq(R('request.output.watermark'), true), eq(R('request.watermark'), true)),
};
const fields = ['images', 'image_urls', 'videos', 'audios', 'files', 'links'];
const roles = ['first_frame', 'last_frame', 'reference_image', 'reference_video', 'reference_audio', 'file', 'link'];
const frameRoles = roles.slice(0, 2);
const refRoles = roles.slice(2);
const kinds = ['image', 'video', 'audio', 'file', 'link'];
const canonicalMedia = Object.fromEntries(kinds.map((kind) => [kind,
  kind === 'file' || kind === 'link'
    ? sort(filter(R('request.inputs'), eq(R('m.kind'), kind)))
    : sort(R(`request.${kind}s`)),
]));
const canonicalAll = cat(...Object.values(canonicalMedia));
const rawFlatAll = cat(...fields.map(O));
const defaultRole = (kind, array) => kind === 'image'
  ? iff(eq(len(array), 1), 'first_frame', iff(eq(len(array), 2), iff(eq(R('mIndex'), 0), 'first_frame', 'last_frame'), 'reference_image'))
  : ({ video: 'reference_video', audio: 'reference_audio', file: 'file', link: 'link' })[kind];
const canonicalRole = (kind) => iff(eq(R('m.role'), 'reference'), ({ image: 'reference_image', video: 'reference_video', audio: 'reference_audio' })[kind] || kind, omit(R('m.role')));
const wireMedia = {};
const normalizedMedia = {};
for (const kind of kinds) {
  const raw = kind === 'image' ? coal(O('images'), O('image_urls')) : O(`${kind}s`);
  wireMedia[kind] = coal(raw, map(canonicalMedia[kind], { url: R('m.value'), role: canonicalRole(kind) }));
  // Normalize only for validation/native mapping; flat payload preserves unroled images for gateway inference.
  normalizedMedia[kind] = map(wireMedia[kind], {
    url: coal(R('m.url'), R('m')),
    type: coal(R('m.role'), R('m.type'), defaultRole(kind, wireMedia[kind])),
  });
}
const flatAll = cat(...Object.values(normalizedMedia));
const scalar = (key) => coal(canonical[key], O(key));
const flatBody = {
  model: scalar('model'), prompt: scalar('prompt'),
  negative_prompt: omit(O('negative_prompt')),
  images: omit(iff(present(O('image_urls')), null, wireMedia.image)),
  image_urls: omit(O('image_urls')),
  videos: omit(wireMedia.video), audios: omit(wireMedia.audio), files: omit(wireMedia.file), links: omit(wireMedia.link),
  resolution: omit(resolution(coal(canonical.resolution, O('resolution')))), size: omit(resolution(O('size'))),
  ratio: omit(scalar('ratio')), duration: omit(scalar('duration')),
  generate_audio: canonical.generate_audio, watermark: canonical.watermark,
  web_search: omit(O('web_search')), seed: omit(O('seed')),
};
const rule = (assert, message) => ({ assert, message });
const equalIfSet = (raw, value, message, normalize = (x) => x) => rule(or(not(present(raw)), not(present(value)), eq(normalize(raw), normalize(value))), message);
const basicRules = [
  rule(eq(R('request.capability'), 'video'), '请选择视频生成能力。'),
];
const flatRules = [
  ...basicRules,
  rule(present({ $trim: scalar('model') }), '请选择或配置非空的上游模型 ID。'),
  rule(present(scalar('prompt')), 'OpenAI 兼容接口需要非空 prompt。'),
  rule(not(and(gt(len(canonicalAll), 0), gt(len(rawFlatAll), 0))), 'canonical 媒体与 providerOptions 媒体不能同时提供；请使用一个来源，避免静默覆盖和预算不一致。'),
  rule(not(and(present(O('images')), present(O('image_urls')))), 'images 和 image_urls 是别名，请只提供一个。'),
  rule(eq(O('input'), null), 'input 原生结构请使用 km-kemei-wan3-video-native。'),
  rule(eq(O('parameters'), null), 'parameters 原生结构请使用 km-kemei-wan3-video-native。'),
  ...['model', 'prompt', 'duration', 'ratio', 'generate_audio', 'watermark'].map((key) => equalIfSet(O(key), canonical[key], `${key} 与 canonical 字段冲突；请同步 canonical 输出配置。`)),
  equalIfSet(O('resolution'), canonical.resolution, 'resolution 与 canonical 分辨率冲突。', resolution),
  equalIfSet(O('size'), coal(canonical.resolution, O('resolution')), 'size 与 resolution 分辨率冲突。', resolution),
  ...[canonical.resolution, O('resolution'), O('size')].map((value) => rule(or(not(present(value)), op('in', resolution(value), ['1080P', '720P', '480P'])), 'resolution / size 仅支持 1080P、720P、480P；允许大小写及首尾空白。')),
];
function mediaRules(media, strictAudio, native = false) {
  return [
    rule(eq(len(filter(media, not(op('in', R('m.type'), roles)))), 0), '媒体角色仅支持 first_frame、last_frame、reference_image、reference_video、reference_audio、file、link。'),
    rule(not(and(has(media, frameRoles), has(media, refRoles))), '首尾帧与 reference_*、file、link 参考场景不能混用。'),
    ...(strictAudio ? [rule(or(not(has(media, ['reference_audio'])), has(media, ['reference_image', 'reference_video'])), '可美万相音频参考至少需要一张参考图或一段参考视频；不能仅音频参考。')] : []),
    rule(eq(len(filter(media, not(op('in', { $first: op('split', R('m.url'), ':') }, (native ? ['http', 'https', 'oss', 'data'] : ['http', 'https', 'data']))))), 0), '媒体必须是 HTTP(S) URL；图片也支持 Base64 Data URI。'),
    rule(eq(len(filter(media, and(not(op('in', R('m.type'), ['first_frame', 'last_frame', 'reference_image'])), not(op('in', { $first: op('split', R('m.url'), ':') }, native ? ['http', 'https', 'oss'] : ['http', 'https']))))), 0), '视频、音频和文件必须使用可访问的 URL，完整视频原样提交。'),
    ...(native ? [rule(eq(len(filter(media, and(eq(R('m.type'), 'link'), not(op('in', { $first: op('split', R('m.url'), ':') }, ['http', 'https']))))), 0), '原生 link 必须是公开 HTTP(S) 网页。')] : []),
  ];
}
const scope = (values, expression) => ({ $first: map([values], expression, 'v') });
flatRules.push(rule(scope({ media: flatAll }, and(...mediaRules(R('v.media'), true).map((r) => r.assert))), '媒体角色/URL 无效、首尾帧与参考场景混用，或音频参考缺少参考图/视频；请检查完整媒体契约。'));
// Check role/type disagreement without rewriting raw objects.
flatRules.push(rule(eq(len(filter(rawFlatAll, and(present(R('m.role')), present(R('m.type')), ne(R('m.role'), R('m.type'))))), 0), '同一媒体的 role 与 type 必须一致。'));
const nativeInput = coal(O('input'), { prompt: omit(canonical.prompt), media: omit(cat(...Object.values(normalizedMedia))) });
const nativeMediaValue = coal(O('input.media'), iff(present(O('input')), [], cat(...Object.values(normalizedMedia))));
const nativeMedia = R('v.media');
const nativeParameters = coal(O('parameters'), {
  resolution: omit(upper(canonical.resolution)), ratio: omit(canonical.ratio), duration: omit(canonical.duration),
  audio: canonical.generate_audio, watermark: canonical.watermark,
});
const nativeRules = [
  ...basicRules,
  rule(present({ $trim: canonical.model }), '请选择或配置非空的上游模型 ID。'),
  rule(or(eq(O('input'), null), present(O('input'))), 'raw input 不能是空对象。'),
  rule(or(eq(O('parameters'), null), present(O('parameters'))), 'raw parameters 不能是空对象，须显式包含 audio/watermark。'),
  rule(or(present(coal(O('input.prompt'), canonical.prompt)), gt(len(nativeMedia), 0)), '原生接口 input.prompt 与 input.media 至少提供一项。'),
  rule(not(and(present(O('input')), gt(len(canonicalAll), 0))), '原生 raw input 与 canonical 媒体不能混用；请选择一个媒体来源。'),
  rule(eq(len(rawFlatAll), 0), '原生 profile 请把高级媒体放入 input.media；不接受扁平媒体字段。'),
  ...['model', 'prompt', 'negative_prompt', 'resolution', 'size', 'ratio', 'duration', 'generate_audio', 'watermark', 'web_search', 'seed'].map((key) => rule(eq(O(key), null), `原生 profile 不接受扁平 ${key}，请使用 canonical 或 input/parameters。`)),
  equalIfSet(O('input.prompt'), canonical.prompt, 'raw input.prompt 与 canonical prompt 冲突。'),
  rule(or(not(present(O('input'))), not(present(canonical.prompt)), eq(O('input.prompt'), canonical.prompt)), 'raw input 存在时必须显式保留 canonical prompt。'),
  ...['duration', 'ratio'].map((key) => equalIfSet(O(`parameters.${key}`), canonical[key], `原生 parameters.${key} 与 canonical 输出冲突。`)),
  equalIfSet(O('parameters.resolution'), canonical.resolution, '原生 parameters.resolution 与 canonical 输出冲突。', upper),
  equalIfSet(O('parameters.audio'), canonical.generate_audio, '原生 parameters.audio 与 canonical generateAudio 冲突。'),
  equalIfSet(O('parameters.watermark'), canonical.watermark, '原生 parameters.watermark 与 canonical watermark 冲突。'),
  ...mediaRules(nativeMedia, false, true),
];
// Raw parameters are passed unchanged: missing canonical fields would otherwise activate supplier defaults.
for (const [key, value] of Object.entries({ duration: canonical.duration, ratio: canonical.ratio, resolution: canonical.resolution })) {
  nativeRules.push(rule(or(not(present(O('parameters'))), not(present(value)), present(O(`parameters.${key}`))), `raw parameters 必须包含已设置的 canonical ${key}，避免供应商默认值替换输出。`));
}
for (const [key, value] of Object.entries({ audio: canonical.generate_audio, watermark: canonical.watermark })) {
  nativeRules.push(rule(or(not(present(O('parameters'))), eq(O(`parameters.${key}`), value)), `raw parameters 必须显式包含 ${key} 并与 canonical 布尔值一致。`));
}
const nativeLimits = { first_frame: 1, last_frame: 1, reference_image: 10, reference_video: 5, reference_audio: 5, file: 1, link: 1 };
for (const [role, limit] of Object.entries(nativeLimits)) nativeRules.push(rule(op('lte', count(nativeMedia, [role]), limit), `原生 ${role} 最多 ${limit} 项。`));
nativeRules.push(
  rule(not(and(has(nativeMedia, ['file']), has(nativeMedia, ['link']))), '原生 file 与 link 只能二选一。'),
  rule(or(not(has(nativeMedia, ['file', 'link'])), ne(O('parameters.prompt_extend'), false)), '原生 file/link 场景要求 prompt_extend=true（未提供时官方默认为 true）。'),
  rule(op('in', coal(O('parameters.resolution'), upper(canonical.resolution), '1080P'), ['1080P', '720P', '480P']), '原生 resolution 仅支持 1080P、720P、480P。'),
  rule(op('in', coal(O('parameters.ratio'), canonical.ratio, 'adaptive'), ['adaptive', '21:9', '16:9', '4:3', '1:1', '3:4', '9:16']), '原生 ratio 超出官方取值。'),
  rule(or(eq(coal(O('parameters.duration'), canonical.duration, 5), -1), and(op('gte', coal(O('parameters.duration'), canonical.duration, 5), 2), op('lte', coal(O('parameters.duration'), canonical.duration, 5), 30))), '原生 duration 为 -1 或 2–30 秒。'),
  rule(and(op('gte', coal(O('parameters.seed'), -1), -1), op('lte', coal(O('parameters.seed'), -1), 2147483647)), '原生 seed 为 -1 或 0–2147483647。'),
);
const response = {
  taskId: coal(R('response.id'), R('response.task_id'), R('response.output.task_id'), R('taskId')),
  status: iff(eq(lower(coal(R('response.status'), R('response.output.task_status'))), 'unknown'), 'failed', coal(R('response.status'), R('response.output.task_status'), 'pending')),
  videos: coal(R('response.content_url'), R('response.contentUrl'), R('response.data.content_url'), R('response.data.contentUrl'), R('response.output.content_url'),
    map(R('response.data'), coal(R('m.content_url'), R('m.contentUrl'), R('m.url'))), R('response.output.video_url'), R('response.video_url')),
  errorPaths: ['error.code', 'error.message', 'code', 'output.code'],
  messagePaths: ['error.message', 'message', 'fail_reason', 'output.message'],
  resultEphemeral: true, usage: R('response.usage'),
};
const parameters = [
  ['model', 'string', 'model', '渠道配置的上游模型 ID，例如 wan3.0-video；与高级参数重复时必须一致。', true],
  ['prompt', 'string', 'prompt / input.prompt', '视频描述；原生可使用纯媒体输入。'],
  ['images', 'media[]', 'images / input.media', '图片 URL 或 Base64 Data URI；canonical reference 转 reference_image。'],
  ['videos', 'media[]', 'videos / input.media', '完整参考视频可访问 URL；不会抽帧替代。'],
  ['audios', 'media[]', 'audios / input.media', '参考音频可访问 URL，需参考图片或视频。'],
  ['duration', 'integer', 'duration / parameters.duration', '秒数；优先 canonical output.duration。'],
  ['aspectRatio', 'string', 'ratio / parameters.ratio', '宽高比；优先 canonical output.aspectRatio。'],
  ['resolution', 'string', 'resolution / parameters.resolution', '分辨率；兼容接口去首尾空白并转大写，原生 canonical 转大写。'],
  ['generateAudio', 'boolean', 'generate_audio / parameters.audio', '生成声音；显式 false 保留。'],
  ['watermark', 'boolean', 'watermark / parameters.watermark', '水印；显式 false 保留。'],
  ['providerOptions', 'object', id, '高级字段仅从本插件命名空间读取；完整清单见 docs/options.schema.json。'],
].map(([name, type, mapping, description, required]) => ({ name, type, mapping, description, ...(required ? { required } : {}) }));
const extraParameter = (name, type, description) => ({ name: `options.${name}`, type, required: false, mapping: `providerOptions.${id}.${name}`, description });
const flatParameters = parameters.concat([
  ['model', 'string', '兼容别名；需与 canonical model 一致。'], ['prompt', 'string', '兼容别名；需与 canonical prompt 一致。'],
  ['negative_prompt', 'string', '可美通用兼容层透传；Wan3 原生未声明，不保证模型生效。'],
  ['images', 'array', '图片纯 URL 或 {url,role|type}；与 canonical 媒体不能同时提供。'],
  ['image_urls', 'array', 'images 的等效别名，二选一。'],
  ['videos', 'array', '完整参考视频 URL 或 {url,role|type}。'], ['audios', 'array', '参考音频 URL 或 {url,role|type}，需参考图/视频。'],
  ['files', 'array', '参考文件 URL 或 {url,role|type}；兼容层可与 links 同传。'], ['links', 'array', '公开网页 URL 或 {url,role|type}。'],
  ['resolution', 'string', '1080P / 720P / 480P；去首尾空白并转大写，与 canonical 值一致，未设置不补默认。'], ['size', 'string', '分辨率别名；去首尾空白并转大写，与 resolution 一致。'],
  ['ratio', 'string', '宽高比；与 canonical 值一致。'], ['duration', 'integer', '秒数；与 canonical 值一致。'],
  ['generate_audio', 'boolean', '与 canonical generateAudio 一致，false 保留。'], ['watermark', 'boolean', '与 canonical watermark 一致，false 保留。'],
  ['web_search', 'boolean', '可美通用兼容层透传，但万相明确忽略。'], ['seed', 'integer', '随机种子，0 原样保留。'],
].map((entry) => extraParameter(...entry)));
const nativeParametersList = parameters.concat([
  ['input', 'object', '完整原生 input 原样透传；不可与 canonical 媒体同时提供。'],
  ['input.prompt', 'string', '原生提示词；与非空 canonical prompt 一致。'], ['input.media', 'array', '原生 [{type,url}]；七类 role。'],
  ['parameters', 'object', '完整对象原样透传；须显式 audio/watermark 匹配 canonical。'],
  ['parameters.resolution', 'string', '1080P / 720P / 480P；镜像已设 canonical resolution。'],
  ['parameters.ratio', 'string', 'adaptive / 21:9 / 16:9 / 4:3 / 1:1 / 3:4 / 9:16；镜像 canonical aspectRatio。'],
  ['parameters.duration', 'integer', '-1 或 2–30；镜像已设 canonical duration。'],
  ['parameters.audio', 'boolean', '原生声音开关，匹配 canonical generateAudio。'],
  ['parameters.seed', 'integer', '-1 或 0–2147483647。'], ['parameters.prompt_extend', 'boolean', '官方默认 true；file/link 必须 true。'],
  ['parameters.watermark', 'boolean', '原生水印开关，匹配 canonical watermark。'],
].map((entry) => extraParameter(...entry)));
const common = {
  capabilities: ['video'], scopes: ['admin.system-channel', 'user.custom-channel', 'canvas', 'creation', 'agent'],
  baseUrl: 'https://ai.kemeitv.cn', requiresPublicMediaUrls: false, auth: { type: 'bearer', field: 'apiKey' }, parameters,
  inputMedia: { image: { transports: ['url', 'data-uri'], mimeTypes: ['image/jpeg', 'image/png', 'image/bmp', 'image/webp'] }, video: { transports: ['url'], mimeTypes: ['video/mp4', 'video/quicktime'], includesAudio: true }, audio: { transports: ['url'], mimeTypes: ['audio/wav', 'audio/mpeg'] } },
  response,
};
const manifest = {
  apiVersion: 'yingce.plugin/v2', id, name: '可美 Wan 3.0 Video', version: '1.0.3', author: '影策',
  description: '可美万相视频全参协议：OpenAI 扁平字段与 DashScope 原生 input/parameters 双 Provider。',
  permissions: ['generation.run', 'media.read'], configuration: { fields: [{ name: 'apiKey', type: 'secret', label: '可美平台 Token', required: true }] },
  contributes: { providers: [
    { ...common, id, label: '可美 Wan 3.0 Video（OpenAI）', parameters: flatParameters, validations: flatRules,
      create: { method: 'POST', path: '/v1/video/generations', originPath: true, contentType: 'application/json', body: flatBody },
      poll: { method: 'GET', path: '/v1/video/generations/{{taskId}}', originPath: true },
      cancel: { method: 'DELETE', path: '/v1/video/generations/{{taskId}}', originPath: true },
    },
    { ...common, id: `${id}-native`, label: '可美 Wan 3.0 Video（DashScope 原生）', parameters: nativeParametersList, validations: [rule(scope({ media: nativeMediaValue }, and(...nativeRules.map((r) => r.assert))), '原生参数无效或与 canonical 配置冲突；请检查模型、input 媒体角色/URL、首尾与参考互斥、file/link 二选一、数量限制，以及 parameters 的取值和 canonical 一致性。')],
      create: { method: 'POST', path: '/api/v1/services/aigc/video-generation/video-synthesis', originPath: true, contentType: 'application/json', headers: { 'X-DashScope-Async': 'enable' }, body: { model: R('request.model'), input: nativeInput, parameters: nativeParameters } },
      poll: { method: 'GET', path: '/api/v1/tasks/{{taskId}}', originPath: true },
    },
  ] },
};
// The real task caller namespaces options by the selected provider ID.
// Keep each profile's generated references and parameter metadata aligned with it.
manifest.contributes.providers[1] = JSON.parse(JSON.stringify(manifest.contributes.providers[1]), (_key, value) =>
  typeof value === 'string' ? value.replaceAll(`providerOptions.${id}.`, `providerOptions.${id}-native.`) : value);
manifest.contributes.providers[1].parameters.find((p) => p.name === 'providerOptions').mapping = `${id}-native`;
await writeFile(join(root, 'manifest.json'), `${JSON.stringify(manifest, null, 2)}\n`);
console.log(`generated ${id}: ${Buffer.byteLength(JSON.stringify(manifest))} compact bytes`);
