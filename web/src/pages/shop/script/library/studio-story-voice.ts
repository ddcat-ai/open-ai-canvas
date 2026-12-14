export type StoryVoiceGender = "" | "female" | "male";
export type StoryVoice = { gender: StoryVoiceGender; instructions: string };

const femaleNameRoles = /太后|皇后|废后|女帝|王妃|贵妃|女主|公主|小姐|女士|阿姨|大妈|奶奶|婆婆|妈妈|母亲|闺蜜|少女|御姐|[姐妹妹姨娘婆妈姑婶妮]$/u;
const maleNameRoles = /皇帝|帝王|皇上|太子|王爷|男主|驸马|先生|男士|大叔|爷爷|公公|爸爸|父亲|少年|[哥叔爷伯爸爹弟兄]$/u;
const femaleVoiceHints = /女声|女性|女音|少女|御姐|少妇|阿姨|大妈|女生|女孩|女子|女白领|女客户|女同事|女主管|女老板|宝妈|主妇|她/u;
const maleVoiceHints = /男声|男性|男音|少年|大叔|男青年|青年男|男生|男孩|男子|男白领|男客户|男同事|男主管|男老板|小伙|他/u;
const audioNoiseClause = /(?:[，,、；;]\s*)?(?:可|略|稍|略微)?(?:带|有|加|含|伴|模拟|夹杂)?(?:电话|听筒|对讲机|广播|话筒|扩音|电流|杂音|环境音|环境声|背景音|背景声|背景音乐|车厢|地铁|人群|嘈杂)[^，,。；;！!？?]*/gu;
const visualClutterBoundary = /(?:身穿|穿着|穿一件|身着|戴着|佩戴|拿着|手持|手里|握着|攥着|站在|坐在|靠在|背景|画面|镜头|正与|正在|刚|脸|眉|眼|头发|长发|短发|马尾|发色|发型|妆容|衣|裙|裤|鞋|包|外套|西装|衬衫|针织)/u;
const explicitTimbreWords = /音色|声线|清亮|清脆|清澈|甜美|温柔|柔和|干练|低沉|磁性|沙哑|浑厚|偏亮|偏薄|脆亮|醇厚|温暖|沧桑|软糯|冷冽|利落|饱满|清冷|少年感|御姐|低稳/u;

function cleanPunctuation(text: string) {
    return text
        .replace(/[\r\n]+/g, "，")
        .replace(/\s+/g, " ")
        .replace(/[，,]{2,}/g, "，")
        .replace(/[。]{2,}/g, "。")
        .replace(/[，,]\s*。/g, "。")
        .replace(/^[，,。、；;：\s]+|[，,。、；;：\s]+$/g, "");
}

function cleanVoicePrompt(prompt: string) {
    return cleanPunctuation(prompt.replace(audioNoiseClause, ""));
}

function detectGender(item: { name: string; description?: string; voiceGender?: StoryVoiceGender; voicePrompt?: string }): StoryVoiceGender {
    if (item.voiceGender === "female" || item.voiceGender === "male") return item.voiceGender;
    const sources = [item.voicePrompt || "", item.name || "", (item.description || "").split(/[，,。；;]|(?:正)?(?:与|和|跟|对|向)/u)[0] || ""];
    for (let i = 0; i < sources.length; i++) {
        const text = sources[i];
        if (!text) continue;
        const female = i === 1 ? femaleNameRoles.test(text) : femaleVoiceHints.test(text);
        const male = i === 1 ? maleNameRoles.test(text) : maleVoiceHints.test(text);
        if (female !== male) return female ? "female" : "male";
    }
    return "";
}

function extractAge(text: string) {
    return text.match(/(?:[0-9一二三四五六七八九十两]+)(?:余|多|几|左右)?岁/u)?.[0] || "";
}

function extractRolePersona(description: string) {
    const first = cleanVoicePrompt(description).split(/[。；;！!？?]/u)[0] || "";
    const parts = first
        .split(/[，,、]/u)
        .map((part) => part.trim())
        .filter((part) => part && !visualClutterBoundary.test(part) && !/(?:通电话|打电话|在画面外|画外音)/u.test(part));
    const picked = parts.slice(0, 2).join("、");
    return picked.length <= 24 ? picked : parts[0]?.slice(0, 24) || "";
}

