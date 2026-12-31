package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"

	"yingce/backend/internal/database"
	"yingce/backend/internal/migrationguard"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
)

// 此命令把“单条系统渠道线路驱动、但尚未绑定来源”的前台模型规范为系统渠道投影。
// 保留产品名称、排序、说明和旧 ID 映射；能力、默认参数、路由和价格统一从系统模型生成。
type sourcePlan struct {
	logicalModel model.LogicalModel
	source       model.ChannelModel
}

func main() {
	apply := flag.Bool("apply", false, "将符合条件的前台模型改为系统渠道模型驱动")
	flag.Parse()

	db, err := database.Open(database.Config{Driver: "postgres", DSN: os.Getenv("DATABASE_URL"), DataDir: os.Getenv("CANVAS_BACKEND_DATA_DIR")})
	if err != nil {
		log.Fatal(err)
	}
	if db.Dialector.Name() != "postgres" {
		log.Fatal("前台模型目录刷新只允许连接 PostgreSQL")
	}
	if err := database.ConfigurePool(db); err != nil {
		log.Fatal(err)
	}
	if err := database.MigrateSchema(db); err != nil {
		log.Fatal(err)
	}

	repo := repository.New(db)
	plans, err := buildPlans(repo)
	if err != nil {
		log.Fatal(err)
	}
	for _, plan := range plans {
		log.Printf("%s: 当前前台模型=%s，系统模型=%s，协议=%s", plan.logicalModel.Code, plan.logicalModel.ID, plan.source.ModelKey, plan.source.Protocol)
	}
	if !*apply {
		log.Print("dry-run 完成；确认后使用 --apply 写入。未匹配单条系统线路的前台模型不会被修改")
		return
	}
	ids := make([]string, 0, len(plans))
	for _, plan := range plans {
		ids = append(ids, plan.logicalModel.ID)
	}
	if err := migrationguard.EnsureNoActiveTasks(db, ids); err != nil {
		log.Fatalf("存在 queued 或 running 前台模型任务，拒绝刷新：%v", err)
	}
	actor, err := migrationguard.MigrationAdmin(db)
	if err != nil {
		log.Fatal(err)
	}
	svc := service.New(repo, os.Getenv("CANVAS_BACKEND_DATA_DIR"))
	for _, plan := range plans {
		legacyModelIDs, err := migrationguard.DecodeLegacyModelIDs(plan.logicalModel.LegacyModelIDsJSON)
		if err != nil {
			log.Fatalf("解析前台模型 %s 的旧 ID 映射：%v", plan.logicalModel.Code, err)
		}
		if _, err := svc.SaveAdminLogicalModel(actor, plan.logicalModel.ID, service.LogicalModelRequest{
			Code:                 plan.logicalModel.Code,
			Name:                 plan.logicalModel.Name,
			Icon:                 plan.logicalModel.Icon,
			Description:          plan.logicalModel.Description,
			Capability:           plan.source.Capability,
			Enabled:              plan.logicalModel.Enabled,
			SortOrder:            plan.logicalModel.SortOrder,
			LegacyModelIDs:       legacyModelIDs,
			SourceChannelModelID: plan.source.ID,
		}); err != nil {
			log.Fatalf("刷新前台模型 %s 失败：%v", plan.logicalModel.Code, err)
		}
		log.Printf("已刷新前台模型：%s", plan.logicalModel.Code)
	}
	log.Print("前台模型目录刷新完成：能力、默认参数、路线和价格均以系统渠道模型为准")
}

func buildPlans(repo *repository.Repository) ([]sourcePlan, error) {
	items, err := repo.LogicalModels(false)
	if err != nil {
		return nil, err
	}
	plans := make([]sourcePlan, 0)
	for _, item := range items {
		if strings.TrimSpace(item.SourceChannelModelID) != "" {
			continue
		}
		graph, graphErr := repo.LogicalModelGraph(item.ID, false)
		if graphErr != nil {
			return nil, fmt.Errorf("读取前台模型 %s 的当前线路：%w", item.Code, graphErr)
		}
		if graph.Revision == nil || len(graph.Routes) != 1 || len(graph.ChannelModels) != 1 {
			return nil, fmt.Errorf("前台模型 %s 不是单条有效系统线路，拒绝自动改写", item.Code)
		}
		route := graph.Routes[0]
		source := graph.ChannelModels[0]
		if route.ChannelModelID != source.ID {
			return nil, fmt.Errorf("前台模型 %s 的当前线路与系统模型不一致", item.Code)
		}
		channel, channelErr := repo.AdminSystemChannel(source.ChannelID)
		if channelErr != nil {
			return nil, fmt.Errorf("前台模型 %s 的线路不是系统渠道：%w", item.Code, channelErr)
		}
		if !channel.Enabled || !source.Enabled || !source.PriceConfigured {
			return nil, fmt.Errorf("前台模型 %s 的系统模型未启用或未配置价格", item.Code)
		}
		plans = append(plans, sourcePlan{logicalModel: item, source: source})
	}
	sort.Slice(plans, func(i, j int) bool {
		return plans[i].logicalModel.Code < plans[j].logicalModel.Code
	})
	for index := range plans {
		if _, err := migrationguard.DecodeLegacyModelIDs(plans[index].logicalModel.LegacyModelIDsJSON); err != nil {
			return nil, fmt.Errorf("解析前台模型 %s 的旧 ID 映射：%w", plans[index].logicalModel.Code, err)
		}
	}
	return plans, nil
}
