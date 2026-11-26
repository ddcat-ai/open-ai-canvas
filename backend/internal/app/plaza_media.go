package app

import (
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

// Stream through the work URL on every request. A private object URL is never
// disclosed and takedown revokes subsequent requests, including video seeks.
func (s *Service) PlazaMedia(actor *model.User, id, slot, rangeHeader string) (*ResourceDelivery, error) {
	work, err := s.repo.PlazaWork(id, false)
	if err != nil {
		return nil, plazaNotFound(err)
	}
	if work.Status != "published" && (actor == nil || (actor.ID != work.SubmitterID && s.RequireAdmin(actor) != nil)) {
		return nil, NotFound("作品不存在")
	}
	var resourceID, kind string
	switch slot {
	case "cover":
		resourceID, kind = work.CoverResourceID, "image"
	case "media":
		resourceID, kind = work.MediaResourceID, work.MediaType
	default:
		return nil, NotFound("作品媒体不存在")
	}
	if resourceID == "" {
		return nil, NotFound("作品媒体不存在")
	}
	resource, err := plazaOwnedMedia(s.repo, work.SubmitterID, resourceID, kind)
	if err != nil {
		return nil, err
	}
	var stream *ResourceStream
	if resource.Kind == "video" && resource.PlaybackStatus == "ready" {
		stream, err = s.OpenResourcePlaybackRange(resource.UserID, resource.ID)
	} else {
		stream, err = s.openResourceRange(resource.UserID, resource, rangeHeader)
	}
	if err != nil {
		return nil, err
	}
	return &ResourceDelivery{Resource: stream.Resource, Stream: stream, Access: &assets.ResourceAccess{Delivery: assets.DeliveryProxy}}, nil
}