function extractSpeakingCue(item: { name: string; voiceText?: string }, plot: string) {
    if (!plot.trim()) return { cue: "", positionRatio: 0 };
    const cues = (item.voiceText || "")
        .split(/[，,。！？!?；;…]/u)
        .map((cue) => cue.trim())
        .filter((cue) => cue.length >= 2);
    let matchIndex = -1;
    for (const cue of cues) {
        const escaped = cue.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
        const quoted = new RegExp(`[「『“"][^」』”"]{0,80}${escaped}[^」』”"]{0,80}[」』”"]`, "u").exec(plot);
        if (quoted) {
            matchIndex = quoted.index;
            break;
        }
        const plain = plot.indexOf(cue);
        if (plain >= 0) {
            matchIndex = plain;
            break;
        }
    }
    if (matchIndex < 0) return { cue: "", positionRatio: 0 };
    const before = plot.slice(Math.max(0, matchIndex - 120), matchIndex);
    // Stop at sentence/beat/previous-quote boundaries so other characters' lines and noisy scenes never bleed in.
    const segment = before.split(/[。！？!?\r\n」』”"]/u).pop() || "";
    const withoutTime = segment.replace(/^\s*\d+(?:\.\d+)?\s*(?:秒\s*)?[-–—~～至]\s*\d+(?:\.\d+)?\s*秒\s*[：:]?\s*/u, "");
    const clauses = withoutTime
        .split(/[，,；;]/u)
        .map((part) => part.trim())
        .filter((part) => part && !/(?:车厢|地铁|嘈杂|报站|外放|背景|画面外|镜头|特写|电话那头|手机里|听筒里|音乐)/u.test(part));
    const tail = clauses.slice(-2).join("，");
    const namePattern = item.name ? new RegExp(item.name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"), "gu") : null;
    const cleaned = cleanPunctuation((namePattern ? tail.replace(namePattern, "") : tail).replace(/(?:开口|连忙|赶紧|随即)?(?:说道|问道|答道|回道|喊道|说|道|问|回|答|开口)\s*[：:]?\s*$/u, "").replace(/^[的地得着了过\s]+/u, ""));
    return {
        cue: cleaned.length <= 32 ? cleaned : cleaned.slice(-32),
        positionRatio: matchIndex / Math.max(1, plot.length),
    };
}

function resolvePromptArc(prompt: string, positionRatio: number) {
    const hasEarly = /开头|起初|前半|一开始/u.test(prompt);
    const hasLate = /后面|后来|随后|后半|最后|结尾|转而/u.test(prompt);
    if (!hasEarly || !hasLate) return prompt;
    if (positionRatio < 0.55) {
        return cleanPunctuation(prompt.replace(/(?:[，,；;]\s*)?(?:后面|后来|随后|后半|最后|结尾|转而)[^，,。；;]*/gu, ""));
    }
    return cleanPunctuation(prompt.replace(/(?:开头|起初|前半|一开始)[^，,。；;]*(?:[，,；;]\s*)?/gu, ""));
}

function inferTimbre(gender: StoryVoiceGender, age: string, profile: string, attitude: string) {
    if (explicitTimbreWords.test(profile)) return "";
    const mature = /3\d|4\d|三十|四十|中年|职业|干练|客户|主管|老板|经理|姐|御姐|果断|沉稳|威严|严肃|大叔|精英|法官|老师/u.test(age + " " + profile);
    const elder = /5\d|6\d|7\d|五十|六十|七十|阿姨|大妈|奶奶|婆婆|爷爷|大爷|老年|退休|沧桑/u.test(age + " " + profile);
    const young = /1\d|2\d|十几|二十|少女|少年|年轻|青年|女孩|女生|小伙|学生/u.test(age + " " + profile);
    const mocking = /轻佻|挖苦|嘲讽|调侃|挑衅|冷笑|嗤笑|不屑|傲慢|油滑|挑眉/u.test(attitude);
    if (gender === "female") {
        if (mocking) return "音色清亮带锋芒，语调略扬透着冷傲";
        if (elder) return "音色醇厚自然，带生活气息与岁月温度";
        if (mature) return "音色偏低稳干练，咬字利落有分寸";
        if (young) return "音色清亮鲜活，带年轻质感";
        return "音色清晰自然，富有生活气息";
    }
    if (gender === "male") {
        if (mocking) return "声线偏亮利落，带几分玩世不恭的锋芒";
        if (elder) return "音色低沉浑厚，沉稳有岁月分量";
        if (mature) return "音色低稳有磁性，吐字沉着有力";
        if (young) return "声线清朗自然，带年轻朝气";
        return "声线清晰自然，富有情绪层次";
    }
    return "";
}

function actingDirection(attitude: string, line: string) {
    const isQuestion = /[？?]\s*[」』”"]*$/u.test(line);
    const isExclaim = /[！!]\s*[」』”"]*$/u.test(line);
    const hasPause = /……|\.\.\./u.test(line);
    let base = "";
    if (/轻佻|挖苦|嘲讽|调侃|挑衅|揶揄|冷笑|嗤笑|不屑|傲慢|油滑|挑眉/u.test(attitude)) {
        base = "语速略快，像当面挑话嘲讽，语气轻慢带刺、抑扬分明，重读带刺关键词，带戏谑压迫感，不要平读";
    } else if (/急促|着急|紧张|慌忙|焦急|催促|急得|恳求|惊慌|求/u.test(attitude)) {
        base = "压低声音、语速偏紧带微促呼吸，真切焦急恳求，停顿处短促吸气，重读核心诉求，尾音紧收不拖沓";
    } else if (/愤怒|生气|怒斥|质问|暴躁|不耐烦|嫌弃|冷漠|敷衍|冷淡|催|太吵|先挂/u.test(attitude + " " + line)) {
        base = "带着真实的不耐烦与情绪锋芒，语调干净果断，前半句点明不满、略停半拍，后半句干脆落下，尾音果断下沉";
    } else if (/委屈|伤心|难过|哽咽|疲惫|无奈|叹气|低落|心酸/u.test(attitude)) {
        base = "语速稍缓、气息偏轻带微微叹息感，把心里的失落与无奈压在字句里，尾音轻落";
    } else if (/开心|兴奋|惊喜|热情|爽朗|活泼|欢快|骄傲|得意|激动|赞叹/u.test(attitude)) {
        base = "声音明亮上扬、情绪饱满外放，语速轻快带笑意，重音落在惊喜或亮点词上，充满感染力";
    } else if (/温柔|亲切|安抚|真诚|暖心|体贴|耐心|关心|轻声/u.test(attitude)) {
        base = "声线柔和温暖、语速舒缓，字句间带真诚关切与自然气声，像贴近耳边轻声安抚";
    } else if (/职业冷静|公事公办|职业克制|冷静|果断|干脆|沉稳|威严|严肃|克制/u.test(attitude)) {
        base = "吐字干脆克制、节奏利落，前半句说清缘由、留半拍分寸感，后半句果断收尾，尾音沉稳下落";
    } else if (/神秘|低语|八卦|悄悄|小声|神秘兮兮/u.test(attitude)) {
        base = "压低音量、贴近倾诉，语速忽缓忽紧带吊胃口的停顿，关键处略微拖音";
    } else {
        base = "像真实影视对白一样说给对手听，情绪鲜明自然，有轻重缓急与真实换气，切忌播音腔或平淡念稿";
    }
    const accents = [isQuestion && !/问句|上扬/u.test(base) ? "问句尾音自然上扬，带真实追问或挑话感" : "", isExclaim && !/外放|有力|饱满/u.test(base) ? "感叹句情绪饱满有起伏" : "", hasPause ? "省略号处留真实短促停顿与呼吸感" : ""].filter(Boolean);
    return [base, ...accents].join("，");
}

export function initialStoryVoice(item: { name: string; description?: string; voiceGender?: StoryVoiceGender; voicePrompt?: string }): StoryVoice {
    const gender = detectGender(item);
    const cleaned = item.voicePrompt ? cleanVoicePrompt(item.voicePrompt) : "";
    if (cleaned) return { gender, instructions: cleaned };
    const age = extractAge(item.description || "");
    const persona = extractRolePersona(item.description || "");
    const timbre = inferTimbre(gender, age, item.description || "", item.description || "");
    const composed = /不动声色|沉稳|冷静|克制|威严/u.test(item.description || "");
    const direction = [age && `声线贴合${age}年龄感`, persona && !persona.includes(age) ? persona : "", timbre, composed ? "情绪克制但有分量，自然语速，句尾收紧" : "情绪自然鲜明，像真实人物对话"].filter(Boolean).join("，");
    return { gender, instructions: direction };
}

export function studioStoryVoice(item: Parameters<typeof initialStoryVoice>[0] & { voiceText?: string }, plot: string): StoryVoice {
    const voice = initialStoryVoice(item);
    const line = (item.voiceText || "").trim();
    const { cue, positionRatio } = extractSpeakingCue(item, plot);
    const resolvedPrompt = resolvePromptArc(voice.instructions, positionRatio);
    const age = extractAge(resolvedPrompt) || extractAge(item.description || "");
    const persona = extractRolePersona(item.description || "");
    const timbre = inferTimbre(voice.gender, age, resolvedPrompt, [resolvedPrompt, cue, item.description].filter(Boolean).join(" "));
    const needsAge = Boolean(age && !resolvedPrompt.includes(age));
    const needsPersona = Boolean(persona && !resolvedPrompt.includes(persona) && (!age || persona !== age));
    const identity = [needsAge ? `${age}角色` : "", needsPersona ? persona : "", timbre].filter(Boolean).join("，");
    const attitude = [resolvedPrompt, cue].filter(Boolean).join("，");
    const delivery = actingDirection(attitude, line);
    const instructions = cleanPunctuation([identity, resolvedPrompt, cue && !resolvedPrompt.includes(cue) ? `当下神态：${cue}` : "", `表演要求：${delivery}`].filter(Boolean).join("。"));
    return {
        gender: voice.gender,
        instructions,
    };
}

export function storyVoiceDelivery(protocol: string | undefined, model: string) {
    if (protocol === "evolink-seed-audio") return "prompt";
    if (protocol === "doubao-streaming-tts") return /^seed-audio/i.test(model) ? "prompt" : "prompt-with-voice";
    if (protocol === "minimax-speech" || /^tts-1(?:-|$)/i.test(model)) return "voice";
    return "instructions";
}

function selectVoicePreset(protocol: string | undefined, voice: StoryVoice) {
    const text = voice.instructions;
    const young = /1\d|2\d|二十|少女|少年|年轻|青年/u.test(text);
    const sharp = /御姐|冷傲|轻佻|霸道|果断|挑衅|干练/u.test(text);
    if (protocol === "minimax-speech") {
        if (voice.gender === "female") return sharp ? "female-yujie" : young ? "female-shaonv" : "female-chengshu";
        if (voice.gender === "male") return sharp ? "male-qn-badao" : young ? "male-qn-qingse" : "male-qn-jingying";
    }
    const configuredVoices = {
        "doubao-streaming-tts": {
            female: young ? "zh_female_qingchezizi_uranus_bigtts" : "zh_female_zhixingnv_uranus_bigtts",
            male: young ? "zh_male_qingshuangnanda_uranus_bigtts" : "zh_male_yuanboxiaoshu_uranus_bigtts",
        },
        "evolink-qwen-audio-tts": { female: "longanhuan_v3.1", male: "xunanchuan_v3.1" },
        "minimax-speech": { female: "female-chengshu", male: "male-qn-jingying" },
    };
    const voices = configuredVoices[protocol as keyof typeof configuredVoices] || { female: "nova", male: "onyx" };
    return voice.gender ? voices[voice.gender] : "";
}

export function storyVoiceRequest(protocol: string | undefined, model: string, text: string, voice: StoryVoice, configuredVoice = "") {
    const gender = voice.gender === "female" ? "女声" : voice.gender === "male" ? "男声" : "";
    const cleanedInstructions = cleanPunctuation(voice.instructions);
    const direction = [gender, cleanedInstructions].filter(Boolean).join("，");
    const line = text.trim();
    const delivery = storyVoiceDelivery(protocol, model);
    const fallback = voice.gender || protocol === "doubao-streaming-tts" || delivery === "prompt" ? "" : configuredVoice;
    const cleanAudioDirection = direction && !/干净无背景音|无背景音|无环境声/u.test(direction) ? `${direction}。干净无背景音` : direction;
    const prompt = (delivery === "prompt" || delivery === "prompt-with-voice") && cleanAudioDirection ? `${cleanAudioDirection}。只说：「${line}」` : line;
    return {
        prompt,
        audioInstructions: delivery === "instructions" ? direction : "",
        audioVoice: delivery === "prompt" ? "" : voice.gender ? selectVoicePreset(protocol, voice) : fallback,
    };
}
