import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { cloneSamplePattern, makeSchema, makeDocs } from './schema.mjs';

// This is a build-time generator. The installed package runs only manifest DSL.
const dir = path.dirname(fileURLToPath(import.meta.url));
const R = p => ({ $ref: p });
const op = (name, ...args) => ({ [name]: args });
const eq = (a,b) => op('$eq',a,b);
const ne = (a,b) => op('$ne',a,b);
const and = (...v) => op('$and',...v);
const or = (...v) => op('$or',...v);
const not = v => ({ $not:v });
const iff = (condition,then,otherwise=null) => ({ $if:{condition,then,else:otherwise} });
const present = v => ne(v,null);
const pick = (...values) => {
  const candidates=values.filter(v=>v!==null);
  if(!candidates.length)return null;
  let result=candidates.pop();
  while(candidates.length){const value=candidates.pop();result=iff(present(value),value,result);}
  return result;
};
const merge = (...v) => ({ $merge:v });
const map = (from,as,value) => ({ $map:{from,as,in:value} });
const filter = (from,as,where) => ({ $filter:{from,as,where} });
const len = v => ({ $len:v });
const empty = v => eq(len(v),0);
const all = (from,as,condition) => empty(filter(from,as,not(condition)));
const inside = (v,values) => op('$in',v,values);
const optional = (v,condition) => or(eq(v,null),condition);
const nonempty = value => ({$omitEmpty:value});
const audioOption = key => nonempty(R(`request.extra.${key}`));
const anyMatch = (value, pattern) => op('$gt',{$countMatches:[value,pattern]},0);
const canonicalAudios = filter(R('request.inputs'),'media',eq(R('media.kind'),'audio'));
const audioSample = map(canonicalAudios,'sample',pick(nonempty(R('sample.dataUrl')),nonempty(R('sample.value'))));
const TTS_ID = 'xiaomi-mimo-tts';
const TTS_VERSION = '1.0.1';
const textModels = ['mimo-v2.6-flash','mimo-v2.6-pro','mimo-v2.6-pro-ultraspeed'];
const ttsModels = ['mimo-v2.5-tts','mimo-v2.5-tts-voiceclone','mimo-v2.5-tts-voicedesign'];
const voices = ['mimo_default','冰糖','茉莉','苏打','白桦','Mia','Chloe','Milo','Dean'];
// 宿主默认音色来自 OpenAI 列表（默认 alloy）；预置模型不认识这些值，统一归一为官方默认音色，
// 避免把平台默认值当成用户选择的非法枚举直接拒绝。voiceclone/voicedesign 不走这里的兜底。
const platformSpeechVoices = ['alloy','ash','ballad','coral','echo','fable','nova','onyx','sage','shimmer','verse','marin','cedar','auto','default'];
const scopes = ['admin.system-channel','user.custom-channel','canvas','creation','agent'];
const routeDefs = [
  {id:'xiaomi-mimo-chat',label:'MiMo Chat',path:'/v1/chat/completions',agentKey:'chatCompletion',models:textModels,fields:['model','messages','frequency_penalty','max_completion_tokens','presence_penalty','response_format','stop','stream','thinking','temperature','tool_choice','tools','top_p']},
  {id:'xiaomi-mimo-responses',label:'MiMo Responses',path:'/v1/responses',agentKey:'responses',models:textModels,fields:['model','input','instructions','max_output_tokens','stream','reasoning','temperature','text','tool_choice','tools','top_p']},
  {id:'xiaomi-mimo-anthropic',label:'MiMo Anthropic',path:'/anthropic/v1/messages',agentKey:'claude',models:textModels,fields:['model','messages','max_tokens','stop_sequences','stream','system','temperature','thinking','tool_choice','tools','top_p']},
  {id:'xiaomi-mimo-asr',label:'MiMo ASR',path:'/v1/chat/completions',models:['mimo-v2.5-asr'],fields:['model','messages','asr_options','stream']},
  {id:'xiaomi-mimo-tts',label:'MiMo TTS / Voice Clone / Voice Design',path:'/v1/chat/completions',models:ttsModels,fields:['model','messages','audio','stream']},
];
const mime = {image:['image/jpeg','image/png','image/webp','image/gif','image/bmp'],video:['video/mp4','video/quicktime','video/x-msvideo','video/x-ms-wmv'],audio:['audio/wav','audio/mpeg','audio/mp4','audio/ogg','audio/flac']};
function mediaCaps(asr=false) {
  if(asr) return {audio:{transports:['data-uri'],mimeTypes:['audio/wav','audio/mpeg','audio/mp3'],maxCount:1,maxEncodedBytes:10*1000*1000}};
  return Object.fromEntries(Object.entries(mime).map(([kind,mimeTypes])=>[kind,{transports:['url','data-uri'],mimeTypes,maxBytes:({image:50,video:300,audio:100})[kind]*1000*1000,maxEncodedBytes:50*1000*1000,...(kind==='video'?{includesAudio:true}:{})}]));
}
function unknownValidation(value,fields,location) {
  // Current SDK has no object-key operator. Preserve official nullable values;
  // schema validates unknown keys for callers, while native upstream validates them.
  return null;
}
function canonicalMessages(route) {
  const responses=route.id==='xiaomi-mimo-responses',anthropic=route.id==='xiaomi-mimo-anthropic';
  const cases=[];
  for(const kind of ['image','audio','video']) {
    const value=pick(R(`part.${kind}_url.url`),R(`part.${kind}_url`));
    let converted;
    if(anthropic) {
      const inline=eq({$first:{$split:[value,':']}},'data');
      converted={type:kind,source:merge(iff(inline,{type:'base64',media_type:{$dataMime:value},data:{$dataPayload:value}},{type:'url',url:value}),kind==='video'?{fps:R('part.fps'),media_resolution:R('part.media_resolution')}:{})};
    } else if(responses) {
      converted={type:`input_${kind}`,[kind+'_url']:value,...(kind==='video'?{fps:R('part.fps'),media_resolution:R('part.media_resolution')}:{})};
    } else if(kind==='audio') converted={type:'input_audio',input_audio:{data:value}};
    else converted=R('part');
    cases.push({when:eq(R('part.type'),kind+'_url'),then:converted});
  }
  if(responses)cases.push({when:eq(R('part.type'),'text'),then:{type:'input_text',text:R('part.text')}});
  const messages=anthropic?iff(ne(R('request.instructions'),''),filter(R('request.messages'),'m',ne(R('m.role'),'system')),R('request.messages')):R('request.messages');
  return map(messages,'message',merge(R('message'),{content:iff(present(R('message.content.0.type')),map(R('message.content'),'part',{$switch:{cases,default:R('part')}}),R('message.content'))}));
}
function buildProvider(route) {
  const ns = `request.providerOptions.${route.id}`;
  const n = key => R(`${ns}.${key}`);
  const agent = route.agentKey ? R(`request.extra.agent.${route.agentKey}`) : null;
  // Current host does not execute validations for BuildAgent; avoid duplicating
  // dead Agent checks in persisted manifests. Native Agent remains a direct body.
  const a = key => null;
  const v = key => pick(n(key),R(`request.extra.${key}`));
  const validations = [];
  const check=(assert,message)=>validations.push({assert,message});
  const allKnown=[...new Set(routeDefs.flatMap(r=>r.fields).concat(['max_tokens','speed','voice','response_format','language','input_audio','reasoning_effort','stream_options','parallel_tool_calls','background','previous_response_id','context_management','extra_body']))];
  for(const field of allKnown.filter(f=>!route.fields.includes(f))) check(and(eq(n(field),null),eq(a(field),null)),`${route.id}: ${field} is not supported by this official route.`);
  if(route.id==='xiaomi-mimo-tts') check(or(eq(audioOption('audioSpeed'),null),eq(audioOption('audioSpeed'),1),eq(audioOption('audioSpeed'),'1')),'MiMo TTS only accepts the host neutral audioSpeed=1 default; numeric speed is not sent upstream, use user style instructions.');
  check(inside(R('request.model'),route.models),`${route.id}: model must be one of ${route.models.join(', ')}.`);
  validations.push(unknownValidation(R(ns),[...route.fields,'max_tokens'],`providerOptions.${route.id}`));
  if(route.agentKey) validations.push(unknownValidation(agent,route.fields,`agent.${route.agentKey}`));
  check(optional(v('model'),eq(v('model'),R('request.model'))),`${route.id}: native model conflicts with canonical model.`);
  const canonical = canonicalMessages(route);
  if (route.id !== TTS_ID) {
    const hasCanonical = or(ne(R('request.prompt'),''),op('$gt',len(R('request.messages')),0),op('$gt',len(R('request.inputs')),0));
    const nativeInput = v(route.id==='xiaomi-mimo-responses'?'input':'messages');
    check(or(not(present(nativeInput)),not(hasCanonical),eq(nativeInput,canonical)),`${route.id}: native messages/input conflicts with canonical prompt/messages/media; choose one input source.`);
  }
  const body = {};
  body.model=R('request.model');
  if(route.models!==textModels) {
    for(const field of allKnown.filter(f=>!route.fields.includes(f)&&!(route.id==='xiaomi-mimo-asr'&&['max_tokens','max_output_tokens','max_completion_tokens'].includes(f)))) check(eq(R(`request.extra.${field}`),null),`${route.id}: canonical extra.${field} is not supported by this route.`);
    check(or(eq(n('stream'),null),eq(R('request.extra.stream'),null),eq(n('stream'),R('request.extra.stream'))),`${route.id}: native stream conflicts with canonical extra.stream.`);
    body.stream=pick(n('stream'),R('request.extra.stream'));
  }
  if (route.id === TTS_ID) {
    configureTTSRequest(body,n,check);
  } else if(route.id==='xiaomi-mimo-asr') {
    body.messages=pick(n('messages'),canonical);
  } else if(route.id==='xiaomi-mimo-responses') {
    body.input=pick(n('input'),canonical);
    body.instructions=pick(n('instructions'),iff(ne(R('request.instructions'),''),R('request.instructions')));
  } else {
    body.messages=pick(n('messages'),canonical);
    if(route.id==='xiaomi-mimo-anthropic') body.system=pick(n('system'),iff(ne(R('request.instructions'),''),R('request.instructions')));
  }
  const maxKey = route.id==='xiaomi-mimo-chat'?'max_completion_tokens':route.id==='xiaomi-mimo-responses'?'max_output_tokens':'max_tokens';
  if(route.models===textModels) {
    for(const field of allKnown.filter(f=>!route.fields.includes(f)&&f!=='max_tokens'&&!(route.id==='xiaomi-mimo-chat'&&f==='max_output_tokens')))check(eq(R(`request.extra.${field}`),null),`${route.id}: canonical extra.${field} is not supported by this route.`);
    for(const field of route.fields.filter(f=>!['model','messages','input','system','instructions','max_tokens','max_completion_tokens','max_output_tokens'].includes(f)).concat(['thinking','reasoning','response_format'].filter(f=>!route.fields.includes(f)))) {
      const extra=R(`request.extra.${field}`);
      if(!route.fields.includes(field)) {check(eq(extra,null),`${route.id}: canonical extra.${field} is not supported on this route.`);continue;}
      check(or(eq(n(field),null),eq(extra,null),eq(n(field),extra)),`${route.id}: native ${field} conflicts with canonical extra.${field}.`);
      body[field]=pick(n(field),extra);
    }
    for(const [field,canonical] of [['system','instructions'],['instructions','instructions']])if(route.fields.includes(field))check(or(eq(n(field),null),eq(R(`request.${canonical}`),''),eq(n(field),R(`request.${canonical}`))),`${route.id}: native ${field} conflicts with canonical instructions.`);
    const aliases=[n(maxKey),R(`request.extra.${maxKey}`),...(maxKey==='max_tokens'?[]:[R('request.extra.max_tokens')]),...(route.id==='xiaomi-mimo-chat'?[R('request.extra.max_output_tokens')]:[])];
    body[maxKey]=pick(...aliases);
    for(let i=0;i<aliases.length;i++) for(let j=i+1;j<aliases.length;j++)
      check(or(not(present(aliases[i])),not(present(aliases[j])),eq(aliases[i],aliases[j])),`${route.id}: conflicting ${maxKey}/max_tokens limits.`);
    const limit=pick(...aliases,a(maxKey));
    check(optional(limit,and(op('$gte',limit,1),op('$lte',limit,131072))),`${route.id}: ${maxKey} must be 1..131072.`);
    const disabled=route.id==='xiaomi-mimo-responses'?eq(v('reasoning.effort'),'none'):eq(v('thinking.type'),'disabled');
    for(const [field,defaultValue,min,max] of [['temperature',1,0,1.5],['top_p',0.95,0.01,1]]) {
      check(optional(v(field),and(op('$gte',v(field),min),op('$lte',v(field),max))),`${route.id}: ${field} must be ${min}..${max}.`);
      check(or(disabled,eq(v(field),null),eq(v(field),defaultValue)),`${route.id}: ${field} is forced to ${defaultValue} while thinking is enabled; disable thinking to customize it.`);
    }
    if(route.id==='xiaomi-mimo-responses') {
      check(optional(v('reasoning'),inside(v('reasoning.effort'),['none','minimal','low','medium','high','xhigh','max','ultra'])),`${route.id}: reasoning.effort must be none|minimal|low|medium|high|xhigh|max|ultra.`);
      validations.push(unknownValidation(v('reasoning'),['effort'],'reasoning'));
      validations.push(unknownValidation(v('text'),['format'],'text'));
      check(optional(v('text.format.type'),inside(v('text.format.type'),['text','json_object'])),`${route.id}: text.format.type only supports text or json_object.`);
    } else {
      check(optional(v('thinking'),inside(v('thinking.type'),['enabled','disabled'])),`${route.id}: thinking.type must be enabled or disabled.`);
      validations.push(unknownValidation(v('thinking'),['type'],'thinking'));
    }
    const toolChoice=route.id==='xiaomi-mimo-anthropic'?v('tool_choice.type'):v('tool_choice');
    check(optional(v('tool_choice'),eq(toolChoice,'auto')),`${route.id}: tool_choice only supports auto; upstream removes other modes.`);
    if(route.id==='xiaomi-mimo-anthropic') validations.push(unknownValidation(v('tool_choice'),['type','disable_parallel_tool_use'],'tool_choice'));
    if(route.id==='xiaomi-mimo-chat') {
      for(const p of ['frequency_penalty','presence_penalty'])check(optional(v(p),and(op('$gte',v(p),-2),op('$lte',v(p),2))),`${p} must be -2..2.`);
      check(optional(v('response_format.type'),inside(v('response_format.type'),['text','json_object'])),`response_format.type only supports text or json_object; json_schema is not supported.`);
    }
    const effectiveInput=route.id==='xiaomi-mimo-responses'?body.input:body.messages;
    check(op('$gt',len(effectiveInput),0),`${route.id}: messages/input must not be empty.`);
    const videoPart=inside(R('p.type'),['video_url','input_video','video']);
    const fps=pick(R('p.fps'),R('p.source.fps'));
    const resolution=pick(R('p.media_resolution'),R('p.source.media_resolution'));
    check(all(effectiveInput,'m',iff(present(R('m.content.0.type')),all(R('m.content'),'p',or(not(videoPart),and(optional(fps,and(op('$gte',fps,.1),op('$lte',fps,10))),optional(resolution,inside(resolution,['default','max']))))),true)),`${route.id}: video fps must be 0.1..10 and media_resolution must be default|max.`);
    // Known incompatible fields get a precise error before upstream filtering.
    for(const field of route.id==='xiaomi-mimo-responses'?['background','previous_response_id','context_management','store','metadata','truncation','parallel_tool_calls','response_format','thinking']:route.id==='xiaomi-mimo-chat'?['reasoning_effort','max_output_tokens','parallel_tool_calls','stream_options','seed','logprobs','n']:['top_k','metadata','output_config']) {
      validations.unshift({assert:and(eq(n(field),null),eq(a(field),null)),message:`${route.id}: ${field} is not supported by the official endpoint.`});
    }
  }
  const response={status:'succeeded',textPaths:['choices.0.message.content'],reasoningPaths:['choices.0.message.reasoning_content'],usage:R('response.usage'),errorPaths:['error.code','error.type'],messagePaths:['error.message']};
  let agentResponse={textPaths:['choices.0.message.content'],reasoningPaths:['choices.0.message.reasoning_content'],toolCallsPath:'choices.0.message.tool_calls',toolCallIdPaths:['id'],toolCallNamePaths:['function.name'],toolCallArgumentsPaths:['function.arguments']};
  if(route.id==='xiaomi-mimo-responses') {
    const outputs=R('response.output');
    response.text=map(filter(outputs,'item',eq(R('item.type'),'message')),'item',map(filter(R('item.content'),'part',inside(R('part.type'),['output_text','text'])),'part',R('part.text')));
    response.reasoning=map(filter(outputs,'item',eq(R('item.type'),'reasoning')),'item',map(pick(R('item.content'),R('item.summary')),'part',R('part.text')));
    response.textPaths=['output_text'];
    agentResponse={textPaths:['output_text','output.0.content.0.text'],reasoningPaths:['output.0.content.0.text','output.0.summary.0.text'],toolCallsPath:'output',toolCallIdPaths:['call_id','id'],toolCallNamePaths:['name'],toolCallArgumentsPaths:['arguments']};
  } else if(route.id==='xiaomi-mimo-anthropic') {
    response.text=map(filter(R('response.content'),'part',eq(R('part.type'),'text')),'part',R('part.text'));
    response.reasoning=map(filter(R('response.content'),'part',eq(R('part.type'),'thinking')),'part',R('part.thinking'));
    response.textPaths=[]; response.reasoningPaths=[];
    agentResponse={textPaths:['content.0.text','content.1.text'],reasoningPaths:['content.0.thinking','content.1.thinking'],toolCallsPath:'content',toolCallIdPaths:['id'],toolCallNamePaths:['name'],toolCallArgumentsPaths:['input'],toolCallThoughtSignaturePaths:['signature']};
  }
  const provider={id:route.id,label:route.label,capabilities:[route.id==='xiaomi-mimo-tts'?'audio':'text'],scopes:route.id==='xiaomi-mimo-tts'?scopes.filter(s=>s!=='agent'):scopes,baseUrl:'https://api.xiaomimimo.com',requiresPublicMediaUrls:false,auth:{type:'bearer',field:'apiKey'},parameters:route.fields.map(name=>({name,type:({model:'string',messages:'message[]',input:'string|array',stream:'boolean',tools:'array',temperature:'number',top_p:'number',max_tokens:'integer',max_completion_tokens:'integer',max_output_tokens:'integer'})[name]||'object',required:['model',route.id==='xiaomi-mimo-responses'?'input':'messages'].includes(name),mapping:name,description:`官方原生 ${name}；完整类型与模型约束见随包 options.schema.json 和接口文档。`})),validations,create:{method:'POST',path:route.path,originPath:true,contentType:'application/json',body},response};
  if(route.models===textModels) provider.inputMedia=mediaCaps();
  if(route.id==='xiaomi-mimo-asr') {
    provider.inputMedia=mediaCaps(true);
    validations.push(unknownValidation(v('asr_options'),['language'],'asr_options'));
    check(optional(pick(n('asr_options.language')),inside(n('asr_options.language'),['auto','zh','en'])),'asr_options.language must be auto|zh|en.');
    const messages=body.messages;
    check(eq(len(messages),1),'MiMo ASR requires exactly one user message.');
    check(all(messages,'m',and(eq(R('m.role'),'user'),eq(len(R('m.content')),1))),'MiMo ASR requires one user message containing exactly one input_audio part.');
    const data=R('p.input_audio.data'),fmt=R('p.input_audio.format');
    const isData=eq({$first:{$split:[data,':']}},'data');
    const dataMime={$dataMime:data};
    const valid=and(eq(R('p.type'),'input_audio'),present(data),ne(data,''),op('$lte',len(data),10*1000*1000),iff(isData,and(inside(dataMime,['audio/wav','audio/mpeg','audio/mp3']),optional(fmt,iff(eq(dataMime,'audio/wav'),eq(fmt,'wav'),eq(fmt,'mp3')))),and(inside(fmt,['wav','mp3']),not(inside({$first:{$split:[data,':']}},['http','https'])))));
    check(all(messages,'m',all(R('m.content'),'p',valid)),'MiMo ASR input_audio requires WAV/MP3 Base64 (<=10 MB encoded); raw Base64 requires format and Data URL MIME must match format.');
  }
  if (route.id === TTS_ID) configureTTSResponse(provider,n);
  if(route.agentKey) {
    provider.agent={method:'POST',path:route.path,originPath:true,contentType:'application/json',body:merge(agent,{model:R('request.model')})};
    provider.agentResponse=agentResponse;
  }
  provider.validations=validations.filter(Boolean);
  provider.create.body=merge(R(ns),body);
  return provider;
}
function configureTTSRequest(body, n, check) {
  const model = R('request.model');
  const preset = eq(model, 'mimo-v2.5-tts');
  const clone = eq(model, 'mimo-v2.5-tts-voiceclone');
  const design = eq(model, 'mimo-v2.5-tts-voicedesign');
  const instructions = audioOption('audioInstructions');
  const style = pick(instructions, nonempty(R('request.instructions')));
  const prompt = R('request.prompt');
  const canonicalMessages = {$concatArrays:[
    iff(present(style), [{role:'user',content:style}], []),
    iff(present(nonempty(prompt)), [{role:'assistant',content:prompt}], []),
  ]};
  const nativeMessages = n('messages');
  body.messages = pick(nativeMessages, canonicalMessages);
  check(or(eq(nativeMessages,null),empty(canonicalMessages),eq(nativeMessages,canonicalMessages)), 'MiMo TTS native messages conflict with canonical prompt or instructions.');

  const typedSample = pick(nonempty(R('request.audios.0.dataUrl')),nonempty(R('request.audios.0.value')));
  const inputSample = {$first:audioSample};
  const sample = pick(typedSample,inputSample);
  const hostVoice = audioOption('audioVoice');
  const explicitVoice = iff(not(inside(hostVoice,platformSpeechVoices)),hostVoice);
  const voice = pick(n('audio.voice'),explicitVoice,iff(clone,sample),iff(preset,'mimo_default'));
  const format = pick(n('audio.format'),audioOption('audioFormat'));
  const preview = n('audio.optimize_text_preview');
  body.audio = merge(n('audio'), {voice,format});
  const hasReferences = or(not(empty(R('request.audios'))),not(empty(canonicalAudios)));
  check(or(clone,not(hasReferences)), 'Only mimo-v2.5-tts-voiceclone accepts canonical reference audio.');
  check(and(op('$lte',len(R('request.audios')),1),op('$lte',len(canonicalAudios),1)), 'MiMo voiceclone accepts one canonical reference audio.');
  const noConflict = (a,b) => or(eq(a,null),eq(b,null),eq(a,b));
  check(noConflict(typedSample,inputSample), 'MiMo voiceclone canonical audio inputs refer to different samples.');
  check(and(noConflict(n('audio.voice'),explicitVoice),noConflict(pick(n('audio.voice'),explicitVoice),sample)), 'MiMo TTS audio.voice conflicts with canonical voice or reference audio.');
  check(noConflict(n('audio.format'),audioOption('audioFormat')), 'MiMo TTS native audio.format conflicts with canonical extra.audioFormat.');
  check(eq(n('audio.speed'),null), 'MiMo TTS does not support audio.speed; use style instructions.');
  check(optional(format,inside(format,['wav','mp3','pcm','pcm16'])), 'MiMo TTS audio.format must be wav|mp3|pcm|pcm16.');
  check(optional(preview,and(design,inside(preview,[true,false]))), 'audio.optimize_text_preview must be boolean and is only supported by mimo-v2.5-tts-voicedesign.');
  check(or(not(design),eq(voice,null)), 'mimo-v2.5-tts-voicedesign does not support audio.voice.');
  check(or(not(preset),inside(voice,voices)), 'mimo-v2.5-tts audio.voice must be an official preset voice.');
  const payload = {$dataPayload:voice};
  const validSample = iff(op('$lte',len(payload),10*1000*1000),anyMatch(voice,cloneSamplePattern+'\\z'),false);
  check(iff(clone,validSample,true), 'mimo-v2.5-tts-voiceclone requires an audio.voice Data URL sample (WAV/MP3 Base64, <=10 MB encoded).');

  const messages = body.messages;
  check(eq(messages,map(messages,'m',R('m'))), 'MiMo TTS messages must be an array.');
  check(all(messages,'m',and(inside(R('m.role'),['user','assistant']),anyMatch(R('m.content'),'^[\\s\\p{Z}]*[^\\s\\p{Z}]'))), 'MiMo TTS messages must contain user/assistant roles with non-empty string content.');
  const assistants = filter(messages,'m',eq(R('m.role'),'assistant'));
  check(or(eq(preview,true),not(empty(assistants))), 'MiMo TTS requires assistant.content containing the text to speak, except voicedesign with optimize_text_preview=true.');
  check(or(not(design),not(empty(filter(messages,'m',eq(R('m.role'),'user'))))), 'mimo-v2.5-tts-voicedesign requires user.content voice description.');
  const singingTag = '(?i)^[\\s\\p{Z}]*[(（\\[][\\s\\p{Z}]*(唱歌|sing|singing)[\\s\\p{Z}]*[)）\\]]';
  check(or(preset,all(assistants,'m',not(anyMatch(R('m.content'),singingTag)))), 'Singing mode is only supported by mimo-v2.5-tts.');
  check(optional(body.stream,eq(body.stream,false)), 'MiMo TTS stream must be false for synchronous JSON audio.');
}

