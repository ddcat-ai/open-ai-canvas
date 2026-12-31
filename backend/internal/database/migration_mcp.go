package database

import (
	"yingce/backend/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func migrateAgentMCP(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.MCPServerTemplate{}, &model.MCPConnection{}, &model.MCPToolExecution{}); err != nil {
		return err
	}
	// These are installable configuration templates, not pre-authorized services.
	// A connection must be configured, tested, and granted tools before use.
	for _, row := range []model.MCPServerTemplate{
		{ID: "builtin-github", Published: true, Definition: `{"name":"GitHub","description":"连接 GitHub 官方远端 MCP。请提供具备所需仓库权限的访问令牌，检测后选择允许工具。","homepage":"https://github.com/github/github-mcp-server","transport":"streamable_http","serverUrl":"https://api.githubcopilot.com/mcp/","headers":{"Authorization":"Bearer {{token}}"},"parameters":[{"name":"token","label":"GitHub 访问令牌","description":"仅在服务端加密保存。令牌权限决定可访问的仓库。","type":"secret","required":true}],"published":true}`},
		{ID: "builtin-feishu", Published: true, Definition: `{"name":"飞书 MCP","description":"连接你部署的飞书官方 MCP HTTP 服务。应用凭证在 MCP 服务端配置；这里填写远端地址与网关令牌。接收飞书消息和每日定时任务需另行配置。","homepage":"https://github.com/larksuite/lark-openapi-mcp","transport":"streamable_http","serverUrl":"","headers":{"Authorization":"Bearer {{token}}"},"parameters":[{"name":"token","label":"MCP 网关访问令牌","description":"受保护的 MCP 服务所需访问令牌；无需认证的服务可留空。","type":"secret","required":false}],"published":true}`},
	} {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return err
		}
	}
	return nil
}

func seedCreativeMCPMarketTemplates(tx *gorm.DB) error {
	templates := []model.MCPServerTemplate{
		{ID: "builtin-exa", Published: true, Definition: `{
			"name": "Exa 联网检索",
			"description": "查找选题和时代背景资料，读取原文并保留出处。建议只授权网页搜索和网页读取。",
			"homepage": "https://exa.ai/docs/get-started/exa-mcp",
			"transport": "streamable_http", "serverUrl": "https://mcp.exa.ai/mcp",
			"headers": {"x-api-key": "{{apiKey}}"},
			"parameters": [{"name":"apiKey","label":"Exa API Key","description":"可留空使用限流的匿名检索；填写后使用自己的 Exa 额度。","type":"secret","required":false}],
			"published": true
		}`},
		{ID: "builtin-va-collections", Published: true, Definition: `{
			"name": "V&A 博物馆馆藏",
			"description": "按年代查找服装、家具和道具馆藏，为分镜和美术提供实物参考。馆方服务处于试验阶段，无需凭据；如要在成片中用图，请核对该图的授权。",
			"homepage": "https://developers.vam.ac.uk/ai/news/2025/11/mcp-server-trial/",
			"transport": "streamable_http", "serverUrl": "https://mcp.vam.ac.uk/mcp",
			"headers": {}, "parameters": [], "published": true
		}`},
		{ID: "builtin-brollvia", Published: true, Definition: `{
			"name": "Brollvia 视频素材",
			"description": "按关键词或相似画面找空镜、转场和补充镜头。建议只授权素材搜索，不开放下载或提交整份剧本；成片使用须符合素材许可。",
			"homepage": "https://brollvia.com/mcp",
			"transport": "streamable_http", "serverUrl": "https://brollvia.com/mcp",
			"headers": {"Authorization": "Bearer {{token}}"},
			"parameters": [{"name":"token","label":"Brollvia API Key","description":"请使用只授予 read 权限的密钥。","type":"secret","required":true}],
			"published": true
		}`},
		{ID: "builtin-mapbox", Published: true, Definition: `{
			"name": "Mapbox 地点与路线",
			"description": "查找候选取景地，比较场地之间的路线与转场距离。建议只授权地点和路线查询；调用可能计入 Mapbox 账户费用。",
			"homepage": "https://github.com/mapbox/mcp-server/blob/main/docs/hosted-mcp-guide.md",
			"transport": "streamable_http", "serverUrl": "https://mcp.mapbox.com/mcp",
			"headers": {"Authorization": "Bearer {{token}}"},
			"parameters": [{"name":"token","label":"Mapbox 访问令牌","description":"填写自己的 Mapbox access token，不含 Bearer 前缀。","type":"secret","required":true}],
			"published": true
		}`},
	}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).Create(&templates).Error
}
