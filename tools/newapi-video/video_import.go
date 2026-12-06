package controller

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const videoPlugin = "yingce-video"
const videoRouter = "yingce-video-router"
const videoExpression = `tier("video", u("sale"))`

func hasVideoAliasPrice(name string) bool {
	target, found := model.ResolveTaskModelAlias(jsplugin.DefaultRegistry.Generation(), name)
	if !found || target.PluginKey != videoPlugin || target.Declared != videoRouter {
		return false
	}
	expression, _, configured := billing_setting.ResolveTaskBillingExpr(videoPlugin, name, target.Declared)
	return configured && expression == videoExpression
}

type videoSource struct{ origin, endpoint string }

var videoSources = map[string]videoSource{
	"yx":    {"https://yuxibox.xyz", "video"},
	"bobby": {"https://newapi.bobby707.xyz", "openai-video"},
}

type videoRow = model.PublishedVideo

type videoMetadata struct {
	Icon        string `json:"icon"`
	Description string `json:"description"`
}

type videoCatalogRow struct {
	videoMetadata
	ID    string             `json:"id"`
	Unit  string             `json:"unit"`
	Costs map[string]float64 `json:"costs"`
	Issue string             `json:"issue,omitempty"`
}

var tierBranch = regexp.MustCompile(`^(?:(?:u\("billing_period"\) == "(peak|off_peak)" && )?u\("resolution"\) == "([0-9]+p|[24]k|standard)" \? )?tier\("(base|(?:(?:peak|off_peak)·)?(?:[0-9]+p|[24]k|standard|other))", (?:u\("(seconds|video_count)"\) \* )?([0-9]+(?:\.[0-9]+)?)\)$`)

func videoTariff(id, expr string) videoCatalogRow {
	unknown := videoCatalogRow{ID: id, Issue: "计价公式暂不支持，请核对上游目录"}
	row := videoCatalogRow{ID: id, Costs: map[string]float64{}}
	branches := strings.Split(expr, " : ")
	for index, branch := range branches {
		match := tierBranch.FindStringSubmatch(branch)
		if match == nil || (match[2] == "") != (index == len(branches)-1) {
			return unknown
		}
		label := match[2]
		if match[1] != "" {
			label = match[1] + "·" + label
		}
		if label != "" && label != match[3] {
			return unknown
		}
		price, err := strconv.ParseFloat(match[5], 64)
		if err != nil {
			return unknown
		}
		if price == 0 {
			continue
		}
		unit := "task"
		if match[4] == "seconds" {
			unit = "second"
		}
		if row.Unit != "" && row.Unit != unit {
			return unknown
		}
		row.Unit = unit
		if _, duplicate := row.Costs[match[3]]; duplicate {
			return unknown
		}
		row.Costs[match[3]] = price
	}
	if len(row.Costs) == 0 {
		return unknown
	}
	return row
}