function configureTTSResponse(provider,n) {
  const format = pick(n('audio.format'),audioOption('audioFormat'),'wav');
  const mimeType = iff(eq(format,'mp3'),'audio/mpeg',iff(inside(format,['pcm','pcm16']),'audio/pcm','audio/wav'));
  const data = R('choice.message.audio.data');
  provider.response={status:'succeeded',textPaths:['choices.0.message.final_text_preview','choices.0.message.content'],audios:map(filter(R('response.choices'),'choice',and(present(nonempty(data)),eq(data,{$toString:data}))),'choice',{id:R('choice.message.audio.id'),dataUrl:{$concat:['data:',mimeType,';base64,',data]},mimeType}),usage:R('response.usage'),errorPaths:['error.code','error.type'],messagePaths:['error.message']};
}

export const routes = routeDefs;
export const manifest = {apiVersion:'yingce.plugin/v2',id:'xiaomi-mimo',name:'Xiaomi MiMo 全模型协议',version:TTS_VERSION,author:'影策社区',description:'小米 MiMo 七个现行模型：Chat、Responses、Anthropic、ASR 与 TTS 完整官方原生参数。',permissions:['generation.run','media.read'],configuration:{fields:[{name:'apiKey',type:'secret',label:'MiMo API Key',required:true}]},contributes:{providers:routeDefs.map(buildProvider)}};

