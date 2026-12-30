const origins = ['https://yuxibox.xyz', 'https://newapi.bobby707.xyz', 'https://8ip8.com', 'https://sd25.app'];

export const meta = {
  apiVersion: 1, key: 'yingce-video', name: '影策视频渠道', version: '1.0.11',
  author: { name: 'Yingce' }, models: ['yingce-video-router'],
  protocols: ['openai_video'], fetchMode: 'per_task',
  channelConfig: { type: 'object', properties: {
    catalog: { type: 'string', title: '已发布视频模型', format: 'textarea', default: '[]' },
  } },
  usageSchema: { sale: { type: 'number', unit: 'credit', description: '本次任务的 USD 基础售价' } },
};

function origin(ctx) {
  const base = String(ctx.baseUrl).replace(/\/$/, '');
  if (!origins.includes(base)) throw new Error('Unexpected video channel URL');
  return base;
}

function normalize(input) {
  input = Object.assign({}, input);
  for (const name of ['prompt_extend', 'watermark']) {
    if (input[name] !== undefined && input[name] !== false) throw new Error(name + ' must be false');
    delete input[name];
  }
  if (input.parameters !== undefined) {
    const parameters = input.parameters;
    if (!parameters || typeof parameters !== 'object' || Array.isArray(parameters)) throw new Error('Invalid parameters');
    for (const name of Object.keys(parameters)) {
      if (name === 'prompt_extend' || name === 'watermark') {
        if (parameters[name] !== false) throw new Error(name + ' must be false');
        continue;
      }
      if (!['duration', 'seconds', 'resolution', 'ratio', 'aspect_ratio', 'size'].includes(name)) throw new Error('Unsupported video parameter: ' + name);
      if (input[name] !== undefined && String(input[name]) !== String(parameters[name])) throw new Error('Conflicting ' + name);
      input[name] = parameters[name];
    }
    delete input.parameters;
  }
  if (input.input !== undefined) {
    const nested = input.input;
    if (!nested || typeof nested !== 'object' || Object.keys(nested).some(key => !['prompt', 'media'].includes(key))) throw new Error('Unsupported video input');
    if (nested.prompt !== undefined) {
      if (input.prompt !== undefined && input.prompt !== nested.prompt) throw new Error('Conflicting prompts');
      input.prompt = nested.prompt;
    }
    if (nested.media !== undefined) {
      if (!Array.isArray(nested.media)) throw new Error('Invalid input.media');
      const fields = { reference_image: 'images', reference_video: 'videos', reference_audio: 'audios', reference_voice: 'audios' };
      const refs = {};
      for (const media of nested.media) {
        const field = media && fields[media.type];
        if (typeof field !== 'string' || typeof media.url !== 'string') throw new Error('Invalid input.media item');
        (refs[field] || (refs[field] = [])).push(media.url);
      }
      for (const name of Object.keys(refs)) {
        if (input[name] !== undefined) throw new Error('Conflicting ' + name);
        input[name] = refs[name];
      }
    }
    delete input.input;
  }
  const allowed = ['model', 'prompt', 'seconds', 'duration', 'resolution', 'ratio', 'aspect_ratio', 'size', 'images', 'videos', 'audios', 'image_urls', 'video_urls', 'audio_urls', 'input_reference', 'content', 'generate_audio', 'enable_audio', 'mode'];
  for (const key of Object.keys(input)) {
    if (!allowed.includes(key)) throw new Error('Unsupported video parameter: ' + key);
  }
  if (input.mode !== undefined && input.mode !== 'first_last_frame') throw new Error('Unsupported video parameter: mode');
  if (!String(input.prompt || '').trim() && !Array.isArray(input.content)) throw new Error('prompt or content is required');
  const body = Object.assign({}, input);
  if (body.duration !== undefined) {
    if (body.seconds !== undefined && Number(body.seconds) !== Number(body.duration)) throw new Error('Conflicting durations');
    body.seconds = body.duration;
    delete body.duration;
  }
  if (body.seconds !== undefined) {
    body.seconds = Number(body.seconds);
    if (!Number.isSafeInteger(body.seconds) || body.seconds < 1) throw new Error('Invalid seconds');
  }
  if (body.resolution !== undefined) body.resolution = String(body.resolution).toLowerCase();
  return body;
}

