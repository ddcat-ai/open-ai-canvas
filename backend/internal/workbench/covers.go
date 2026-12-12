package workbench

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"yingce/backend/internal/model"
)

//go:embed seed/covers.json
var builtinCoverJSON []byte

var builtinCoverIndex = sync.OnceValues(func() (map[string]string, map[string]string) {
	var covers []struct{ Key, Kind string }
	if err := json.Unmarshal(builtinCoverJSON, &covers); err != nil {
		panic(err)
	}
	kinds, defaults := make(map[string]string, len(covers)), make(map[string]string, len(covers))
	for _, cover := range covers {
		kinds[cover.Key] = cover.Kind
		defaults[builtinCatalogID("tool/"+cover.Key)] = cover.Key
	}
	return kinds, defaults
})

func builtinCoverForTool(id, kind string, config catalogConfig) string {
	kinds, defaults := builtinCoverIndex()
	for _, key := range []string{config.BuiltinCoverKey, defaults[id], strings.TrimPrefix(config.CatalogSeedKey, "catalog-2026-10-")} {
		if key != "" && kinds[key] == kind {
			return key
		}
	}
	return ""
}

var freeCreationIDs = map[string]string{KindImage: builtinCatalogID("tool/free-image"), KindVideo: builtinCatalogID("tool/free-video")}

func isFreeCreationID(id string) bool {
	return id == freeCreationIDs[KindImage] || id == freeCreationIDs[KindVideo]
}

// The free entry keeps its prompt-only submission path; its catalog record owns the replaceable cover.
func (s *Service) updateFreeCreationCover(actor *model.User, id, resourceID string) (*ToolView, error) {
	item, err := s.repo.WorkbenchTool(id)
	if err != nil {
		return nil, err
	}
	resourceID = strings.TrimSpace(resourceID)
	if err := s.validateToolResources(actor.ID, "", resourceID, "", ""); err != nil {
		return nil, err
	}
	item.CoverResourceID = resourceID
	item.UpdatedBy, item.UpdatedAt, item.Version = actor.ID, time.Now(), item.Version+1
	if err := s.repo.SaveWorkbenchTool(item); err != nil {
		return nil, err
	}
	if err := s.audit(actor, "workbench_tool.update", id, "更新自由创作封面", map[string]any{"version": item.Version}); err != nil {
		return nil, err
	}
	return s.adminToolView(item)
}
