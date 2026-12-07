import { writeFile } from 'node:fs/promises';

const id = 'tack2ai-magi2-video';
const ref = (path) => ({ $ref: path });
const op = (name, ...args) => ({ [`$${name}`]: args });
const eq = (a, b) => op('eq', a, b);
const and = (...args) => op('and', ...args);
const within = (value, choices) => op('in', value, choices);
const length = (value) => ({ $len: value });
const omit = (value) => ({ $omitEmpty: value });
const choose = (condition, then, otherwise) => ({ $if: { condition, then, else: otherwise } });
const map = (from, expression, as = 'item') => ({ $map: { from, as, in: expression } });
const filter = (from, where) => ({ $filter: { from, as: 'item', where } });
const first = (value) => ({ $first: value });
const coalesce = (...values) => op('coalesce', ...values);
const lower = (value) => ({ $lower: value });
const rule = (assert, message) => ({ assert, message });

const modes = ['text_to_video', 'image_to_video', 'first_last_frame', 'multi_ref'];
const ratios = ['16:9', '1:1', '21:9', '3:4', '4:3', '9:16'];
const resolutions = ['1080p', '480p', '720p'];
const frameTypes = ['first_frame', 'last_frame'];
const referenceTypes = ['reference_image', 'reference_video', 'reference_audio'];
const limits = { first_frame: 1, last_frame: 1, reference_image: 10, reference_video: 5, reference_audio: 5 };
const inputs = { $sortByOrder: ref('request.inputs') };
const output = (field, defaultValue) => coalesce(omit(ref(`request.output.${field}`)), defaultValue);
const duration = output('duration', 5);
const ratio = output('aspectRatio', '16:9');
const resolution = lower(output('resolution', '1080p'));
const prompt = ref('request.prompt');
const kind = ref('item.kind');
const role = ref('item.role');
const url = ref('item.url');
const mediaType = choose(eq(kind, 'image'),
  choose(within(role, frameTypes), role, 'reference_image'),
  choose(eq(kind, 'video'), 'reference_video', choose(eq(kind, 'audio'), 'reference_audio', 'unsupported')));
const typedMedia = map(inputs, { type: mediaType, url });
const count = (media, types) => length(filter(media, within(ref('item.type'), types)));

// A single start image is the host's standard image-to-video input.
const inferredMode = choose(eq(length(typedMedia), 0), 'text_to_video',
  choose(and(eq(length(typedMedia), 1), eq(count(typedMedia, ['first_frame', 'reference_image']), 1)),
    choose(eq(ref('request.operation'), 'reference_to_video'), 'multi_ref', 'image_to_video'),
    choose(op('gt', count(typedMedia, frameTypes), 0), 'first_last_frame', 'multi_ref')));
