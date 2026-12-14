package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"yingce/backend/internal/model"
)

const sandEndpoint = "https://api.sandbase.ai/v1/api/douyin/billboard/hot-total-video-list"

func sandKey() string { return strings.TrimSpace(os.Getenv("SANDBASE_API_KEY")) }

var sandHTTP = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// These local boards use the documented keyword filter, never vendor subtype IDs.
var commerceKeywords = map[int]string{1006: "好物推荐", 1007: "好物测评", 1008: "好物开箱"}

// Local subject boards rotate three explicit keywords per depth.
var subjectBoards = map[int][4]string{
	1101: {"服饰内衣", "羽绒服", "女装", "内衣"},
	1102: {"鞋靴箱包", "运动鞋", "包包", "靴子"},
	1103: {"食品饮料", "零食", "饮料", "咖啡"},
	1104: {"美妆护肤", "护肤", "口红", "彩妆"},
	1105: {"运动户外", "篮球鞋", "露营装备", "冲锋衣"},
	1106: {"日用百货", "日用百货", "厨房好物", "清洁好物"},
	1107: {"家居家纺", "床上用品", "家居好物", "被子"},
	1108: {"母婴用品", "母婴好物", "奶粉", "纸尿裤"},
	1109: {"医疗保健", "血压计", "保健品", "医疗器械"},
	1110: {"3C数码", "蓝牙耳机", "数码好物", "充电宝"},
	1111: {"厨卫家电", "空气炸锅", "油烟机", "冰箱"},
	1112: {"家具建材", "沙发", "家具", "瓷砖"},
	1113: {"珠宝饰品", "手镯", "项链", "珠宝"},
	1114: {"玩具乐器", "玩具", "积木", "吉他"},
	1115: {"图书教育", "绘本", "图书", "教辅"},
	1116: {"礼品文创", "礼盒", "文创", "文具"},
	1117: {"生鲜蔬果", "水果", "海鲜", "生鲜"},
	1118: {"鲜花绿植", "鲜花", "绿植", "盆栽"},
	1119: {"宠物用品", "猫粮", "宠物用品", "狗粮"},
	1120: {"汽配摩托", "车载好物", "汽车用品", "摩托车"},
	1121: {"钟表配饰", "手表", "眼镜", "发饰"},
	1122: {"本地生活", "团购", "探店", "酒店"},
	1123: {"二手商品", "二手手机", "二手车", "二手相机"},
	1124: {"奢侈品", "奢侈品", "中古包", "二奢"},
	1125: {"原料包装", "包装盒", "包装袋", "包装设计"},
	1126: {"篮球", "篮球", "篮球装备", "篮球鞋"},
	1009: {"AI短剧带货", "AI短剧带货", "AI带货短剧", "AI剧情带货"},
}