func videoGET(ctx context.Context, url, key string, result any) error {
	client := http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("upstream %s: HTTP %d", req.URL.Path, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	return common.Unmarshal(body, result)
}

func videoCatalog(ctx context.Context, source videoSource, channel *model.Channel) ([]videoCatalogRow, error) {
	var feed struct {
		Success bool
		Vendors []struct {
			ID   int
			Icon string
		}
		Data []struct {
			videoMetadata
			VendorID  int      `json:"vendor_id"`
			Name      string   `json:"model_name"`
			Endpoints []string `json:"supported_endpoint_types"`
			Expr      string   `json:"billing_expr"`
		}
	}
	if err := videoGET(ctx, source.origin+"/api/pricing", "", &feed); err != nil {
		return nil, err
	}
	if !feed.Success {
		return nil, errors.New("upstream catalog rejected request")
	}
	available := map[string]bool{}
	if channel != nil {
		key, _, keyErr := channel.GetNextEnabledKey()
		if keyErr != nil || key == "" {
			return nil, errors.New("渠道缺少可用 API Key")
		}
		var models struct{ Data []struct{ ID string } }
		if err := videoGET(ctx, source.origin+"/v1/models", key, &models); err != nil {
			return nil, err
		}
		if models.Data == nil {
			return nil, errors.New("invalid upstream model list")
		}
		for _, item := range models.Data {
			available[item.ID] = true
		}
	}
	rows := []videoCatalogRow{}
	seen := map[string]bool{}
	vendorIcons := map[int]string{}
	for _, vendor := range feed.Vendors {
		vendorIcons[vendor.ID] = vendor.Icon
	}
	for _, item := range feed.Data {
		if !slices.Contains(item.Endpoints, source.endpoint) || (channel != nil && !available[item.Name]) {
			continue
		}
		if item.Name == "" || seen[item.Name] {
			return nil, errors.New("invalid or duplicate upstream model ID")
		}
		seen[item.Name] = true
		row := videoTariff(item.Name, item.Expr)
		row.videoMetadata = item.videoMetadata
		if row.Icon == "" {
			row.Icon = vendorIcons[item.VendorID]
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(left, right int) bool { return rows[left].ID < rows[right].ID })
	return rows, nil
}

func videoChannel(db *gorm.DB, id int) (*model.Channel, videoSource, error) {
	var channel model.Channel
	if err := db.First(&channel, id).Error; err != nil {
		return nil, videoSource{}, err
	}
	if channel.Type == 61 && channel.GetSetting().TaskPluginKey == videoPlugin && !channel.ChannelInfo.IsMultiKey {
		for _, source := range videoSources {
			if strings.TrimRight(channel.GetBaseURL(), "/") == source.origin {
				return &channel, source, nil
			}
		}
	}
	return nil, videoSource{}, errors.New("请选择宇熙或 Bobby 的单密钥影策视频渠道")
}

func videoRevision(channel *model.Channel, catalog []videoCatalogRow, metadata map[string]videoMetadata) string {
	var state []any
	if channel != nil {
		state = []any{channel.Id, channel.Models, channel.GetModelMapping(), channel.OtherSettings}
	}
	raw, _ := common.Marshal(append(state, catalog, metadata))
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

var videoAlias = regexp.MustCompile(`^[\pL\pN][\pL\pN._-]{0,95}$`)

func mergeVideoRows(saved, updates []videoRow, catalog []videoCatalogRow, occupied map[string]bool) ([]videoRow, error) {
	byID := map[string]videoRow{}
	current := map[string]videoCatalogRow{}
	selected := map[string]bool{}
	for _, row := range saved {
		byID[row.ID] = row
	}
	for _, row := range catalog {
		current[row.ID] = row
	}
	for _, row := range updates {
		offer, ok := current[row.ID]
		if !ok || offer.Issue != "" || selected[row.ID] || !videoAlias.MatchString(row.Alias) || row.Unit != offer.Unit || len(row.Prices) != len(offer.Costs) {
			return nil, fmt.Errorf("模型、别名或价格档位无效: %s", row.ID)
		}
		selected[row.ID] = true
		for label := range offer.Costs {
			price := row.Prices[label]
			if price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
				return nil, fmt.Errorf("无效售价: %s / %s", row.ID, label)
			}
		}
		byID[row.ID] = row
	}
	merged := make([]videoRow, 0, len(byID))
	for _, row := range byID {
		fold := strings.ToLower(row.Alias)
		if occupied[fold] {
			return nil, fmt.Errorf("别名已被占用: %s", row.Alias)
		}
		occupied[fold] = true
		merged = append(merged, row)
	}
	sort.Slice(merged, func(left, right int) bool { return merged[left].ID < merged[right].ID })
	return merged, nil
}

func VideoImport(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.Status(404)
		return
	}
	db := model.DB.WithContext(c.Request.Context())
	ch, source, err := videoChannel(db, id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	catalog, err := videoCatalog(c.Request.Context(), source, ch)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	saved, err := model.PublishedVideos(ch)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	loadMeta := func(db *gorm.DB) (map[string]videoMetadata, error) {
		var records []model.Model
		err := db.Where("model_name IN ? AND name_rule = 0", ch.GetModels()).Find(&records).Error
		result := map[string]videoMetadata{}
		for _, record := range records {
			result[record.ModelName] = videoMetadata{record.Icon, record.Description}
		}
		return result, err
	}
	if c.Request.Method == "GET" {
		metadata, err := loadMeta(db)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		common.ApiSuccess(c, gin.H{"rows": catalog, "saved": saved, "metadata": metadata, "revision": videoRevision(ch, catalog, metadata)})
		return
	}
	var request struct {
		Revision string
		Rows     []videoRow
		Metadata map[string]videoMetadata
	}
	if ch == nil || c.ShouldBindJSON(&request) != nil || len(request.Rows) == 0 {
		common.ApiError(c, errors.New("请先绑定专用视频渠道并选择模型"))
		return
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		var channels []model.Channel
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("type = ?", 61).Select("id", "models", "model_mapping", "settings", "setting", "base_url", "type", "status", "priority", "weight", "tag", "group").Order("id").Find(&channels).Error; err != nil {
			return err
		}
		var target *model.Channel
		occupied := map[string]bool{}
		var otherModels []string
		if err := tx.Model(&model.Channel{}).Where("type <> ?", 61).Pluck("models", &otherModels).Error; err != nil {
			return err
		}
		for _, models := range otherModels {
			for name := range strings.SplitSeq(models, ",") {
				occupied[strings.ToLower(name)] = true
			}
		}
		for index := range channels {
			channel := &channels[index]
			if channel.Id == ch.Id {
				target = channel
				continue
			}
			for _, name := range channel.GetModels() {
				occupied[strings.ToLower(name)] = true
			}
		}
		metadata, err := loadMeta(tx.Clauses(clause.Locking{Strength: "UPDATE"}))
		if err != nil {
			return err
		}
		if target == nil || target.Type != 61 || strings.TrimRight(target.GetBaseURL(), "/") != source.origin || target.GetSetting().TaskPluginKey != videoPlugin || videoRevision(target, catalog, metadata) != request.Revision {
			return errors.New("渠道或价格已变化，请重新拉取")
		}
		saved, err := model.PublishedVideos(target)
		if err != nil {
			return err
		}
		owned := map[string]bool{videoRouter: true}
		for _, row := range saved {
			owned[row.Alias] = true
		}
		for _, name := range target.GetModels() {
			if name != "" && !owned[name] {
				return errors.New("渠道包含非插件管理的模型，请使用独立渠道")
			}
		}
		merged, err := mergeVideoRows(saved, request.Rows, catalog, occupied)
		if err != nil {
			return err
		}
		oldNames := map[string]string{}
		for _, row := range saved {
			oldNames[row.ID] = row.Alias
		}
		for _, row := range request.Rows {
			fields, ok := request.Metadata[row.ID]
			if !ok || len(fields.Icon) > 128 || len(fields.Description) > 16384 {
				return errors.New("图标或描述无效")
			}
			oldName := oldNames[row.ID]
			if oldName != row.Alias {
				var count int64
				if err := tx.Model(&model.Model{}).Where("model_name = ?", row.Alias).Count(&count).Error; err != nil {
					return err
				}
				if count > 0 {
					return fmt.Errorf("别名已有独立模型资料: %s", row.Alias)
				}
			}
			now := common.GetTimestamp()
			if _, exists := metadata[oldName]; exists {
				if err := tx.Model(&model.Model{}).Where("model_name = ? AND name_rule = 0", oldName).Updates(map[string]any{"model_name": row.Alias, "icon": fields.Icon, "description": fields.Description, "updated_time": now, "sync_official": 0}).Error; err != nil {
					return err
				}
			} else {
				record := model.Model{ModelName: row.Alias, Icon: fields.Icon, Description: fields.Description, Status: 1, CreatedTime: now, UpdatedTime: now}
				if err := tx.Create(&record).Error; err != nil {
					return err
				}
				if err := tx.Model(&record).Update("sync_official", 0).Error; err != nil {
					return err
				}
			}
		}
		mapping := map[string]string{}
		names := []string{}
		generation := jsplugin.DefaultRegistry.Generation()
		for _, row := range merged {
			if _, taken := generation.CanonicalModel(row.Alias); taken {
				return fmt.Errorf("别名与内置模型冲突: %s", row.Alias)
			}
			expr, _, ok := billing_setting.ResolveTaskBillingExpr(videoPlugin, row.Alias, videoRouter)
			if !ok || expr != videoExpression {
				return errors.New(`请先为 yingce-video-router 配置插件价格表达式 tier("video", u("sale"))`)
			}
			mapping[row.Alias] = videoRouter
			names = append(names, row.Alias)
		}
		mapJSON, err := common.Marshal(mapping)
		if err != nil {
			return err
		}
		rowsJSON, err := common.Marshal(merged)
		if err != nil {
			return err
		}
		cfg, err := common.Marshal(map[string]string{"catalog": string(rowsJSON)})
		if err != nil {
			return err
		}
		settings := target.GetOtherSettings()
		settings.PluginConfig = cfg
		target.SetOtherSettings(settings)
		target.Models = strings.Join(names, ",")
		if err := tx.Model(target).Updates(map[string]any{"models": target.Models, "model_mapping": string(mapJSON), "settings": target.OtherSettings}).Error; err != nil {
			return err
		}
		return target.UpdateAbilities(tx)
	})
	if err != nil {
		common.ApiError(c, err)
		return
	}
	model.InitChannelCache()
	model.BumpSyncTopic(model.SyncTopicChannels)
	common.ApiSuccess(c, gin.H{"applied": len(request.Rows)})
}
