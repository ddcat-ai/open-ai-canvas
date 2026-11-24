import fs from 'node:fs';
import path from 'node:path';
const strip=s=>String(s||'').replace(/<br\s*\/?\s*>/g,' ').replace(/<[^>]+>/g,'').replace(/&lt;/g,'<').replace(/&gt;/g,'>').replace(/&amp;/g,'&').replace(/\s+/g,' ').trim();
const obj=(properties,required=[])=>({type:'object',properties,...(required.length?{required}:{}),additionalProperties:false});
const arr=items=>({type:'array',items});
const str={type:'string'};
const bool={type:'boolean'};
const enumeration=(...values)=>({type:'string',enum:values});
export const cloneSamplePattern = '^data:audio/(wav|mpeg|mp3);base64,(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{4}|[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)';
function props(children) {
  const properties={},required=[];
  for(const c of children) {
    properties[c.name]=convert(c);
    if(c.required)required.push(c.name);
  }
  return obj(properties,required);
}
function convert(field) {
  let type=field.type==='long'?'number':field.type;
  const children=field.children||[];
  const variants=children.filter(c=>c.isBold===false);
  const fields=children.filter(c=>c.isBold!==false);
  let result={type};
  if(variants.length) {
    const choices=variants.map(c=>{
      let branch=convert(c);
      if(fields.length&&branch.type==='object') {
        const more=props(fields);
        branch={...branch,properties:{...branch.properties,...more.properties},required:[...new Set([...(branch.required||[]),...(more.required||[])])]};
      }
      return branch;
    });
    result=type==='array'?arr({anyOf:choices}):{anyOf:choices};
  } else if(type==='array') result=arr(children.length?props(children):{});
  else if(type==='object')result=children.length?props(children):{type:'object'};
  if(field.description)result.description=strip(field.description);
  const d=String(field.description||'');
  if(!children.length&&typeof type==='string'&&type==='string') {
    const start=d.search(/可选值[：:]|仅为/);
    if(start>=0) {
      const codes=[...d.slice(start).matchAll(/<code[^>]*>(.*?)<\/code>/g)].map(m=>strip(m[1]));
      if(codes.length)result.enum=[...new Set(codes)];
    }
  }
  if(field.name==='type'&&!result.enum) {
    const match=d.match(/(?:仅支持|仅为|仅为|为)\s*<code[^>]*>([^<]+)<\/code>/);
    if(match)result.enum=[strip(match[1])];
  }
  if(field.defaultValue!==undefined) {
    try {result.default=JSON.parse(field.defaultValue);} catch {result.default=field.defaultValue;}
  }
  if(field.name==='temperature'){result.minimum=0;result.maximum=1.5;}
  if(field.name==='top_p'){result.minimum=.01;result.maximum=1;}
  if(['max_tokens','max_completion_tokens','max_output_tokens'].includes(field.name)){result.minimum=1;result.maximum=131072;}
  if(['frequency_penalty','presence_penalty'].includes(field.name)){result.minimum=-2;result.maximum=2;}
  if(field.name==='fps'){result.minimum=.1;result.maximum=10;}
  if(['max_keyword','limit'].includes(field.name)){result.minimum=1;result.maximum=50;}
  return result;
}
const text=(name)=>({name,type:'string',required:true});
const audioInput=obj({type:{const:'input_audio'},input_audio:obj({data:{type:'string',minLength:1,maxLength:10000000},format:enumeration('wav','mp3')},['data'])},['type','input_audio']);
export function makeSchema(dir,routes) {
  const definitions={};
  for(const kind of ['chat','responses','anthropic']) {
    const official=JSON.parse(fs.readFileSync(path.join(dir,'docs',`official-${kind}.json`),'utf8'));
    definitions[kind]=props(official[0]);
    definitions[kind].required=['model',kind==='responses'?'input':'messages'];
    // The thinking guide requires this round-trip field despite its omission from the API table.
    if(kind==='chat') {
      for(const variant of definitions.chat.properties.messages.items.anyOf||[]) {
        if(variant.properties?.role?.enum?.includes('assistant')) variant.properties.reasoning_content={type:['string','null'],description:'完整回传工具调用历史的 reasoning_content；深度思考指南明确要求。'};
      }
    }
  }
  definitions.asr=obj({model:{const:'mimo-v2.5-asr'},messages:{type:'array',minItems:1,maxItems:1,items:obj({role:{const:'user'},content:{type:'array',minItems:1,maxItems:1,items:audioInput}},['role','content'])},asr_options:obj({language:enumeration('auto','zh','en')}),stream:bool},['model','messages']);
  definitions.tts=obj({model:enumeration('mimo-v2.5-tts','mimo-v2.5-tts-voiceclone','mimo-v2.5-tts-voicedesign'),messages:{type:'array',minItems:1,items:obj({role:enumeration('user','assistant'),content:{type:'string',pattern:'\\S'}},['role','content'])},audio:obj({format:enumeration('wav','mp3','pcm','pcm16'),voice:{type:'string',minLength:1,maxLength:10000023},optimize_text_preview:bool}),stream:{const:false}},['model','messages']);
  definitions.tts.allOf=[
    {if:{required:['model'],properties:{model:{const:'mimo-v2.5-tts'}}},then:{properties:{audio:{properties:{voice:enumeration('mimo_default','冰糖','茉莉','苏打','白桦','Mia','Chloe','Milo','Dean')},not:{required:['optimize_text_preview']}}}}},
    {if:{required:['model'],properties:{model:{const:'mimo-v2.5-tts-voiceclone'}}},then:{required:['audio'],properties:{audio:{required:['voice'],properties:{voice:{pattern:cloneSamplePattern+'(?![\\s\\S])'}},not:{required:['optimize_text_preview']}}}}},
    {if:{required:['model'],properties:{model:{const:'mimo-v2.5-tts-voicedesign'}}},then:{properties:{audio:{not:{required:['voice']}}}}},
  ];
  definitions.asr.properties.messages.items.properties.content.items.properties.input_audio.allOf=[{if:{properties:{data:{not:{pattern:'^data:'}}}},then:{required:['format']}}];
  const assistant={type:'object',properties:{role:{const:'assistant'},content:{type:'string',minLength:1}},required:['role','content']};
  const user={type:'object',properties:{role:{const:'user'},content:{type:'string',minLength:1}},required:['role','content']};
  definitions.tts.allOf.push({if:{required:['model'],properties:{model:{const:'mimo-v2.5-tts-voicedesign'}}},then:{properties:{messages:{contains:user}}}});
  definitions.tts.allOf.push({if:{required:['model','audio'],properties:{model:{const:'mimo-v2.5-tts-voicedesign'},audio:{required:['optimize_text_preview'],properties:{optimize_text_preview:{const:true}}}}},else:{properties:{messages:{contains:assistant}}}});
  const schema={$schema:'http://json-schema.org/draft-07/schema#',title:'Xiaomi MiMo route-native options',description:'选择 providerId 与其同名 namespace 对象；此 schema 描述官方原生 body，model在宿主统一请求必填，namespace中可省略。SDK不自动执行JSON Schema。',type:'object',properties:{providerId:enumeration(...routes.map(r=>r.id)),options:{type:'object'}},required:['providerId','options'],additionalProperties:false,definitions,allOf:routes.map(r=>({if:{properties:{providerId:{const:r.id}}},then:{properties:{options:{$ref:`#/definitions/${r.id.replace('xiaomi-mimo-','')}`}}}}))};
  // Runtime model lives in request.model; namespace can optionally repeat it.
  for(const d of Object.values(definitions))d.required=d.required.filter(k=>k!=='model');
  return schema;
}
function flatten(fields,prefix='') {
  const rows=[];
  for(const f of fields) {
    const name=prefix?prefix+'.'+f.name:f.name;
    rows.push(`| \`${name}\` | ${Array.isArray(f.type)?f.type.join(' / '):f.type} | ${f.required?'是':'否'} | ${f.defaultValue===undefined?'—':strip(f.defaultValue)} | ${strip(f.description).replace(/\|/g,'\\|')} |`);
    if(f.children)rows.push(...flatten(f.children,name));
  }
  return rows;
}
export function makeDocs(dir,routes) {
  const preface=`# Xiaomi MiMo 完整接口合同

本包依据小米官方文档实现，仅包含七个现行模型。默认 Base URL 为 \`https://api.xiaomimimo.com\`，请求均为 JSON POST。认证使用官方支持的 \`Authorization: Bearer <API_KEY>\`；官方也支持 \`api-key\`，本包选 Bearer。

| Provider ID / providerOptions namespace / frontend selected ID | 路径 | 模型 |
| --- | --- | --- |
${routes.map(r=>`| \`${r.id}\` | \`${r.path}\` | ${r.models.map(m=>'\`'+m+'\`').join(', ')} |`).join('\n')}