const mode = coalesce(omit(ref(`request.providerOptions.${id}.mode`)), inferredMode);
const media = ref('values.media');
const selectedMode = ref('values.mode');
const scope = (values, expression) => first(map([values], expression, 'values'));
const wireMedia = map(media, {
  type: choose(and(eq(length(media), 1), eq(ref('item.type'), 'first_frame'), eq(selectedMode, 'image_to_video')),
    'reference_image', ref('item.type')),
  url,
});
const validateMedia = (assert, message) => rule(scope({ media: typedMedia }, assert), message);
const validations = [
  rule(eq(ref('request.model'), 'MAGI-2'), '模型 ID 必须为 MAGI-2。'),
  rule(and(op('gt', length({ $trim: prompt }), 0), op('lte', length(prompt), 30000)), '提示词须包含 1–30000 个字符。'),
  rule(and(op('gte', duration, 4), op('lte', duration, 30)), 'MAGI-2 时长须为 4–30 秒。'),
  rule(within(ratio, ratios), 'MAGI-2 不支持所选宽高比。'),
  rule(within(resolution, resolutions), 'MAGI-2 仅支持 480p、720p、1080p。'),
  rule(within(mode, modes), 'MAGI-2 mode 无效。'),
  validateMedia(eq(length(filter(media, { $not: within(ref('item.type'), Object.keys(limits)) })), 0), '仅支持图片、视频和音频素材。'),
  validateMedia(eq(length(filter(media, { $not: and(
    within(lower(op('at', op('split', url, '://'), 0)), ['http', 'https']),
    op('gt', length(op('at', op('split', url, '://'), 1)), 0),
  ) })), 0), '素材须使用可公网访问的 HTTP(S) 文件直链。'),
  validateMedia(op('lte', length(media), 20), '素材总数最多 20 项。'),
  ...Object.entries(limits).map(([type, max]) => validateMedia(op('lte', count(media, [type]), max), `${type} 最多 ${max} 项。`)),
  rule(scope({ media: typedMedia, mode }, choose(eq(selectedMode, 'first_last_frame'),
    and(eq(length(media), 2), eq(count(media, ['first_frame']), 1), eq(count(media, ['last_frame']), 1)),
    choose(eq(selectedMode, 'image_to_video'), and(eq(length(media), 1), eq(count(media, ['first_frame', 'reference_image']), 1)),
      choose(eq(selectedMode, 'multi_ref'), and(op('gt', length(media), 0), eq(count(media, referenceTypes), length(media))),
        eq(length(media), 0))))), '素材与模式不匹配。首尾帧需各一张，图生视频需一张图，多参考需至少一项参考素材，文生视频无需素材。'),
];

const headers = { 'X-TD-Contract': 'td.video.v1' };
const parameter = (name, type, mapping, description) => ({ name, type, mapping, description });
const artifactURLs = filter(map(ref('response.artifacts'), ref('item.content_url')), omit(ref('item')));
const manifest = {
  apiVersion: 'yingce.plugin/v2', id, name: '源点动力 MAGI-2', version: '1.0.0', author: '影策',
  description: 'MAGI-2 视频生成，使用源点动力 TD 公共协议。',
  permissions: ['generation.run', 'media.read'],
  configuration: { fields: [{ name: 'apiKey', type: 'secret', label: '源点动力 API Key', required: true }] },
  contributes: { providers: [{
    id, label: '源点动力 MAGI-2（TD）', vendor: '源点动力', capabilities: ['video'],
    scopes: ['admin.system-channel', 'user.custom-channel', 'canvas', 'creation', 'agent'],
    baseUrl: 'https://ai.tack2ai.cn', auth: { type: 'bearer', field: 'apiKey' }, requiresPublicMediaUrls: true,
    parameters: [
      parameter('model', 'string', 'model', '固定为 MAGI-2。'),
      parameter('prompt', 'string', 'prompt', '必填，最长 30000 个字符。'),
      parameter('duration', 'integer', 'duration', '4–30 秒，默认 5 秒。'),
      parameter('aspectRatio', 'string', 'ratio', `默认 16:9。可选 ${ratios.join('、')}。`),
      parameter('resolution', 'string', 'resolution', `默认 1080p。可选 ${resolutions.join('、')}。`),
      parameter('providerOptions', 'object', id, `可选 mode，支持 ${modes.join('、')}。未设置时按输入素材推断。`),
    ],
    validations,
    create: { method: 'POST', path: '/v1/videos', originPath: true, headers, contentType: 'application/json', body: scope({ media: typedMedia, mode }, {
      model: ref('request.model'), prompt, duration, ratio, resolution, mode: selectedMode,
      input: choose(op('gt', length(media), 0), { media: wireMedia }, null),
    }) },
    poll: { method: 'GET', path: '/v1/tasks/{{taskId}}', originPath: true, headers },
    result: { method: 'GET', path: '/v1/tasks/{{taskId}}/artifacts', originPath: true, headers },
    response: {
      taskIdPaths: ['id', 'task_id'], statusPaths: ['status'], messagePaths: ['error.message', 'message'],
      videos: choose(op('gt', length(artifactURLs), 0), artifactURLs, omit(ref('response.legacy_content_url'))),
      resultEphemeral: true,
    },
  }] },
};

await writeFile(new URL('./manifest.json', import.meta.url), `${JSON.stringify(manifest, null, 2)}\n`);
