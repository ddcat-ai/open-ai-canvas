import { HotChoice, HotDate } from "./hot-controls";
import { Users, Play, Heart, Percent, Clock3, ArrowDownWideNarrow } from "lucide-react";
import { useState } from "react";
import { SlidersHorizontal, RotateCcw, Search } from "lucide-react";
import type { HotVideo } from "@/services/api/douyin";

const groups = [
    "服饰内衣 帽子 lo裙 男士内裤 保暖裤 袜子 红内裤 服装 穿搭 羽绒服 牛仔裤 外套 内衣 衬衫 裙子 卫衣",
    "鞋靴箱包 书包 鞋子 运动鞋 靴子 箱包 背包 手袋",
    "食品饮料 甜品 汉堡 蛋糕 炸鸡 牛奶 速食 蛋白粉 食品 零食 饮料 咖啡 奶茶 饼干 巧克力",
    "美妆护肤 香水 剃须刀 护发 沐浴露 剪刘海神器 洗面奶 防晒霜 美妆 护肤 彩妆 口红 化妆 面膜",
    "运动户外 篮球 肌肉贴 拉力器 露营 徒步 骑行 户外装备 运动装备",
    "日用百货 厨房好物 毛巾 花洒 除螨包 眼罩 过滤器 密封条 擦丝器 揉面垫 榨汁器 保温壶 煎蛋锅 不粘锅 烤盘 暖菜板 菜罩 清洁用品 纸巾 洗衣液 洗发水",
    "家居家纺 居家好物 抱枕 枕套 地垫 电热毯 暖脚 床上用品 软装 家居 家纺 床品 枕头 棉被 窗帘",
    "母婴用品 母婴 奶粉 纸尿裤 婴儿车 奶瓶",
    "医疗保健 保健品 医疗器械 血压计",
    "3C数码 相机 拍立得 投影仪 稳定器 智云云鹤 数码 耳机 手机壳 充电宝 笔记本电脑",
    "厨卫家电 插座 吹风机 吹风筒 烧烤炉 取暖神器 电火锅 家电 冰箱 洗衣机 油烟机 电饭锅",
    "家具建材 学习桌 书桌 电竞椅 家具 建材 沙发 装修 家装",
    "珠宝饰品 手串 珠宝 项链 耳环 戒指 手镯",
    "玩具乐器 盲盒 捏捏 手办 变形金刚 毛绒 玩具 积木 吉他 钢琴 乐器",
    "图书教育 图书 绘本 教辅 教材",
    "礼品文创 拍照道具 文创 礼盒 文具 手账",
    "生鲜蔬果 生鲜 果蔬 水果 海鲜 蔬菜",
    "鲜花绿植 鲜花 绿植 盆栽 园艺",
    "宠物用品 宠物 萌宠 猫粮 狗粮 猫砂 宠物玩具",
    "汽配摩托 汽配 车载 摩托车 汽车用品",
    "钟表配饰 手表 腕表 发饰 眼镜",
    "本地生活 探店 酒店 团购",
    "二手商品 二手 闲置转让",
    "奢侈品 奢品",
    "原料包装 包装盒 原材料",
    "篮球 篮球鞋 篮球装备",
    "其他",
    "未分类",
].map((line) => line.split(" "));
const days = ["全部", "单日", "近7天", "近30天", "近90天"];
const ranges = [
    ["fans", "作者粉丝", 0, 1000, 10000, 100000, 1000000],
    ["plays", "播放量", 0, 10000, 100000, 1000000, 10000000],
    ["likes", "点赞数", 0, 1000, 10000, 100000, 1000000],
    ["rate", "点赞率", 0, 0.01, 0.03, 0.05, 0.1],
    ["duration", "视频时长", 0, 15000, 30000, 60000, 180000],
] as const;
const orders = ["原榜排名", "播放最高", "点赞最多", "点赞率最高", "粉丝最少", "最新发布", "时长最短"];
const guides = ["综合热门按供应商返回顺序展示", "聚焦粉丝量较低、作品表现突出的账号", "观察高完播率榜中的内容表现", "发现粉丝增长表现突出的作品", "对比高点赞率作品的互动表现"];
const value = (p: URLSearchParams, k: string) => Number(p.get(k)) || 0;
function label(k: string, n: number) {
    return k === "duration" ? n / 1000 + "秒" : k === "rate" ? Math.round(n * 100) + "%" : n >= 10000 ? n / 10000 + "万" : String(n);
}
function rangeText(k: string, n: number, upper?: number) {
    return !n ? label(k, upper!) + "以下" : upper ? label(k, n) + " – " + label(k, upper) : label(k, n) + "及以上";
}
export function hotCategories(v: HotVideo) {
    const words = v.item_title.toLowerCase();
    const found = groups.filter((g) => g[0] !== "未分类" && g.some((t) => v.industry === t || (t !== "其他" && words.includes(t.toLowerCase())))).map((g) => g[0]);
    return found.length ? found : ["未分类"];
}
export function hotResults(items: HotVideo[], p: URLSearchParams) {
    const selected = p.getAll("cat"),
        term = (p.get("q") || "").trim().toLowerCase(),
        period = value(p, "period");
    const end = p.get("date") ? Date.parse(p.get("date") + "T00:00:00+08:00") / 1000 + 86400 : Infinity;
    const list = items.filter((v) => {
        if (!v.playable || v.item_duration <= 0) return false;
        if (v.board >= 1006 && v.board <= 1008 && !term && hotCategories(v).includes("未分类") && !/下单|拍下立减|小黄车|旗舰店|商品橱窗|购物车|点击链接|购买链接|买一送一/.test(v.item_title)) return false;
        if (term && !(v.item_title + " " + v.nick_name + " " + v.industry).toLowerCase().includes(term)) return false;
        if (selected.length && !hotCategories(v).some((c) => selected.includes(c))) return false;
        if (p.get("playable") && !v.playable) return false;
        if (period && (!v.publish_time || !Number.isFinite(end) || v.publish_time >= end || v.publish_time < end - [0, 1, 7, 30, 90][period] * 86400)) return false;
        const data = { fans: v.fans_cnt, plays: v.play_cnt, likes: v.like_cnt, rate: v.like_rate, duration: v.item_duration || null };
        return ranges.every(([key, , ...bounds]) => {
            const i = value(p, key) - 1,
                n = data[key];
            return i < 0 || (n != null && n >= bounds[i] && n < (bounds[i + 1] ?? Infinity));
        });
    });
    const by = (v: HotVideo) => [v.rank, -(v.play_cnt ?? -1), -(v.like_cnt ?? -1), -(v.like_rate ?? -1), v.fans_cnt ?? Infinity, -(v.publish_time ?? 0), v.item_duration || Infinity][value(p, "order")];
    return list.sort((a, b) => by(a) - by(b) || a.rank - b.rank);
}
type Props = { params: URLSearchParams; change: (v: Record<string, string>) => void; select: (v: string[]) => void; reset: () => void; total: number; board: number };
export function HotFilters({ params: p, change, select, reset, total, board }: Props) {
    const [search, setSearch] = useState("");
    const cats = p.getAll("cat");
    const today = new Date(Date.now() + 8 * 3600000).toISOString().slice(0, 10);
    return (
        <>
            <section className="dy-filters">
                <div className="dh-gist">
                    <SlidersHorizontal size={16} />
                    {p.get("q")
                        ? "全库搜索 · 同一作品仅展示一次，保留来源榜排名"
                        : board === 1009
                          ? "按标题中的 AI 短剧带货相关词筛选，包含创作案例与经验分享，按播放量排序"
                          : board >= 1006 && cats.length
                            ? "品类热榜 · 汇总商品关键词结果，按播放量排序，未核实挂车或销量"
                            : board >= 1006
                              ? "按带货关键词和商品线索筛选 · 按播放量排序，未核实挂车或销量"
                              : guides[board - 1001]}
                    <button
                        onClick={() => {
                            setSearch("");
                            reset();
                        }}
                    >
                        <RotateCcw size={13} /> 重置筛选
                    </button>
                </div>
                <div className="dh-row">
                    <strong>{board >= 1006 ? "带货分类" : "内容品类"}</strong>
                    <div className="dh-pills">
                        <button
                            aria-pressed={!cats.length}
                            onClick={() => {
                                setSearch("");
                                select([]);
                            }}
                        >
                            全部
                        </button>
                        {groups
                            .filter((g) => board < 1006 || board === 1009 || !["其他", "未分类"].includes(g[0]))
                            .filter((g) => g.join("").toLowerCase().includes(search.trim().toLowerCase()) || cats.includes(g[0]))
                            .map(([name]) => (
                                <button key={name} aria-pressed={cats.includes(name)} onClick={() => select(cats.includes(name) ? cats.filter((c) => c !== name) : [...cats, name])}>
                                    {name}
                                </button>
                            ))}
                        <label>
                            <Search size={13} />
                            <input type="search" aria-label="快搜品类" value={search} onChange={(e) => setSearch(e.target.value)} placeholder="快搜品类" />
                        </label>
                    </div>
                </div>
                <div className="dh-row">
                    <strong>发布时间</strong>
                    <div className="dh-pills">
                        {days.map((name, i) => (
                            <button key={name} aria-pressed={value(p, "period") === i} onClick={() => change({ period: i ? String(i) : "", date: i ? p.get("date") || today : "" })}>
                                {name}
                            </button>
                        ))}
                        <HotDate today={today} date={p.get("date") || ""} onChange={(date) => change({ date, period: date ? p.get("period") || "1" : "" })} />
                    </div>
                </div>
                <div className="dh-row">
                    <strong>数据筛选</strong>
                    <div className="dh-pills dh-fields">
                        {ranges.map(([key, name, ...bounds]) => (
                            <HotChoice
                                key={key}
                                name={name}
                                metric
                                icon={{ fans: Users, plays: Play, likes: Heart, rate: Percent, duration: Clock3 }[key]}
                                value={value(p, key)}
                                onChange={(n) => change({ [key]: n ? String(n) : "" })}
                                choices={["不限", ...bounds.map((n, i) => rangeText(key, n, bounds[i + 1]))]}
                            />
                        ))}
                    </div>
                </div>
            </section>
            <div className="dh-summary">
                <div>
                    <b>{total}</b> 条作品 <small>按标题、标签及分类匹配 · 作品已去重</small>
                </div>
                <HotChoice name="排序" icon={ArrowDownWideNarrow} value={value(p, "order")} choices={orders} onChange={(n) => change({ order: n ? String(n) : "" })} />
            </div>
        </>
    );
}
