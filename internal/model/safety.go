package model

// SafetyMode controls which device operations are permitted.
// The app always starts in SafetyReadOnly.
type SafetyMode int

const (
	SafetyReadOnly   SafetyMode = iota // Default: browse, search, preview, export backups, dry-run plans
	SafetyAddOnly                      // First write tier: add confirmed new tracks only (no overwrite/delete)
	SafetyFullManage                   // Advanced tier: explicitly unlocked overwrite & delete
)

func (m SafetyMode) String() string {
	switch m {
	case SafetyReadOnly:
		return "Read-Only"
	case SafetyAddOnly:
		return "Add-Only"
	case SafetyFullManage:
		return "Full Manage"
	default:
		return "Read-Only"
	}
}

func (m SafetyMode) CanAdd() bool {
	return m.CanAddTrack()
}

// CanAddTrack reports whether adding confirmed new audio tracks is permitted.
func (m SafetyMode) CanAddTrack() bool {
	return m == SafetyAddOnly || m == SafetyFullManage
}

// CanManagePlaylists reports whether creating or editing native playlists is permitted.
// Disabled in Add-Only mode.
func (m SafetyMode) CanManagePlaylists() bool {
	return m == SafetyFullManage
}

// CanAddMedia reports whether adding pictures or videos is permitted.
// Disabled in Add-Only mode.
func (m SafetyMode) CanAddMedia() bool {
	return m == SafetyFullManage
}

// CanEditMetadata reports whether editing existing track/album metadata and
// replacing album cover art is permitted. Disabled in Add-Only mode.
func (m SafetyMode) CanEditMetadata() bool {
	return m == SafetyFullManage
}

func (m SafetyMode) CanOverwrite() bool {
	return m == SafetyFullManage
}

func (m SafetyMode) CanDelete() bool {
	return m == SafetyFullManage
}