function videoFailureMessage(body) {
  const message = body && body.error && body.error.message;
  if (typeof message !== 'string' || !message.trim()) return '视频生成失败';
  if (/https?:\/\/|\bbearer\s+|\bsk-[\w-]+|(?:api[_-]?key|access[_-]?token|authorization)\s*[:=]/i.test(message)) return '视频生成失败';
  return message.trim().slice(0, 512);
}

export const protocols = { openai_video: {
  decodeRequest(ctx) {
    let input;
    if (ctx.body.kind === 'json') input = ctx.body.value;
    else if (ctx.body.kind === 'multipart') {
      input = {};
      for (const name of Object.keys(ctx.body.fields)) {
        const values = ctx.body.fields[name];
        if (values.length !== 1) throw new Error('Repeated field: ' + name);
        input[name] = values[0];
      }
    } else throw new Error('JSON or multipart required');
    if (!input || typeof input !== 'object' || Array.isArray(input)) throw new Error('Video object required');
    return { kind: 'submit', model: ctx.model, action: 'generate', requestBody: normalize(input) };
  },
  render(ctx, task) {
    const result = {};
    if (task.status === 'SUCCESS') {
      result.video_url = 'https://api.yingce.tv/v1/videos/' + encodeURIComponent(task.task_id) + '/content';
      // 影策优先读取 url。只返回剪映的成片直链，渠道票据和其他上游地址留在网关。
      const media = task.data && task.data.video_url;
      if (typeof media === 'string' &&
          /^https:\/\/v(?:5|26)-octo-download\.jianying\.com\/[^/?#\\\s]+\/[^/?#\\\s]+\/video\/[^?#\\\s]+\?[^#\\\s]+$/.test(media) &&
          !/[?&](?:key|api_key|token|access_token|authorization|ticket)=/i.test(media)) {
        result.url = media;
      }
    }
    if (task.status === 'FAILURE') result.error = { message: videoFailureMessage(task.data) };
    return result;
  },
} };

// The sd25 catalog may name this model either seedance-2.0-fast-s or the
// seedance-2.0-fast-seconds form, so match both and keep the field mapping
// and the 480p/720p pricing independent of which string is configured.
function isSd25(row) {
  return /^seedance-2\.0-fast-s(?:econds)?(?:$|[·:])/i.test(String(row.id));
}

function sd25Resolution(body) {
  if (typeof body.size === 'string' && /^\d+x\d+$/i.test(body.size)) {
    const pixels = Math.min(...body.size.toLowerCase().split('x').map(Number));
    return pixels <= 480 ? '480p' : '720p';
  }
  const resolution = typeof body.resolution === 'string' ? body.resolution.toLowerCase() : '';
  return resolution === '480p' || resolution === '720p' ? resolution : '';
}

function quote(ctx) {
  const row = JSON.parse(ctx.config.catalog).find(item => item.alias === ctx.model);
  if (!row) throw new Error('Unknown local video model');
  const body = Object.assign({}, ctx.requestBody, { model: String(row.id).split('·')[0] });
  if (body.mode === 'first_last_frame') delete body.mode;
  if (isSd25(row)) {
    if (body.seconds === undefined) body.seconds = 5;
    if (body.ratio !== undefined && body.aspect_ratio === undefined) body.aspect_ratio = body.ratio;
    delete body.ratio;
    if (body.generate_audio !== undefined && body.enable_audio === undefined) body.enable_audio = body.generate_audio;
    delete body.generate_audio;
    const fields = { images: 'reference_images', videos: 'reference_videos', audios: 'reference_audios' };
    for (const name of Object.keys(fields)) {
      if (body[name] === undefined) continue;
      body[fields[name]] = body[name];
      delete body[name];
    }
  }
  const labels = Object.keys(row.prices);
  let resolution = body.resolution;
  if (isSd25(row)) {
    resolution = sd25Resolution(body) || '720p';
    body.resolution = resolution;
    if (body.aspect_ratio === undefined) body.aspect_ratio = '16:9';
  }
  if (!isSd25(row) && labels.some(label => label.includes('·')) && resolution === '720p') resolution = '768p';
  if (!resolution && labels.length === 1 && labels[0] !== 'base') resolution = labels[0];
  if (resolution) body.resolution = resolution;
  if (!isSd25(row) && body.size && /^\d+x\d+$/i.test(body.size)) {
    const dimensions = String(body.size).toLowerCase().split('x').map(Number);
    const pixels = Math.min(dimensions[0], dimensions[1]);
    const inferred = pixels === 2160 ? '4k' : pixels + 'p';
    if (resolution && inferred !== resolution) throw new Error('size conflicts with resolution');
    if (!resolution) body.resolution = resolution = inferred;
  }
  let label = labels.includes('base') ? 'base' : resolution;
  if (labels.some(name => name.includes('·'))) {
    const hour = (Math.floor(utils.unixNow() / 3600) + 8) % 24;
    label = (hour < 8 ? 'off_peak' : 'peak') + '·' + resolution;
  }
  const price = row.prices[label];
  if (typeof price !== 'number' || !Number.isFinite(price) || price <= 0) throw new Error('Specify a supported resolution');
  if (row.unit === 'second' && !body.seconds && !isSd25(row)) throw new Error('seconds required for per-second billing');
  const sale = price * (row.unit === 'second' ? body.seconds : 1);
  if (!Number.isFinite(sale)) throw new Error('Invalid task price');
  return { body, sale };
}

export function extractUsage(ctx) {
  if (ctx.usagePurpose === 'billing_ratios') throw new Error('Configure task usage pricing');
  return { sale: quote(ctx).sale };
}

export function buildSubmitRequest(ctx) {
  const body = quote(ctx).body;
  const url = origin(ctx) + '/v1/videos';
  const headers = { Authorization: 'Bearer ' + ctx.apiKey };
  if ((ctx.files || []).length) {
    const parts = Object.keys(body).map(name => ({ name, value: typeof body[name] === 'object' ? JSON.stringify(body[name]) : String(body[name]) }));
    for (const file of ctx.files) {
      if (file.field !== 'input_reference') throw new Error('Unexpected video file field');
      parts.push({ name: file.field, fileRef: file.ref, filename: file.filename });
    }
    return { url, method: 'POST', headers, bodyType: 'multipart', parts };
  }
  headers['Content-Type'] = 'application/json';
  return { url, method: 'POST', headers, body };
}

export function parseSubmitResponse(ctx, response) {
  const id = response.body && (response.body.id || response.body.task_id);
  if (typeof id !== 'string' || !id.trim()) throw new Error('Missing video task ID');
  return { taskId: id, taskData: response.body };
}

export function buildQueryRequest(ctx) {
  return { method: 'GET', url: origin(ctx) + '/v1/videos/' + encodeURIComponent(ctx.taskId), headers: { Authorization: 'Bearer ' + ctx.apiKey } };
}

export function parseTaskResult(ctx, body) {
  const states = { queued: 'QUEUED', pending: 'QUEUED', processing: 'IN_PROGRESS', in_progress: 'IN_PROGRESS', completed: 'SUCCESS', succeeded: 'SUCCESS', failed: 'FAILURE', cancelled: 'FAILURE' };
  const status = states[body.status] || 'UNKNOWN';
  const result = { status };
  if (status === 'FAILURE') result.reason = videoFailureMessage(body);
  if (Number.isFinite(Number(body.progress))) result.progress = Math.min(100, Math.max(0, Number(body.progress))) + '%';
  return result;
}

export function listArtifacts(task) {
  return task.status === 'SUCCESS' ? [{ key: 'video', type: 'video' }] : [];
}

export function buildContentRequest(ctx) {
  if (ctx.artifactKey !== 'video') throw new Error('artifact_not_found');
  const base = origin(ctx);
  const url = ctx.data && (ctx.data.video_url || ctx.data.download_url);
  // 宇熙的 ticket 已授权下载，307 目标仅签发 GET。客户端 HEAD 由网关只返回响应头。
  if (base === 'https://yuxibox.xyz' && typeof url === 'string' && url.startsWith(base + '/video/') && /[?&]ticket=[^&#]+/.test(url)) {
    return { url, method: 'GET', credentialless: true };
  }
  if (typeof url === 'string' && url.startsWith('https://') && !url.startsWith(base + '/')) {
    return { url, method: ctx.clientRequest.method, credentialless: true };
  }
  const local = typeof url === 'string' && url.startsWith(base + '/') ? url : base + '/v1/videos/' + encodeURIComponent(ctx.upstreamTaskId) + '/content';
  return { url: local, method: ctx.clientRequest.method, headers: { Authorization: 'Bearer ' + ctx.apiKey } };
}
