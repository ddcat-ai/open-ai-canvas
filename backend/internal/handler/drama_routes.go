package handler

import (
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"
	"yingce/backend/internal/model"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// dramaRoute 统一短剧接口的鉴权、请求体上限和响应封装；业务校验与归属检查全部在 service 内完成。
func dramaRoute(svc *service.Service, bodyLimit int64, fn func(c *gin.Context, userID string) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		if bodyLimit > 0 {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, bodyLimit)
		}
		data, err := fn(c, user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, data)
	}
}

// streamDramaArchive 在校验通过后才写响应头；写出中断（用户取消、存储读取失败）只记录日志，响应已开始无法再改状态码。
func streamDramaArchive(c *gin.Context, svc *service.Service, userID string, archive *service.DramaArchive) {
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": archive.FileName}))
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)
	c.Writer.Flush()
	if err := svc.WriteDramaArchive(c.Request.Context(), userID, archive, c.Writer); err != nil {
		slog.Warn("drama archive download interrupted", "error", err)
	}
}

func bindDramaJSON(c *gin.Context, target any) error {
	if err := c.ShouldBindJSON(target); err != nil {
		return service.BadAuthRequest("请求格式错误")
	}
	return nil
}

func dramaSegmentIndex(c *gin.Context) (int, error) {
	index, err := strconv.Atoi(c.Param("index"))
	if err != nil || index < 0 {
		return 0, service.BadAuthRequest("剧情段序号无效")
	}
	return index, nil
}

