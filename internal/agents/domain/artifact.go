package domain

import "strings"

// Artifact bounds and ULID prefix (DD-043, REQ-AGT-020, Constitution Art. 6).
const (
	MaxArtifactBytes   int64 = 64 << 20
	MaxThreadArtifacts       = 50
)

// ArtifactKind classifies a downloadable deliverable published by an agent thread.
type ArtifactKind string

// Valid artifact kinds (enforced by migration 0023_thread_artifacts.sql).
const (
	ArtifactKindPresentation ArtifactKind = "presentation"
	ArtifactKindDocument     ArtifactKind = "document"
	ArtifactKindDiagram      ArtifactKind = "diagram"
	ArtifactKindSpreadsheet  ArtifactKind = "spreadsheet"
	ArtifactKindImage        ArtifactKind = "image"
	ArtifactKindAudio        ArtifactKind = "audio"
	ArtifactKindVideo        ArtifactKind = "video"
	ArtifactKindFile         ArtifactKind = "file"
)

// ParseArtifactKind validates a caller-supplied kind or returns ArtifactKindFile if empty.
func ParseArtifactKind(raw string) (ArtifactKind, bool) {
	switch ArtifactKind(strings.ToLower(strings.TrimSpace(raw))) {
	case "":
		return "", true
	case ArtifactKindPresentation:
		return ArtifactKindPresentation, true
	case ArtifactKindDocument:
		return ArtifactKindDocument, true
	case ArtifactKindDiagram:
		return ArtifactKindDiagram, true
	case ArtifactKindSpreadsheet:
		return ArtifactKindSpreadsheet, true
	case ArtifactKindImage:
		return ArtifactKindImage, true
	case ArtifactKindAudio:
		return ArtifactKindAudio, true
	case ArtifactKindVideo:
		return ArtifactKindVideo, true
	case ArtifactKindFile:
		return ArtifactKindFile, true
	default:
		return "", false
	}
}

// Artifact is one immutable downloadable deliverable stored under
// $XDG_DATA_HOME/umbral/artifacts/<thread_id>/ and recorded in `thread_artifacts` (DD-043).
type Artifact struct {
	ID          string
	ThreadID    string
	MessageID   string
	Title       string
	Kind        ArtifactKind
	MimeType    string
	Filename    string
	StoragePath string
	SourcePath  string
	Bytes       int64
	SHA256      string
	CreatedAt   int64
}