func dySource(board, page int) (subtype int, keyword string, depth int) {
	if group, ok := subjectBoards[board]; ok {
		return 1001, group[1+(page-1)%3], 1 + (page-1)/3
	}
	if kw := commerceKeywords[board]; kw != "" {
		return 1001, kw, page
	}
	return board, "", page
}
func fetchDouyin(ctx context.Context, board, page int) ([]model.DouyinVideo, bool, error) {
	subtype, keyword, depth := dySource(board, page)
	body, _ := json.Marshal(map[string]any{"page": depth, "page_size": 50, "sub_type": subtype, "tags": []string{}, "keyword": keyword})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sandEndpoint, bytes.NewReader(body))
	if err != nil {
		return nil, false, errors.New("请求配置异常")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+sandKey())
	res, err := sandHTTP.Do(req)
	if err != nil {
		return nil, false, errors.New("连接 SandBase 失败或超时")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, false, fmt.Errorf("SandBase HTTP %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 5<<20))
	if err != nil {
		return nil, false, errors.New("读取响应失败")
	}
	return parseDouyin(data, board, page)
}

type sandOutput struct {
	Code *int
	Data struct {
		Objs []struct {
			model.DouyinVideo
			URL string `json:"item_url"`
		}
		Page struct {
			Page, Total int
			Size        int `json:"page_size"`
		}
	}
}

var douyinID = regexp.MustCompile("^[0-9]{1,32}$")

func douyinMedia(raw string, video bool) string {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	h := u.Hostname()
	if video {
		if strings.HasSuffix(h, ".douyinvod.com") {
			return raw
		}
		return ""
	}
	for _, domain := range []string{".douyinpic.com", ".byteimg.com", ".douyin.com", ".douyinstatic.com", ".pstatp.com"} {
		if strings.HasSuffix(h, domain) {
			return raw
		}
	}
	return ""
}

var douyinTag = regexp.MustCompile("#([\\p{Han}A-Za-z0-9_]+)")

func douyinIndustry(title string) (string, string) {
	// Only classify explicit caption hashtags. Never infer a provider category.
	for _, m := range douyinTag.FindAllStringSubmatch(title, -1) {
		for _, g := range []string{"宠物 萌宠 猫咪 狗狗 养猫 养狗 猫粮 狗粮", "美妆 化妆 彩妆 护肤 口红 底妆", "食品 美食 零食 饮料 生鲜", "数码 手机 电脑 耳机 相机", "家居 家具 家装 装修 收纳", "服装 穿搭 女装 男装 童装 服饰", "母婴 育儿 宝宝 婴儿 亲子 奶粉 婴儿车", "其他 汽车 旅行 运动 音乐 舞蹈 影视 游戏 教育"} {
			labels := strings.Fields(g)
			for _, label := range labels {
				if m[1] == label {
					return labels[0], m[0]
				}
			}
		}
	}
	return "未分类", ""
}
func parseDouyin(raw []byte, board, page int) ([]model.DouyinVideo, bool, error) {
	var env struct {
		Outputs []struct{ Data sandOutput }
		Code    *int
	}
	if json.Unmarshal(raw, &env) != nil {
		return nil, false, errors.New("SandBase 响应格式异常")
	}
	if env.Code != nil && *env.Code != 0 && *env.Code != 200 {
		return nil, false, fmt.Errorf("SandBase code %d", *env.Code)
	}
	if len(env.Outputs) != 1 || env.Outputs[0].Data.Code == nil {
		return nil, false, errors.New("缺少 outputs 或业务状态")
	}
	out := env.Outputs[0].Data
	if *out.Code != 0 {
		return nil, false, fmt.Errorf("榜单业务错误 %d", *out.Code)
	}
	p := out.Data.Page
	_, kw, depth := dySource(board, page)
	if p.Page != depth || p.Size < 1 || p.Size > 50 || len(out.Data.Objs) == 0 || len(out.Data.Objs) > p.Size {
		return nil, false, errors.New("榜单为空或分页异常，保留上次结果")
	}
	rows := make([]model.DouyinVideo, 0, p.Size)
	for i, item := range out.Data.Objs {
		v := item.DouyinVideo
		if !douyinID.MatchString(v.ID) {
			return nil, false, errors.New("视频编号无效")
		}
		if kw != "" && !strings.Contains(strings.ToLower(v.Title), strings.ToLower(kw)) {
			continue
		}
		v.Board = board
		v.Rank = (page-1)*p.Size + i + 1
		v.Collected = time.Now().Unix()
		v.Industry, v.Tag = douyinIndustry(v.Title)
		if g, ok := subjectBoards[board]; ok {
			v.Industry = g[0]
			v.Tag = kw
		}
		v.VideoURL = douyinMedia(item.URL, true)
		v.Cover = douyinMedia(v.Cover, false)
		v.Avatar = douyinMedia(v.Avatar, false)
		rows = append(rows, v)
	}
	if len(rows) == 0 {
		return nil, false, errors.New("本页未匹配带货关键词，保留上次榜单")
	}
	return rows, subjectBoards[board][0] != "" || page*p.Size < p.Total, nil
}
