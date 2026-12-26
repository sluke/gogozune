package model

// AlbumKey uniquely identifies an album row as displayed in the browser.
type AlbumKey struct {
	Name        string
	AlbumArtist string
}

// AlbumEntry is a row in the Albums column.
type AlbumEntry struct {
	Key           AlbumKey
	AlbumObjectID *uint32 // nil when no Zune album object exists yet
	ItemIDs       []uint32
}

// SelectionKind distinguishes what the user picked to save or delete.
type SelectionKind int

const (
	SelectionItems SelectionKind = iota
	SelectionAlbum
	SelectionArtist
)

// Selection represents the user's selected items, album, or artist.
type Selection struct {
	Kind    SelectionKind
	ItemIDs []uint32
	Album   AlbumKey
	Artist  string
}

func SelectItems(ids ...uint32) Selection {
	return Selection{Kind: SelectionItems, ItemIDs: append([]uint32(nil), ids...)}
}

func SelectAlbum(key AlbumKey) Selection {
	return Selection{Kind: SelectionAlbum, Album: key}
}

func SelectArtist(artist string) Selection {
	return Selection{Kind: SelectionArtist, Artist: artist}
}
