package app

import (
	"errors"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// TestDramaEpisodeDetailReturnsScriptJobReadError 证明集详情读取剧本作业时数据库错误会返回，
// 而不是和“没有记录”一样被吞掉、静默缺少 scriptJob。
func TestDramaEpisodeDetailReturnsScriptJobReadError(t *testing.T) {
	svc, fake := newDramaTestService(t)
	summary := createTestDrama(t, svc, DramaReviewEvery)
	projectID := summary.Project.ID
	runDramaTicks(t, svc, projectID, 20)
	summary, err := svc.DramaSummary("usr-drama", projectID)
	if err != nil || len(summary.Episodes) == 0 {
		t.Fatalf("load generated episode: %+v %v", summary.Episodes, err)
	}
	episodeID := summary.Episodes[0].ID

	if err := fake.db.Callback().Query().After("gorm:query").Register("audit_m044_script_job_read", func(query *gorm.DB) {
		if query.Error != nil || query.Statement.Table != "drama_jobs" {
			return
		}
		if strings.Contains(query.Statement.SQL.String(), "kind") && strings.Contains(strings.Join(anyStrings(query.Statement.Vars), ","), model.DramaJobScript) {
			query.AddError(errors.New("audit m044: script job read failed"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = fake.db.Callback().Query().Remove("audit_m044_script_job_read") })

	if _, err := svc.DramaEpisodeDetail("usr-drama", projectID, episodeID); err == nil || !strings.Contains(err.Error(), "audit m044: script job read failed") {
		t.Fatalf("DramaEpisodeDetail error = %v, want injected script job read error", err)
	}
}

func anyStrings(values []any) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if text, ok := value.(string); ok {
			out = append(out, text)
		}
	}
	return out
}
