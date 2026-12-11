import { HD_REALISTIC_MODELS } from "./script-model-hd";

export type ScriptModel = {
    id: string;
    name: string;
    category: string;
    style: string;
    atlas: string;
    image?: string;
    thumbnail?: string;
    gender: "male" | "female" | "other";
    age: "child" | "adult" | "young" | "middle" | "senior";
    column: number;
    row: number;
};
export const SCRIPT_MODEL_LIMIT = 9;
export const SCRIPT_MODEL_CATEGORIES = [
    { id: "modern", label: "现代写实", style: "写实摄影" },
    { id: "child", label: "写实儿童", style: "写实摄影" },
    { id: "young", label: "写实青年", style: "写实摄影" },
    { id: "middle", label: "写实中年", style: "写实摄影" },
    { id: "senior", label: "写实老年", style: "写实摄影" },
    { id: "wuxia", label: "武林侠客", style: "古装电影" },
    { id: "xianxia", label: "东方仙幻", style: "仙幻电影" },
    { id: "fantasy", label: "西方奇幻", style: "奇幻电影" },
    { id: "beasts", label: "魔兽异族", style: "魔兽幻想" },
    { id: "scifi", label: "科幻未来", style: "科幻电影" },
    { id: "anime", label: "动漫二次元", style: "赛璐璐动画" },
    { id: "clay", label: "黏土童话", style: "手工定格" },
] as const;
const groups: Array<[string, string]> = [
    [
        "modern",
        "黄衣旅行者,卷发商务女士,白帽厨师,眼镜经理,短发教师,健身教练,安全帽工匠,银发医生,青年摄影师,头巾学者,麦穗农夫,篮球运动员,航空乘务员,卷发画家,银发长者,青年职员,围裙主厨,爵士乐手,宽帽旅人,深蓝西装职员,网球运动员,皮围裙工匠,实验室研究员,道服师父,制服工作人员,红发学者,白发教授,花艺师,登山向导,职业女士,蓝衣长者,蓝衣医师,紫发音乐人,菜园农人,银发旅行家,银发企业家",
    ],
    [
        "wuxia",
        "青衣剑客,紫衣女侠,重刀客,少年僧人,红巾双刀侠,黑金掌门,葫芦游侠,琵琶琴师,白须宗师,黑甲女侠,布衣拳师,背篓医者,斗笠女侠,铁拳武师,白衣书生,绿衣弓手,蓑衣老叟,乌纱捕快,金簪掌门,独眼刀客,桃花女侠,白发杖客,蒙面侠客,老僧,红披风镖师,紫纱女侠,背篓行者,白衣笛师,麻衣游侠,白衣药师,灰须掌门,玄衣剑客,笑面酒客,蓝衣女侠,黑金剑师,白发长老",
    ],
    [
        "xianxia",
        "白发剑仙,紫衣女修,龙角战神,赤衣狐灵,花冠仙子,山林树神,冰羽仙灵,青衣道人,月轮仙子,莲花神女,白眉仙尊,赤甲御剑者,青莲仙灵,山岳神将,玉兔花灵,冰龙仙君,赤羽神女,白衣儒修,禅衣行者,紫藤仙子,黑衣灵修,金冠仙后,银龙尊者,蝶翼仙灵,青衣游仙,白狐仙灵,斗笠散仙,晶冠仙子,赤龙剑士,青木灵修,玄鸟仙姬,银发仙君,梅花仙灵,玄金仙尊,桃花精灵,白须仙长",
    ],
    [
        "fantasy",
        "银甲骑士,金发精灵,赤须矮人,紫晶法师,兜帽游侠,红发炼金师,苍木德鲁伊,吟游诗人,红袍女王,白袍牧师,银发精灵王,金甲女骑士,老兵,乌鸦女巫,机械匠师,森林精灵,暗红贵族,星图学者,金发弓手,赤发女战士,符文武僧,水晶占卜师,老炼金师,冰冠精灵,披风剑客,矮人农妇,金冠王子,鸦羽女术士,星仪法师,苍鹰猎手,花冠德鲁伊,暗影刺客,紫肤精灵,小丑弄臣,银发萨满,卷发学者",
    ],
    [
        "beasts",
        "兽族战士,狮族守卫,黑狼猎手,牛头战士,赤龙武者,哥布林匠人,灰肤巨魔,古树守护,岩石巨人,白羽鹰族,棕熊战士,彩鳞蜥人,绿肤女兽人,金鬃狮族,银狼弓手,蓝甲牛头人,冰鳞龙人,兜帽哥布林,蓝肤巨魔,花冠树灵,金纹石灵,蓝羽鹰族,白熊武者,赤羽蜥人,银发兽人,白鬃狮族,灰狼骑士,金甲牛头人,紫鳞龙族,黑衣哥布林,赤甲兽人,金鬃狮王,白发狼族,红甲牛头人,青鳞龙人,紫衣哥布林",
    ],
    [
        "scifi",
        "白甲宇航员,黑甲仿生人,银须舰长,橙衣机师,银肤仿生人,蓝肤外交官,黑甲驾驶员,护目镜维修师,未来老僧,紫发义体人,爬虫外交官,眼镜科学家,白甲女宇航员,红眼机械战士,金甲外交官,头盔飞行员,银发舰长,蓝眼机器人,星际武士,红发驾驶员,装甲机械师,蓝饰外星人,重甲老兵,义眼信使,白发黑客,灰衣学者,紫肤外星人,青年宇航员,红衣船长,机械眼长者,未来女僧,银面仿生人,橙甲战士,兜帽旅人,蟾族外交官,粉发通讯员",
    ],
    [
        "anime",
        "棕帽侦探,金发学者,赤甲武士,紫衣剑姬,银发星术师,粉发女巫,赤发偶像,双尾偶像,咖啡师,面包店员,宽帽冒险家,金发探险家,银发女战士,红须矮人工匠,精灵弓手,白发精灵,蓝发学者,紫发炼金师,眼镜医师,棕发护士,花帽贵妇,金发贵族,蒙面忍者,紫巾旅人,火焰厨师,三弦琴师,绿发维修师,红发船长,白帽舰长,占卜女巫,祈祷修女,白衣僧人,狼耳战士,兔耳店员,机械帽学者,绿发调饮师",
    ],
    [
        "clay",
        "探险小熊,胡萝卜兔子,绿帽狐狸,维修浣熊,水晶小龙,方头机器人,花冠精灵,胖厨师,白胡子爷爷,紫帽女巫,蓝袍王子,花冠公主,望远镜船长,卷发科学家,红须矿工,羽帽乐手,魔法小猫,书虫青蛙,鹿角精灵,单镜猫头鹰,海员北极熊,探险企鹅,园丁刺猬,和服小熊猫,紫帽小鼠,毛线绵羊,眼镜山羊,钓鱼海獭,蜂蜜精灵,旅行小龟,彩鬃独角兽,冰冠女王,火焰精灵,古树精灵,珍珠人鱼,太空探险员",
    ],
];
// Built-in ImageGen originals, 36 distinct casting cells per category. IDs are versioned to avoid reusing old portraits.
export const SCRIPT_MODELS: ScriptModel[] = [
    ...groups
        .filter(([category]) => category !== "modern")
        .flatMap(([category, names]) =>
            names.split(",").map((name, index) => ({
                id: `casting-v2-${category}-${index + 1}`,
                name,
                category,
                style: SCRIPT_MODEL_CATEGORIES.find((item) => item.id === category)!.style,
                atlas: `/commerce/script-models/${category}.png`,
                gender: "other" as const,
                age: "adult" as const,
                column: index % 6,
                row: Math.floor(index / 6),
            })),
        ),
    ...HD_REALISTIC_MODELS.map((model) => ({ ...model, style: "写实摄影", atlas: "", gender: "other" as const, column: 0, row: 0 })),
].sort((a, b) => SCRIPT_MODEL_CATEGORIES.findIndex((c) => c.id === a.category) - SCRIPT_MODEL_CATEGORIES.findIndex((c) => c.id === b.category));
export function matchesScriptModel(model: ScriptModel, query: string, gender = "", age = "", category = "") {
    const label = SCRIPT_MODEL_CATEGORIES.find((item) => item.id === model.category)?.label || "";
    const text = `${model.name} ${label} ${model.style}`.toLowerCase();
    return (!gender || model.gender === gender) && (!age || model.age === age) && (!category || model.category === category) && (!query.trim() || text.includes(query.trim().toLowerCase()));
}