func registerDramaRoutes(r *gin.RouterGroup, svc *service.Service) {
	registerDramaSettingsPresetRoutes(r, svc)
	r.GET("/dramas", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		page, err := parsePositiveQueryInt(c.Query("page"), 1)
		if err != nil {
			return nil, service.BadAuthRequest("页码无效")
		}
		pageSize, err := parsePositiveQueryInt(c.Query("pageSize"), 24)
		if err != nil || pageSize > 100 {
			return nil, service.BadAuthRequest("每页数量无效")
		}
		return svc.ListDramas(userID, service.DramaListRequest{Page: page, PageSize: pageSize, Query: c.Query("q"), Status: c.Query("status")})
	}))
	r.GET("/dramas/asset-schemes", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaAssetSchemes(), nil
	}))
	r.GET("/dramas/models", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaModelCatalog(userID)
	}))
	r.POST("/dramas/estimate", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		req := service.NewDramaEstimateRequest()
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.EstimateDrama(userID, req)
	}))
	// 小说正文随创建请求一次提交；600 万字 UTF-8 约 18MB，留出 JSON 转义余量。保存草稿时还带一份原始正文，上限翻倍。
	r.POST("/dramas", dramaRoute(svc, 64<<20, func(c *gin.Context, userID string) (any, error) {
		preset, err := svc.RecommendedDramaSettingsPreset(userID)
		if err != nil {
			return nil, err
		}
		req := preset.NewCreationRequest()
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.CreateDrama(userID, req)
	}))
	// 草稿：读取创建页表单，或整体替换（start=true 时替换后直接开工）；请求体同创建，另带一份原始正文。
	r.GET("/dramas/:id/draft", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaDraft(userID, c.Param("id"))
	}))
	r.PUT("/dramas/:id/draft", dramaRoute(svc, 64<<20, func(c *gin.Context, userID string) (any, error) {
		var req service.CreateDramaRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.SaveDramaDraft(userID, c.Param("id"), req)
	}))
	r.DELETE("/dramas/:id", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return gin.H{"deleted": true}, svc.DeleteDrama(userID, c.Param("id"))
	}))
	r.GET("/dramas/:id", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaSummary(userID, c.Param("id"))
	}))
	r.PATCH("/dramas/:id/settings", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.UpdateDramaSettingsRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.UpdateDramaSettings(userID, c.Param("id"), req)
	}))
	r.POST("/dramas/:id/start", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.SetDramaRunning(userID, c.Param("id"), true)
	}))
	r.POST("/dramas/:id/pause", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.SetDramaRunning(userID, c.Param("id"), false)
	}))
	r.POST("/dramas/:id/retry-failed", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.RetryFailedDrama(userID, c.Param("id"), "all")
	}))
	r.POST("/dramas/:id/retry-failed/:scope", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.RetryFailedDrama(userID, c.Param("id"), c.Param("scope"))
	}))
	r.GET("/dramas/:id/jobs", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		limit, err := parsePositiveQueryInt(c.Query("limit"), 60)
		if err != nil {
			return nil, service.BadAuthRequest("数量无效")
		}
		jobs, err := svc.DramaJobs(userID, c.Param("id"), limit)
		return gin.H{"jobs": jobs}, err
	}))
	r.POST("/dramas/:id/media/release", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.ReleaseDramaMediaRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.ReleaseDramaMedia(userID, c.Param("id"), req)
	}))
	r.GET("/dramas/:id/jobs/:jobId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaJobDetail(userID, c.Param("id"), c.Param("jobId"))
	}))
	r.POST("/dramas/:id/jobs/:jobId/cancel", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.CancelDramaJob(userID, c.Param("id"), c.Param("jobId"))
	}))
	r.POST("/dramas/:id/cast/regenerate-all", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.RegenerateDramaCastsRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.RegenerateDramaCasts(userID, c.Param("id"), req)
	}))
	r.GET("/dramas/:id/chapters", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		chapters, err := svc.DramaChapterOutline(userID, c.Param("id"))
		return gin.H{"chapters": chapters}, err
	}))
	// 章节 ID 列表上限 3000 个，每个 36 字符加 JSON 引号与逗号。
	r.POST("/dramas/:id/chapters/produce", dramaRoute(svc, 256<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.ProduceDramaChaptersRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.ProduceDramaChapters(userID, c.Param("id"), req)
	}))
	r.GET("/dramas/:id/chapters/:chapterId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		chapter, err := svc.DramaChapter(userID, c.Param("id"), c.Param("chapterId"))
		return gin.H{"chapter": chapter}, err
	}))
	r.PATCH("/dramas/:id/chapters/:chapterId", dramaRoute(svc, 1<<20, func(c *gin.Context, userID string) (any, error) {
		var req service.UpdateDramaChapterRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		chapter, err := svc.UpdateDramaChapter(userID, c.Param("id"), c.Param("chapterId"), req)
		return gin.H{"chapter": chapter}, err
	}))
	// 逐集追加或插到某一集前后：单集原文上限 1.2 万字，UTF-8 加 JSON 转义留足余量。
	r.POST("/dramas/:id/episodes", dramaRoute(svc, 1<<20, func(c *gin.Context, userID string) (any, error) {
		var req service.AddDramaEpisodeRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.AddDramaEpisode(userID, c.Param("id"), req)
	}))
	r.GET("/dramas/:id/episodes/:episodeId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaEpisodeDetail(userID, c.Param("id"), c.Param("episodeId"))
	}))
	// confirm 是用户输入的确认文字；本集生成过视频时必须是“第 N 集”。
	r.DELETE("/dramas/:id/episodes/:episodeId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return gin.H{"deleted": true}, svc.DeleteDramaEpisode(userID, c.Param("id"), c.Param("episodeId"), c.Query("confirm"))
	}))
	r.PATCH("/dramas/:id/episodes/:episodeId", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.UpdateDramaEpisodeRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		episode, err := svc.UpdateDramaEpisode(userID, c.Param("id"), c.Param("episodeId"), req)
		return gin.H{"episode": episode}, err
	}))
	r.POST("/dramas/:id/episodes/:episodeId/approve", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.ApproveDramaEpisodeRequest
		if c.Request.ContentLength != 0 {
			if err := bindDramaJSON(c, &req); err != nil {
				return nil, err
			}
		}
		return svc.ApproveDramaEpisode(userID, c.Param("id"), c.Param("episodeId"), req)
	}))
	r.POST("/dramas/:id/episodes/:episodeId/rescript", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.RescriptDramaEpisode(userID, c.Param("id"), c.Param("episodeId"))
	}))
	r.POST("/dramas/:id/episodes/:episodeId/rewrite", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.RewriteDramaEpisodeRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.RewriteDramaEpisode(userID, c.Param("id"), c.Param("episodeId"), req)
	}))
	r.PUT("/dramas/:id/episodes/:episodeId/final", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.SaveDramaFinalRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.SaveDramaFinal(userID, c.Param("id"), c.Param("episodeId"), req)
	}))
	r.POST("/dramas/:id/episodes/:episodeId/segments/generate", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.GenerateDramaSegmentsRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.GenerateDramaSegments(userID, c.Param("id"), c.Param("episodeId"), req)
	}))
	r.POST("/dramas/:id/episodes/:episodeId/segments/prompts", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.GenerateDramaSegmentsRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.RequestDramaSegmentPrompts(userID, c.Param("id"), c.Param("episodeId"), req)
	}))
	r.POST("/dramas/:id/episodes/:episodeId/segments/:index/reprocess", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		index, err := dramaSegmentIndex(c)
		if err != nil {
			return nil, err
		}
		return svc.ReprocessDramaSegmentVideo(userID, c.Param("id"), c.Param("episodeId"), index)
	}))
	r.PATCH("/dramas/:id/episodes/:episodeId/segments/:index", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		index, err := dramaSegmentIndex(c)
		if err != nil {
			return nil, err
		}
		var req service.UpdateDramaSegmentRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return gin.H{"saved": true}, svc.UpdateDramaSegment(userID, c.Param("id"), c.Param("episodeId"), index, req)
	}))
	// 把精修画布上的视频采用为本段当前视频：默认只换本段，cascade 时后续已生成的段重新排队。
	r.PUT("/dramas/:id/episodes/:episodeId/segments/:index/video", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		index, err := dramaSegmentIndex(c)
		if err != nil {
			return nil, err
		}
		var req service.AdoptDramaSegmentVideoRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.AdoptDramaSegmentVideo(userID, c.Param("id"), c.Param("episodeId"), index, req)
	}))
	// 把本段历史视频版本设为当前：只换本段当前视频，不新建版本、不级联后续段。
	r.PUT("/dramas/:id/episodes/:episodeId/segments/:index/current-take", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		index, err := dramaSegmentIndex(c)
		if err != nil {
			return nil, err
		}
		var req service.RestoreDramaSegmentTakeRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.RestoreDramaSegmentTake(userID, c.Param("id"), c.Param("episodeId"), index, req)
	}))
	// 作品的精修画布：返回最近使用的关联画布，没有时由前端新建。
	r.GET("/dramas/:id/canvas", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaCanvas(userID, c.Param("id"))
	}))
	// 为投送到画布的短剧媒体登记素材记录（只建入口，不复制媒体）。
	r.POST("/dramas/:id/canvas-assets", dramaRoute(svc, 32<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.DramaCanvasAssetsRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.DramaCanvasAssets(userID, c.Param("id"), req)
	}))
	// 产物版本：kind=cast|video|final，ownerId 为设定、剧情段或集 ID。
	r.GET("/dramas/:id/takes", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaTakes(userID, c.Param("id"), c.Query("ownerId"), c.Query("kind"))
	}))
	r.PATCH("/dramas/:id/shots/:shotId", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.UpdateDramaShotRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		shot, err := svc.UpdateDramaShot(userID, c.Param("id"), c.Param("shotId"), req)
		return gin.H{"shot": shot}, err
	}))
	r.POST("/dramas/:id/shots/:shotId/insert", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.InsertDramaShotRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		shot, err := svc.InsertDramaShot(userID, c.Param("id"), c.Param("shotId"), req)
		return gin.H{"shot": shot}, err
	}))
	r.POST("/dramas/:id/episodes/:episodeId/jianying-draft/preview", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.DramaJianyingDraftRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		c.Header("Cache-Control", "private, no-store")
		return svc.PreviewDramaJianyingDraft(userID, c.Param("id"), c.Param("episodeId"), req)
	}))
	// 导出剪映草稿：表单字段 draftRoot 是用户本机的剪映草稿目录，captions=1 时附带台词字幕轨。
	// 用表单 POST 而不是 GET，避免本机路径进入访问日志与浏览器历史。
	r.POST("/dramas/:id/episodes/:episodeId/jianying-draft", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
		archive, err := svc.PrepareDramaJianyingDraft(user.ID, c.Param("id"), c.Param("episodeId"), service.DramaJianyingDraftRequest{DraftRoot: c.PostForm("draftRoot"), Captions: c.PostForm("captions") == "1", Revision: c.PostForm("revision"), AllowIncomplete: c.PostForm("allowIncomplete") == "1", AllowStale: c.PostForm("allowStale") == "1"})
		if err != nil {
			failService(c, err)
			return
		}
		streamDramaArchive(c, svc, user.ID, archive)
	}))
	// 打包资产：表单字段 episodeId 可重复，media=1 打包媒体文件，prompts=1 打包提示词。
	r.POST("/dramas/:id/asset-package", withUser(svc, func(c *gin.Context, user *model.User) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		archive, err := svc.PrepareDramaAssetPackage(user.ID, c.Param("id"), service.DramaAssetPackageRequest{EpisodeIDs: c.PostFormArray("episodeId"), Media: c.PostForm("media") == "1", Prompts: c.PostForm("prompts") == "1"})
		if err != nil {
			failService(c, err)
			return
		}
		streamDramaArchive(c, svc, user.ID, archive)
	}))
	r.DELETE("/dramas/:id/shots/:shotId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		if c.Query("undo") == "1" {
			deadline, err := svc.ScheduleDramaShotDeletion(userID, c.Param("id"), c.Param("shotId"))
			return gin.H{"deleteAfter": deadline}, err
		}
		return gin.H{"deleted": true}, svc.DeleteDramaShot(userID, c.Param("id"), c.Param("shotId"))
	}))
	r.POST("/dramas/:id/shots/:shotId/undo-delete", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return gin.H{"restored": true}, svc.UndoDramaShotDeletion(userID, c.Param("id"), c.Param("shotId"))
	}))
	r.POST("/dramas/:id/episodes/:episodeId/shots", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		shot, err := svc.InsertFirstDramaShot(userID, c.Param("id"), c.Param("episodeId"))
		return gin.H{"shot": shot}, err
	}))
	r.GET("/dramas/:id/cast", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		casts, err := svc.DramaCasts(userID, c.Param("id"))
		return gin.H{"cast": casts}, err
	}))
	r.POST("/dramas/:id/cast", dramaRoute(svc, 128<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.CreateDramaCastRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		cast, err := svc.CreateDramaCast(userID, c.Param("id"), req)
		return gin.H{"cast": cast}, err
	}))
	r.POST("/dramas/:id/cast/import", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.ImportDramaCastRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.ImportDramaCast(userID, c.Param("id"), req)
	}))
	r.POST("/dramas/:id/cast/spreadsheet-import", dramaRoute(svc, 52<<20, func(c *gin.Context, userID string) (any, error) {
		header, err := c.FormFile("file")
		if err != nil {
			return nil, service.BadAuthRequest("请上传 .xlsx 资产表格文件")
		}
		if !strings.HasSuffix(strings.ToLower(strings.TrimSpace(header.Filename)), ".xlsx") {
			return nil, service.BadAuthRequest("仅支持 .xlsx 格式的资产表格")
		}
		src, err := header.Open()
		if err != nil {
			return nil, service.BadAuthRequest("无法读取上传文件")
		}
		defer src.Close()
		tmp, err := os.CreateTemp("", "drama-asset-sheet-*.xlsx")
		if err != nil {
			return nil, err
		}
		defer os.Remove(tmp.Name())
		defer tmp.Close()
		written, err := io.Copy(tmp, io.LimitReader(src, (50<<20)+1))
		if err != nil {
			return nil, err
		}
		if written == 0 || written > 50<<20 {
			return nil, service.BadAuthRequest("资产表格大小须在 1 字节至 50 MB 之间")
		}
		opts := service.DramaSpreadsheetImportOptions{
			DryRun:          c.PostForm("dryRun") == "true" || c.Query("dryRun") == "true",
			ReplaceExisting: c.PostForm("replaceExisting") == "true" || c.Query("replaceExisting") == "true",
		}
		return svc.ImportDramaCastSpreadsheet(userID, c.Param("id"), tmp, written, opts)
	}))
	r.POST("/dramas/:id/cast/:castId/image-prompt", dramaRoute(svc, 64<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.DramaCastImagePromptRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		prompt, err := svc.PreviewDramaCastImagePrompt(userID, c.Param("id"), c.Param("castId"), req)
		return gin.H{"imagePrompt": prompt}, err
	}))
	r.PATCH("/dramas/:id/cast/:castId", dramaRoute(svc, 128<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.UpdateDramaCastRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		cast, err := svc.UpdateDramaCast(userID, c.Param("id"), c.Param("castId"), req)
		return gin.H{"cast": cast}, err
	}))
	r.PUT("/dramas/:id/cast/:castId/image", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.SetDramaCastImageRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.SetDramaCastImage(userID, c.Param("id"), c.Param("castId"), req)
	}))
	r.POST("/dramas/:id/cast/:castId/looks", dramaRoute(svc, 128<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.DramaCastLookRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.AddDramaCastLook(userID, c.Param("id"), c.Param("castId"), req)
	}))
	r.PATCH("/dramas/:id/looks/:lookId", dramaRoute(svc, 128<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.DramaCastLookRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.UpdateDramaCastLook(userID, c.Param("id"), c.Param("lookId"), req)
	}))
	r.DELETE("/dramas/:id/looks/:lookId", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DeleteDramaCastLook(userID, c.Param("id"), c.Param("lookId"), c.Query("restyleSegments") == "true")
	}))
	r.PUT("/dramas/:id/cast/:castId/voice", dramaRoute(svc, 4<<10, func(c *gin.Context, userID string) (any, error) {
		var req service.SetDramaCastVoiceRequest
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.SetDramaCastVoice(userID, c.Param("id"), c.Param("castId"), req, false)
	}))
	r.DELETE("/dramas/:id/cast/:castId/voice", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		req := service.SetDramaCastVoiceRequest{RestyleSegments: c.Query("restyleSegments") == "true"}
		return svc.SetDramaCastVoice(userID, c.Param("id"), c.Param("castId"), req, true)
	}))
	r.GET("/dramas/:id/cast/:castId/impact", dramaRoute(svc, 0, func(c *gin.Context, userID string) (any, error) {
		return svc.DramaCastImpact(userID, c.Param("id"), c.Param("castId"))
	}))
	r.POST("/dramas/:id/cast/:castId/regenerate", dramaRoute(svc, 16<<10, func(c *gin.Context, userID string) (any, error) {
		var req struct {
			RestyleSegments bool `json:"restyleSegments"`
		}
		if err := bindDramaJSON(c, &req); err != nil {
			return nil, err
		}
		return svc.RegenerateDramaCast(userID, c.Param("id"), c.Param("castId"), req.RestyleSegments)
	}))
}
