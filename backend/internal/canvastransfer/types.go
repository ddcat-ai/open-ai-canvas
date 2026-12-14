package canvastransfer

import (
	"encoding/json"
	"time"
)

const Format = "pixelshort.canvas-transfer"
const SchemaVersion = 1
const ManifestPath = "transfer.json"

type Document = map[string]any

type Asset struct {
	ID       string    `json:"id"`
	Payload  Document  `json:"payload"`
	Versions []Version `json:"versions,omitempty"`
}

type Version struct {
	ID              string           `json:"id"`
	Number          int              `json:"number"`
	Status          string           `json:"status"`
	Definition      json.RawMessage  `json:"definition"`
	Prompt          string           `json:"prompt,omitempty"`
	Representations []Representation `json:"representations,omitempty"`
	VoiceProfileID  string           `json:"voiceProfileId,omitempty"`
}

type Representation struct {
	ResourceID string   `json:"resourceId,omitempty"`
	MediaType  string   `json:"mediaType"`
	Role       string   `json:"role"`
	Metadata   Document `json:"metadata,omitempty"`
}

type File struct {
	ID             string   `json:"id"`
	Aliases        []string `json:"aliases,omitempty"`
	ObjectIdentity string   `json:"-"`
	Path           string   `json:"path"`
	Kind           string   `json:"kind"`
	MimeType       string   `json:"mimeType"`
	Bytes          int64    `json:"bytes"`
	SHA256         string   `json:"sha256,omitempty"`
	Width          int      `json:"width,omitempty"`
	Height         int      `json:"height,omitempty"`
	DurationMs     int64    `json:"durationMs,omitempty"`
}

type Snapshot struct {
	Projects []Document `json:"projects"`
	Assets   []Asset    `json:"assets"`
	Files    []File     `json:"files"`
}

type Ticket struct {
	InstanceID string    `json:"instanceId"`
	ExportID   string    `json:"exportId"`
	Claim      string    `json:"claim"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

type Manifest struct {
	Format        string    `json:"format"`
	SchemaVersion int       `json:"schemaVersion"`
	Mode          string    `json:"mode"`
	ExportedAt    time.Time `json:"exportedAt"`
	Snapshot      *Snapshot `json:"snapshot,omitempty"`
	Ticket        *Ticket   `json:"ticket,omitempty"`
}

type Target struct {
	CanvasID string  `json:"canvasId,omitempty"`
	Revision *int64  `json:"revision,omitempty"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
}

type Result struct {
	Projects      []Document `json:"projects"`
	Assets        []Document `json:"assets"`
	NodeIDs       []string   `json:"nodeIds"`
	ConnectionIDs []string   `json:"connectionIds"`
}

type IdentityMap struct {
	Resources map[string]string            `json:"resources"`
	Assets    map[string]string            `json:"assets"`
	Versions  map[string]string            `json:"versions"`
	Projects  map[string]string            `json:"projects"`
	Objects   map[string]map[string]string `json:"objects"`
}