三个文本模型上下文均为 1M，输出上限均为 131072 token（包含思考）。不列出已退役的 V2.5 文本模型。实际上下文预算同时受宿主模型配置和媒体 token 开销约束，插件不截断历史。

## 配置字段\n\n\`apiKey\`：必填secret，小米官方API Key；由宿主渠道配置提供，不写入请求正文或URL。\n\n## 调用方式、冲突与校验边界

统一请求的 \`model\` 必填；\`prompt/messages/instructions/images/videos/audios\` 可由插件转换。需要完整工具历史、思考内容、命名空间或多智能体输入时，直接填写 \`providerOptions[providerId]\` 原生 body 字段；可省略 model，其余原生字段、false、0、nullable 值和嵌套对象原样保留。原生 messages/input 与统一 prompt/messages/media 不可混用；两者同时存在且不同会在 BuildCreate 报错。原生 model 与统一 model 不同时报错。

统一 \`extra.max_tokens\` 转换到 Chat \`max_completion_tokens\`、Responses \`max_output_tokens\`、Anthropic \`max_tokens\`；同名 extra 字段亦支持。多个非空来源不同即报错。Chat/Responses 的原生 \`max_tokens\` 不在官方字段内，会明确拒绝。不要用 \`extra_body\` 包装，namespace 本身就是原生 body。

文本的统一 extra.temperature/top_p/stream/tools/tool_choice/thinking/reasoning/response_format 按各路由官方同名字段映射，与原生字段同时存在且不同时报错；该路由不支持的字段明确拒绝。Anthropic tool_choice须原生对象，Responses结构化输出使用原生text.format，不能传Chat response_format。完整原生字段以namespace为准。参数是否成功传递以真实BuildCreate与宿主HTTP集成回归为依据。

已知错误协议字段、枚举/数值边界、模型选择、输入冲突与 TTS 模型专属字段由 manifest validations 在 BuildCreate 执行。当前 SDK 无对象键枚举和 JSON Schema 执行入口，未知字段会保留交由官方上游校验；调用方可先用随包 options.schema.json 拒绝未知字段和错误类型。DSL 数值比较不等同类型校验，不能宣称全部未知字段或错误类型都在本地拒绝。

Agent 使用 \`chatCompletion\` / \`responses\` / \`claude\` 原生 body，覆盖 model 为统一 c.Model。BuildAgent 当前不运行 manifest validations；原生完整 body 透传，模型/字段/类型由调用方 schema 与官方上游校验。它不经过统一文本消息转换。宿主主调用路径runTextTask按声明路径识别已知TextWire，使用已有Chat/Responses/Anthropic解析器，完整解析多块文字、思考与function工具返回。通用SDK直接调用ParseAgent时，Manifest AgentResponse仅支持固定索引路径，不支持通配符或表达式，不应假装其能完整解析复杂返回；已知TextWire主路径不依赖这些通配符映射。Responses通用ParseCreate使用嵌套map保留全部message.content与reasoning文本块；新宿主通用SDK递归展平返回数组，旧宿主仍可导入全部独立包并经主路径使用七模型，直接通用ParseCreate的多块归一受旧SDK限制。完整原始响应不会因此改写。Responses custom/namespace/multi-agent等完整字段可传输，宿主是否能执行或保存其返回类型需独立集成。不要将传输能力解释为宿主执行全部 Responses 工具类型的能力。

## 思考、工具与结构化输出

Chat/Anthropic: \`thinking:{type:'enabled'|'disabled'}\`，默认开启。Responses: \`reasoning.effort\` = none|minimal|low|medium|high|xhigh|max|ultra；none 关闭，其余全部开启且目前强度等效，minimal 映射 low，xhigh/max/ultra 映射 high。文档默认 enabled 表示默认行为，不是合法 effort 枚举。

开启思考时 temperature/top_p 实际强制 1.0/0.95。本包对与这两个值冲突的显式配置在 BuildCreate 报错，避免静默失效；关闭思考可自定义 temperature [0,1.5]、top_p [0.01,1]。旧宿主Anthropic主调用路径会无条件删除采样参数；如需该路由关闭思考后精确采样，需更新包含MiMo三个精确模型采样修复的主程序。Chat/Responses无此旧宿主限制。tool_choice 仅 auto（Anthropic 为对象 type:auto，可带 disable_parallel_tool_use:false/true）；非 auto 官方会移除，本包在 BuildCreate 拒绝。

Chat response_format、Responses text.format 仅支持 text/json_object；没有已文档化 json_schema 合同。JSON 模式仍需在提示词要求生成 JSON。Chat 支持 function 和 web_search，web_search 使用前需开通官方联网服务插件，force_search 默认 false、max_keyword 与 limit 默认5，范围1..50。Responses 支持 function/custom/namespace；Anthropic tools 使用 name/description/type:custom/input_schema。具体字段与完整嵌套分支见下表。

思考工具多轮必须回传完整 Chat reasoning_content / Anthropic thinking blocks / Responses reasoning items；不要从历史里删除。SDK 统一 Message 仅有 role/content，完整工具历史必须使用 namespace 原生 messages/input 或 Agent 原生 body。

## 多模态

三文本模型支持图片、音频、视频。URL 单文件上限：图50MB、音100MB、视频300MB；Base64编码字符串均≤50MB。MB十进制/二进制未被官方明确，本包使用十进制保守门禁（完整DataURI前缀也计入）。图片 JPEG/PNG/GIF/WebP/BMP；音频 MP3/WAV/FLAC/M4A/OGG；视频 MP4/MOV/AVI/WMV。数量和时长由上下文预算限制，无固定数量/时长承诺。URL须公网可访问，插件不伪造上传接口。

Chat 图片 image_url.url、音频 input_audio.data、视频 video_url.url；视频 fps [0.1,10] 默认2、media_resolution default|max。Responses 图片 input_image.image_url、音频 input_audio.audio_url、视频 input_video.video_url 都是字符串，视频参数在块顶层。Anthropic image/audio/video 的 source 使用 base64(media_type,data) 或 url(url)，视频参数位于 source。原生嵌套属性不会被 canonical 转换覆盖。完整视频携带原音轨，是否能理解声音取决于具体模型服务。宿主媒体准入在任务预算、归属和传输校验后才发送请求。

## ASR

ASR没有官方输出token控制字段。宿主为文本任务自动注入的canonical extra.max_tokens/max_output_tokens/max_completion_tokens仅为内部预算，本包不拒绝，也绝不向MiMo下发；providerOptions原生同名字段仍明确拒绝。这不表示ASR支持设置输出token上限。

mimo-v2.5-asr 同样使用 /v1/chat/completions；不是 /audio/transcriptions 或 multipart。只支持一条 user 消息、一个 input_audio 块，WAV/MP3 的 Data URL 或纯 Base64。纯 Base64 必须 format:wav|mp3；Data URL 的 MIME 必须 audio/wav、audio/mpeg、audio/mp3，与 format 同时出现时必须匹配。编码后≤10MB（保守包含前缀），不能传公网 URL。asr_options.language = auto 默认|zh|en。stream boolean 默认 false；ASR 使用宿主 Chat 文本 SSE 解析，不产生音频输出。

| 字段 | 类型/条件 | 说明 |
| --- | --- | --- |
| model | string 必填 | mimo-v2.5-asr |
| messages | array 必填 | 仅一条 role:user |
| messages[].content | array 必填 | 仅一个 type:input_audio |
| messages[].content[].input_audio.data | string 必填 | Data URL / Base64，≤10MB |
| messages[].content[].input_audio.format | wav / mp3 | 纯Base64必填，需与MIME匹配 |
| asr_options.language | auto / zh / en | 默认auto |
| stream | boolean | 默认false |

返回 choices[].message.content 为识别文本；SSE 为 choices[].delta.content。保留整个 usage（含音频 token 与 seconds），ASR 官方按输入时长计费，不能把 token 限流当作 token 计费合同。

## TTS 三模型

统一 prompt 转为 assistant.content（实际朗读文本），extra.audioInstructions 优先于统一 instructions，作为 user.content（风格或音色描述）。extra.audioVoice/audioFormat 对应 audio.voice/format，和原生同字段冲突会拒绝。原生 messages 可搭配克隆参考音频，和不同的统一 prompt 或指令不能混用。宿主 extra.audioSpeed 空串、数值 1 或字符串 1 为中性默认，向上游省略。速度、方言、情绪由 user 自然语言或 assistant 文本标签控制。

| 原生字段 | 类型/默认 | 模型限制 |
| --- | --- | --- |
| model | string 必填 | mimo-v2.5-tts / -voiceclone / -voicedesign |
| messages[].role | user / assistant | user为风格或描述；assistant为朗读文本 |
| messages[].content | string 必填 | 不能传OpenAI speech input字段 |
| audio.format | wav默认 / mp3 / pcm / pcm16 | pcm等同pcm16；流式默认pcm |
| audio.voice | string | tts可省，枚举见下；clone必填样本；design禁止 |
| audio.optimize_text_preview | boolean 默认false | 仅design支持；true可省assistant文本 |
| stream | boolean 默认false | 官方支持SSE，当前宿主包明确拒绝true，见限制 |

预置模型 voice 枚举 mimo_default、冰糖、茉莉、苏打、白桦、Mia、Chloe、Milo、Dean。mimo_default 在中国集群默认冰糖，其他集群默认 Mia。仅预置模型支持唱歌，在朗读文本开头添加 (唱歌)、(sing) 或 (singing)。宿主的 OpenAI 预置音色值视为旧默认值，预置模型在无显式音色时使用 mimo_default；原生 audio.voice 必须使用当前模型支持的值。voiceclone 须传一份带 Data URL 前缀的 WAV/MP3 样本，支持原生 audio.voice、extra.audioVoice 或单个统一 audios/inputs 音频；有 URL 和 Data URL 时优先使用 Data URL。原生和统一来源存在差异时拒绝。Base64 内容上限为 10 MB，支持 audio/wav、audio/mpeg、audio/mp3。voicedesign 必须有 user 描述；optimize_text_preview=true 时会润色或自动生成实际播报文本。

非流 JSON 的 choices[].message.audio.data 是纯Base64，audio.id是音频ID；expires_at/transcript目前null，没有output_id。插件把完整音频包装 data:<MIME>;base64,...，wav=>audio/wav、mp3=>audio/mpeg、pcm/pcm16=>audio/pcm。PCM为无容器头的原始24kHz PCM16LE单声道，当前宿主未封WAV，浏览器未保证可播放；可选择wav/mp3。设计优化文本映射 final_text_preview，保留完整usage。

### 官方SSE与当前宿主限制

官方 stream=true 返回 choices[].delta.audio.data；应对每个独立Base64块解码再拼接字节，跳过空choices/nullaudio/纯usage。普通tts支持实时低延迟；clone/design目前推理结束后一次兼容SSE。指南推荐流式pcm16；clone个别示例wav与其PCM解码注释矛盾，不能承诺流式wav容器。

现有 SDK streamedJsonAudio 仅处理 Doubao data/audio/audio.data 路径，无法重组此SSE音频。本包仅运行非流 TTS，BuildCreate 对 stream:true 精准报错，不宣称已支持TTS流式。原生官方参数和下列参考示例仍完整保留，供未来宿主支持后使用：

\`\`\`json
{"model":"mimo-v2.5-tts","messages":[{"role":"assistant","content":"你好。"}],"audio":{"voice":"mimo_default","format":"pcm16"},"stream":true}
\`\`\`

## 官方限流与错误

限流按同账号同模型全部API Key汇总，RPM/TPM随官方套餐或活动变化；以 https://mimo.mi.com/docs/zh-CN/api/guidance/rate-limit 为准。ASR表列RPM100/TPM10K，三个TTS各RPM100/TPM10M。上游429需等待窗口，不自动重发收费任务；本包不触发任何联网模型调用。错误读取 error.code/error.type/error.message，保留官方原始usage，插件不伪造账单字段。

## 完整文本字段、返回与SSE清单

以下表从官方页面Schema全部隐藏分支原样展开。路径中带空格的大写名称是文档union分支名，不是JSON字段。必填标记是其所在分支的局部要求。请求以同名namespace原生映射；响应和SSE字段供调用方识别，宿主只归一文字/思考/function工具/音频/usage等已有能力。\`docs/official-*.json\`保存全部原始结构以供核对。
`;
  let doc=preface;
  for(const kind of ['chat','responses','anthropic']) {
    const lists=JSON.parse(fs.readFileSync(path.join(dir,'docs',`official-${kind}.json`),'utf8'));
    doc+=`\n### ${kind}\n\n`;
    for(let i=0;i<lists.length;i++)doc+=`\n${['请求','非流返回','SSE返回'][i]||'返回分支 '+i}\n\n| 字段/文档分支 | 类型 | 必填 | 默认 | 官方说明 |\n| --- | --- | --- | --- | --- |\n${flatten(lists[i]).join('\n')}\n`;
  }
  doc+=`\n## 官方来源\n\n`+[
    'https://mimo.mi.com/docs/zh-CN/api/guidance/rate-limit','https://mimo.mi.com/docs/zh-CN/api/guidance/model-hyperparameters','https://mimo.mi.com/docs/zh-CN/api/chat/openai-api-post','https://mimo.mi.com/docs/zh-CN/api/chat/responses-post','https://mimo.mi.com/docs/zh-CN/api/chat/anthropic-api-post','https://mimo.mi.com/docs/zh-CN/api/audio/Speech-Recognition-post','https://mimo.mi.com/docs/zh-CN/api/audio/tts-post','https://mimo.mi.com/docs/zh-CN/quick-start/usage-guide/audio/speech-synthesis-v2.5','https://mimo.mi.com/docs/zh-CN/quick-start/usage-guide/multimodal-understanding/image-understanding','https://mimo.mi.com/docs/zh-CN/quick-start/usage-guide/multimodal-understanding/audio-understanding','https://mimo.mi.com/docs/zh-CN/quick-start/usage-guide/multimodal-understanding/video-understanding','https://mimo.mi.com/docs/zh-CN/quick-start/usage-guide/deep-thinking'
  ].map(u=>`- [${u.split('/').at(-1)}](${u})`).join('\n')+'\n';
  const readme=`# Xiaomi MiMo 全模型协议插件\n\n七个现行模型、五个独立Provider，覆盖Chat、Responses、Anthropic、ASR和TTS/音色克隆/音色设计。使用官方 https://api.xiaomimimo.com 与Bearer鉴权，不调用虚构音频端点。\n\n- 完整字段、嵌套union、返回、SSE与宿主限制：[接口合同](docs/interface.md)。\n- 调用方JSON Schema：[options.schema.json](docs/options.schema.json)。\n- 七模型示例与反例：[examples.json](docs/examples.json)，运行 \`bun validate.mjs\` 验证。\n- 运行 \`powershell -ExecutionPolicy Bypass -File ./package.ps1 -TTSOnly\` 重建 TTS 1.0.1、组合包和交付 ZIP，保留其余独立包。省略 \`-TTSOnly\` 则重建全部同级包。安装包只执行manifest DSL。\n- 运行 \`powershell -ExecutionPolicy Bypass -File ./verify-package.ps1\`，通过Go临时overlay调用真实ParsePluginPackage和LoadInstalledProviders，不修改backend源码。\n\n交付使用同级 xiaomi-mimo-all-models.zip：先解压，再逐个导入五个独立.yingce-plugin，外层ZIP不能直接导入。每个独立包根ID等于其Provider ID，完整docs/schema共享；不要同时安装组合包和单包，以免Provider ID重复。组合包在源码目录combined/xiaomi-mimo.yingce-plugin中保留供开发使用，避免被顶层官方包扫描发现；旧宿主注册表按缩进后长度检查时可能无法安装组合包。\n\nnamespace/provider ID/frontend selected ID保持一致。完整native body可透传；统一输入冲突与已知不支持字段在BuildCreate拒绝，Agent原生字段由调用方与上游校验。TTS当前只运行非流JSON音频，stream:true明确失败；PCM原始字节可保存但不承诺浏览器直接播放。没有使用真实Key、请求收费模型或安装生产。\n`;
  return {doc,readme};
}
