package service

import "yingce/backend/internal/app"

type (
	AudioTranscriptionRequest      = app.AudioTranscriptionRequest
	AudioTranscriptionResult       = app.AudioTranscriptionResult
	AudioTranscriptionStatusResult = app.AudioTranscriptionStatusResult
)

const (
	AudioTranscriptionProtocolID = app.AudioTranscriptionProtocolID
	MaxAudioTranscriptionBytes   = app.MaxAudioTranscriptionBytes
)
