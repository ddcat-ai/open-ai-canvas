package service

import (
	"yingce/backend/internal/app"
	"yingce/backend/internal/platform"
)

const FeatureLocalBridge = platform.FeatureLocalBridge

type BridgeDeviceAuthRequest = app.BridgeDeviceAuthRequest
type BridgeDeviceAuthResponse = app.BridgeDeviceAuthResponse
type BridgePairingPreview = app.BridgePairingPreview
type BridgeTokenExchangeRequest = app.BridgeTokenExchangeRequest
type BridgeTokenRefreshRequest = app.BridgeTokenRefreshRequest
type BridgeTokenResponse = app.BridgeTokenResponse
type BridgeWhoAmIResponse = app.BridgeWhoAmIResponse
type BridgeWalletBalance = app.BridgeWalletBalance
type BridgeCreateCanvasRequest = app.BridgeCreateCanvasRequest
type BridgeGetCanvasOptions = app.BridgeGetCanvasOptions
type BridgeDramaActionRequest = app.BridgeDramaActionRequest
type BridgeSkillFile = app.BridgeSkillFile
type BridgeSkillBundlePayload = app.BridgeSkillBundlePayload
type BridgeReleaseArtifact = app.BridgeReleaseArtifact
type BridgeReleaseManifest = app.BridgeReleaseManifest
type BridgeDeviceView = app.BridgeDeviceView
type BridgeDeviceUpdateRequest = app.BridgeDeviceUpdateRequest
type BridgeArtifactView = app.BridgeArtifactView
type BridgeSessionGrantCreateRequest = app.BridgeSessionGrantCreateRequest
type BridgeSessionGrantView = app.BridgeSessionGrantView
type BridgeJobCreateRequest = app.BridgeJobCreateRequest
type BridgeJobView = app.BridgeJobView
type BridgeReconcileRequest = app.BridgeReconcileRequest
type BridgeSession = app.BridgeSession
type BridgeMCPCanvasSummary = app.BridgeMCPCanvasSummary
type BridgeMCPCanvasOpRequest = app.BridgeMCPCanvasOpRequest

func BridgeSkillMarkdown(serverOrigin string) string {
	return app.BridgeSkillMarkdown(serverOrigin)
}

func BridgeSkillBundle(serverOrigin string) BridgeSkillBundlePayload {
	return app.BridgeSkillBundle(serverOrigin)
}