export function generate({ttsOnly=false} = {}) {
  fs.mkdirSync(path.join(dir,'docs'),{recursive:true});
  const {doc:interfaceDoc,readme}=makeDocs(dir,routeDefs);
  fs.writeFileSync(path.join(dir,'README.md'),readme);
  fs.writeFileSync(path.join(dir,'docs/interface.md'),interfaceDoc);
  fs.writeFileSync(path.join(dir,'docs/options.schema.json'),JSON.stringify(makeSchema(dir,routeDefs),null,2)+'\n');
  const examples=[];
  for(const route of routeDefs)for(const model of route.models) {
    const options={model,stream:false};
    if(route.id==='xiaomi-mimo-responses') Object.assign(options,{input:'你好',reasoning:{effort:'none'},temperature:0});
    else if(route.id==='xiaomi-mimo-asr') Object.assign(options,{messages:[{role:'user',content:[{type:'input_audio',input_audio:{data:'data:audio/wav;base64,UklGRg==',format:'wav'}}]}],asr_options:{language:'auto'}});
    else if(route.id==='xiaomi-mimo-tts') {
      options.messages=[{role:'assistant',content:'你好，欢迎使用影策。'}];
      options.audio={format:'wav'};
      if(model.endsWith('voiceclone'))options.audio.voice='data:audio/wav;base64,UklGRg==';
      else if(model.endsWith('voicedesign')) {options.messages.unshift({role:'user',content:'温柔沉稳的中文女性'});options.audio.optimize_text_preview=false;}
      else options.audio.voice='mimo_default';
    } else Object.assign(options,{messages:[{role:'user',content:'你好'}],thinking:{type:'disabled'},temperature:0});
    examples.push({valid:true,providerId:route.id,options});
  }
  examples.push({valid:true,providerId:'xiaomi-mimo-tts',options:{model:'mimo-v2.5-tts-voicedesign',messages:[{role:'user',content:'温柔中文女性'}],audio:{optimize_text_preview:true},stream:false}});
  examples.push({valid:false,providerId:'xiaomi-mimo-chat',options:{model:textModels[0],messages:[{role:'user',content:'hi'}],reasoning_effort:'high'}});
  examples.push({valid:false,providerId:'xiaomi-mimo-responses',options:{input:'hi',background:false}});
  examples.push({valid:false,providerId:'xiaomi-mimo-tts',options:{model:'mimo-v2.5-tts',messages:[{role:'assistant',content:'hi'}],audio:{voice:'made-up'}}});
  examples.push({valid:false,providerId:'xiaomi-mimo-tts',options:{model:'mimo-v2.5-tts-voicedesign',messages:[{role:'user',content:'低音'}],audio:{voice:'Mia'}}});
  examples.push({valid:false,providerId:'xiaomi-mimo-asr',options:{model:'mimo-v2.5-asr',messages:[{role:'user',content:[{type:'audio_url',audio_url:{url:'https://example.test/a.wav'}}]}]}});
  examples.push({valid:true,providerId:'xiaomi-mimo-chat',options:{model:textModels[0],messages:[{role:'user',content:'查天气'},{role:'assistant',content:'',reasoning_content:'先调用工具',tool_calls:[{id:'call_1',type:'function',function:{name:'weather',arguments:'{}'}}]},{role:'tool',tool_call_id:'call_1',content:'晴'}],thinking:{type:'disabled'},temperature:0,frequency_penalty:0,presence_penalty:null,stop:null,stream:false,tools:[{type:'web_search',force_search:false,max_keyword:1,limit:1,user_location:{type:'approximate',longitude:0,latitude:0}},{type:'function',function:{name:'weather',parameters:{type:'object'},strict:false}}]}});
  examples.push({valid:true,providerId:'xiaomi-mimo-responses',options:{model:textModels[0],input:[{type:'agent_message',author:'writer',recipient:'reviewer',content:[{type:'input_text',text:'请审阅'},{type:'encrypted_content',encrypted_content:'opaque'}],agent:{agent_name:'writer'}},{type:'reasoning',id:'rs_1',content:[{type:'reasoning_text',text:'保留历史思考'}]},{type:'custom_tool_call',call_id:'c1',name:'grammar_tool',input:'abc'},{type:'custom_tool_call_output',call_id:'c1',output:'done'}],tools:[{type:'namespace',name:'ns',description:'工具组',tools:[{type:'custom',name:'grammar_tool',format:{type:'grammar',syntax:'regex',definition:'[a-z]+'}},{type:'function',name:'ping',strict:false}]}],reasoning:{effort:'ultra'},stream:false}});
  examples.push({valid:true,providerId:'xiaomi-mimo-anthropic',options:{model:textModels[1],messages:[{role:'assistant',content:[{type:'thinking',thinking:'完整历史',signature:'opaque'},{type:'tool_use',id:'u1',name:'ping',input:{}}]},{role:'user',content:[{type:'tool_result',tool_use_id:'u1',is_error:false,content:'pong'}]}],tool_choice:{type:'auto',disable_parallel_tool_use:false},tools:[{name:'ping',type:'custom',input_schema:{type:'object',properties:{},required:[]}}],stream:false}});
  examples.push({valid:true,providerId:'xiaomi-mimo-asr',options:{messages:[{role:'user',content:[{type:'input_audio',input_audio:{data:'UklGRg==',format:'wav'}}]}],stream:false}});
  examples.push({valid:false,providerId:'xiaomi-mimo-asr',options:{messages:[{role:'user',content:[{type:'input_audio',input_audio:{data:'UklGRg=='}}]}]}});
  examples.push({valid:false,providerId:'xiaomi-mimo-tts',options:{model:'mimo-v2.5-tts',messages:[{role:'user',content:'这不是朗读目标'}],audio:{voice:'Mia'}}});
  examples.push({valid:false,providerId:'xiaomi-mimo-tts',options:{model:'mimo-v2.5-tts-voiceclone',messages:[{role:'assistant',content:'hello'}],audio:{voice:'data:audio/ogg;base64,UklGRg=='}}});
  fs.writeFileSync(path.join(dir,'docs/examples.json'),JSON.stringify(examples,null,2)+'\n');
  manifest.documentation=readme.trim()+'\n\n---\n\n'+interfaceDoc.trim();
  const data=JSON.stringify(manifest)+'\n';
  if(Buffer.byteLength(data)>512*1024) throw new Error('Manifest exceeds 512 KiB.');
  fs.writeFileSync(path.join(dir,'manifest.json'),data);
  fs.mkdirSync(path.join(dir,'split'),{recursive:true});
  const splitReport=[];
  for(const provider of manifest.contributes.providers) {
    const target = path.join(dir,'split',provider.id+'.json');
    let compact;
    if (ttsOnly && provider.id !== TTS_ID) {
      compact = fs.readFileSync(target,'utf8');
    } else {
      const single={...manifest,id:provider.id,name:provider.label,version:provider.id==='xiaomi-mimo-chat'?'1.0.2':provider.id===TTS_ID?TTS_VERSION:'1.0.1',contributes:{providers:[provider]}};
      const documented={...single,documentation:'<当前插件的完整 documentation，由 README.md 与 docs/interface.md 拼接而成；为避免 JSON 递归，此处不重复展开正文。>'};
      const singleDoc=interfaceDoc.trim()+'\n\n<!-- YINGCE_MANIFEST_CONTRACT_START -->\n```json\n'+JSON.stringify(documented)+'\n```\n<!-- YINGCE_MANIFEST_CONTRACT_END -->\n';
      single.documentation=readme.trim()+'\n\n---\n\n'+singleDoc.trim();
      fs.writeFileSync(path.join(dir,'split',provider.id+'.interface.md'),singleDoc);
      compact=JSON.stringify(single)+'\n';
      fs.writeFileSync(target,compact);
    }
    // Match registry MarshalIndent nesting (Raw manifest inside one record).
    const indented=JSON.stringify(JSON.parse(compact),null,2).split('\n').map((line,i)=>i?'    '+line:line).join('\n');
    const persistedBytes=Buffer.byteLength(indented);
    if(persistedBytes>512*1024)throw new Error(`${provider.id}: persisted manifest ${persistedBytes} exceeds 512 KiB`);
    splitReport.push({id:provider.id,compactBytes:Buffer.byteLength(compact.trimEnd()+'\n'),persistedBytes});
  }
  fs.writeFileSync(path.join(dir,'split/sizes.json'),JSON.stringify(splitReport,null,2)+'\n');
  fs.writeFileSync(path.join(dir,'split/README.md'),'# 小米MiMo七模型：逐个导入五个协议包\n\n解压 xiaomi-mimo-all-models.zip，逐个导入其中五个 .yingce-plugin。外层ZIP是交付归档，不能直接上传到插件安装入口。\n\n'+routeDefs.map(r=>`- ${r.id}.yingce-plugin：${r.models.join('、')}；namespace和所选协议ID均为${r.id}。`).join('\n')+'\n\n每个单包均含完整接口文档、参数Schema和示例。默认 https://api.xiaomimimo.com，Bearer鉴权。TTS仅支持非流同步返回，stream:true明确报错。不要同时安装组合包与单包以免Provider ID重复。组合包位于源码目录combined/xiaomi-mimo.yingce-plugin，仅保留供开发/具备较大持久化清单上限的宿主使用；旧宿主请使用五个单包。没有请求收费模型或安装生产。\n');
  console.log('Split persisted sizes: '+JSON.stringify(splitReport));
  console.log(`Generated ${manifest.contributes.providers.length} providers; manifest ${Buffer.byteLength(data)} bytes.`);
}
if(process.argv[1] && path.resolve(process.argv[1])===fileURLToPath(import.meta.url)) generate({ttsOnly:process.argv.includes('--tts-only')});
