package handler

import (
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

func RegisterAdminDatabaseBackupRoutes(r *gin.RouterGroup, svc *service.Service) {
	admin := func(c *gin.Context) (*model.User, bool) {
		actor, err := currentUser(c, svc)
		if err == nil {
			err = svc.RequireAdmin(actor)
		}
		if err != nil {
			failService(c, err)
			return nil, false
		}
		return actor, true
	}
	r.GET("/admin/settings/database-backup", func(c *gin.Context) {
		actor, allowed := admin(c)
		if !allowed {
			return
		}
		result, err := svc.AdminDatabaseBackupSettings(c.Request.Context(), actor)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.PATCH("/admin/settings/database-backup", func(c *gin.Context) {
		actor, allowed := admin(c)
		if !allowed {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
		var req service.DatabaseBackupSettingRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := svc.UpdateDatabaseBackupSettings(c.Request.Context(), actor, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/admin/settings/database-backup/test-storage", func(c *gin.Context) {
		actor, allowed := admin(c)
		if !allowed {
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
		var req struct {
			Storage service.BackupStorageRequest `json:"storage"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := svc.TestDatabaseBackupStorage(c.Request.Context(), actor, req.Storage); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"ok": true})
	})
	r.POST("/admin/database-backups/key", func(c *gin.Context) {
		actor, allowed := admin(c)
		if !allowed {
			return
		}
		key, err := svc.InitializeDatabaseBackupKey(c.Request.Context(), actor)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"key": key})
	})
	r.GET("/admin/database-backups/key/download", func(c *gin.Context) {
		actor, allowed := admin(c)
		if !allowed {
			return
		}
		data, fingerprint, err := svc.DatabaseBackupKeyDownload(actor)
		if err != nil {
			failService(c, err)
			return
		}
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "yingce-database-backup-recovery-key.txt"}))
		c.Header("Content-Type", "text/plain; charset=utf-8")
		c.Header("Content-Length", strconv.Itoa(len(data)))
		written, err := c.Writer.Write(data)
		if err == nil && written == len(data) {
			if err := svc.MarkDatabaseBackupKeyExported(actor, fingerprint); err != nil {
				slog.Warn("backup recovery key export state could not be saved")
			}
		}
	})
	r.POST("/admin/database-backups", func(c *gin.Context) {
		actor, allowed := admin(c)
		if !allowed {
			return
		}
		job, err := svc.StartDatabaseBackup(c.Request.Context(), actor)
		if err != nil {
			failService(c, err)
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"code": 0, "data": gin.H{"backup": job}, "msg": "备份已加入队列"})
	})
	r.GET("/admin/database-backups", func(c *gin.Context) {
		actor, allowed := admin(c)
		if !allowed {
			return
		}
		limit, _ := strconv.Atoi(c.Query("limit"))
		result, err := svc.ListDatabaseBackups(actor, limit)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})
	r.POST("/admin/database-backups/:id/cancel", func(c *gin.Context) {
		actor, allowed := admin(c)
		if !allowed {
			return
		}
		job, err := svc.CancelDatabaseBackup(actor, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"backup": job})
	})
	r.GET("/admin/database-backups/:id/download", func(c *gin.Context) {
		actor, allowed := admin(c)
		if !allowed {
			return
		}
		reader, size, filename, err := svc.DownloadDatabaseBackup(c.Request.Context(), actor, c.Param("id"))
		if err != nil {
			failService(c, err)
			return
		}
		defer reader.Close()
		c.Header("Cache-Control", "no-store")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Type", "application/octet-stream")
		c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
		if size >= 0 {
			c.Header("Content-Length", strconv.FormatInt(size, 10))
		}
		_, _ = io.Copy(c.Writer, reader)
	})
}
