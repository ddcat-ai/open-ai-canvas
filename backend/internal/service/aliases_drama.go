package service

import "yingce/backend/internal/app"

var NewDramaEstimateRequest = app.NewDramaEstimateRequest

type (
	CreateDramaRequest               = app.CreateDramaRequest
	CreateDramaSettingsPresetRequest = app.CreateDramaSettingsPresetRequest
	UpdateDramaSettingsRequest       = app.UpdateDramaSettingsRequest
	UpdateDramaShotRequest           = app.UpdateDramaShotRequest
	UpdateDramaSegmentRequest        = app.UpdateDramaSegmentRequest
	DramaSegmentView                 = app.DramaSegmentView
	UpdateDramaCastRequest           = app.UpdateDramaCastRequest
	CreateDramaCastRequest           = app.CreateDramaCastRequest
	DramaCastImagePromptRequest      = app.DramaCastImagePromptRequest
	ImportDramaCastRequest           = app.ImportDramaCastRequest
	DramaSpreadsheetImportOptions    = app.DramaSpreadsheetImportOptions
	DramaSpreadsheetImportRow        = app.DramaSpreadsheetImportRow
	DramaSpreadsheetImportResult     = app.DramaSpreadsheetImportResult
	ImportDramaCastResult            = app.ImportDramaCastResult
	SetDramaCastVoiceRequest         = app.SetDramaCastVoiceRequest
	DramaCastLookRequest             = app.DramaCastLookRequest
	DramaEstimateRequest             = app.DramaEstimateRequest
	GenerateDramaSegmentsRequest     = app.GenerateDramaSegmentsRequest
	DramaListRequest                 = app.DramaListRequest
	RegenerateDramaCastsRequest      = app.RegenerateDramaCastsRequest
	ReleaseDramaMediaRequest         = app.ReleaseDramaMediaRequest
	AddDramaEpisodeRequest           = app.AddDramaEpisodeRequest
	UpdateDramaChapterRequest        = app.UpdateDramaChapterRequest
	ProduceDramaChaptersRequest      = app.ProduceDramaChaptersRequest
	UpdateDramaEpisodeRequest        = app.UpdateDramaEpisodeRequest
	ApproveDramaEpisodeRequest       = app.ApproveDramaEpisodeRequest
	RewriteDramaEpisodeRequest       = app.RewriteDramaEpisodeRequest
	SaveDramaFinalRequest            = app.SaveDramaFinalRequest
	InsertDramaShotRequest           = app.InsertDramaShotRequest
	SetDramaCastImageRequest         = app.SetDramaCastImageRequest
	AdoptDramaSegmentVideoRequest    = app.AdoptDramaSegmentVideoRequest
	RestoreDramaSegmentTakeRequest   = app.RestoreDramaSegmentTakeRequest
	DramaCanvasAssetsRequest         = app.DramaCanvasAssetsRequest
	DramaArchive                     = app.DramaArchive
	DramaJianyingDraftRequest        = app.DramaJianyingDraftRequest
	DramaJianyingDraftPreview        = app.DramaJianyingDraftPreview
	DramaAssetPackageRequest         = app.DramaAssetPackageRequest
)
