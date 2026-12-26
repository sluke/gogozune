package library

import (
	"math"
	"sort"
	"strings"

	"gogozune/internal/model"
)

const (
	UnknownArtist = "Unknown Artist"
	UnknownAlbum  = "Unknown Album"
	UnknownGenre  = "Unknown Genre"
)

type groupKey struct {
	name   string
	artist string
}

// SongArtistGroup is an artist heading in the Songs column with its albums.
type SongArtistGroup struct {
	Artist string
	Albums []SongAlbumGroup
}

// SongAlbumGroup is an album heading in the Songs column with tracks in order.
type SongAlbumGroup struct {
	Album model.AlbumKey
	Items []model.MediaItem
}

// Index builds the Artists -> Albums -> Songs, Genres, and Playlists views
// of a DeviceSnapshot, grouping songs under their own artist and albums under
// their album artist.
type Index struct {
	itemsByID         map[uint32]model.MediaItem
	displayArtistByID map[uint32]string
	displayGenreByID  map[uint32]string
	albumArtistByID   map[uint32]string
	albumKeyByID      map[uint32]model.AlbumKey
	searchTextByID    map[uint32]string
	albumEntries      map[model.AlbumKey]model.AlbumEntry
	playlists         []model.PlaylistObject
	playlistsByID     map[uint32]model.PlaylistObject
	orderedItems      []model.MediaItem
}

type groupBuilder struct {
	key      model.AlbumKey
	objectID *uint32
	ids      []uint32
}

// NewIndex constructs a LibraryIndex from a DeviceSnapshot.
func NewIndex(snapshot model.DeviceSnapshot) *Index {
	objectByItem := make(map[uint32]int, len(snapshot.Items))
	for i, album := range snapshot.Albums {
		for _, id := range album.ItemIDs {
			objectByItem[id] = i
		}
	}

	artistSpelling := make(map[string]string)
	display := func(raw, fallback string) string {
		trimmed := NormalizeNFC(raw)
		value := trimmed
		if value == "" {
			value = fallback
		}
		folded := FoldGroup(value)
		if seen, ok := artistSpelling[folded]; ok {
			return seen
		}
		artistSpelling[folded] = value
		return value
	}

	items := make(map[uint32]model.MediaItem, len(snapshot.Items))
	displayArtist := make(map[uint32]string, len(snapshot.Items))
	displayGenre := make(map[uint32]string, len(snapshot.Items))
	genreSpelling := make(map[string]string)
	albumArtist := make(map[uint32]string, len(snapshot.Items))
	albumKey := make(map[uint32]model.AlbumKey, len(snapshot.Items))
	searchText := make(map[uint32]string, len(snapshot.Items))
	groups := make(map[groupKey]*groupBuilder)
	var groupOrder []groupKey

	genreDisplay := func(raw string) string {
		trimmed := NormalizeNFC(raw)
		if trimmed == "" {
			trimmed = UnknownGenre
		}
		folded := FoldGroup(trimmed)
		if seen, ok := genreSpelling[folded]; ok {
			return seen
		}
		genreSpelling[folded] = trimmed
		return trimmed
	}

	for _, item := range snapshot.Items {
		items[item.ID] = item
		artist := display(item.Artist, UnknownArtist)
		displayArtist[item.ID] = artist
		genre := genreDisplay(item.Genre)
		displayGenre[item.ID] = genre

		owner := artist
		var objID *uint32
		if ai, ok := objectByItem[item.ID]; ok {
			obj := snapshot.Albums[ai]
			owner = display(obj.Artist, artist)
			idCopy := obj.ID
			objID = &idCopy
		}
		albumArtist[item.ID] = owner

		albumName := NormalizeNFC(item.Album)
		if albumName == "" {
			albumName = UnknownAlbum
		}
		gk := groupKey{name: FoldGroup(albumName), artist: FoldGroup(owner)}
		gb, exists := groups[gk]
		if !exists {
			gb = &groupBuilder{
				key:      model.AlbumKey{Name: albumName, AlbumArtist: owner},
				objectID: objID,
			}
			groups[gk] = gb
			groupOrder = append(groupOrder, gk)
		}
		gb.ids = append(gb.ids, item.ID)
		if gb.objectID == nil && objID != nil {
			gb.objectID = objID
		}
		albumKey[item.ID] = gb.key
		searchText[item.ID] = FoldGroup(item.Title) + "\x00" +
			FoldGroup(artist) + "\x00" +
			gk.name + "\x00" +
			gk.artist + "\x00" +
			FoldGroup(genre)
	}

	entries := make(map[model.AlbumKey]model.AlbumEntry, len(groupOrder))
	for _, gk := range groupOrder {
		gb := groups[gk]
		entries[gb.key] = model.AlbumEntry{
			Key:           gb.key,
			AlbumObjectID: gb.objectID,
			ItemIDs:       gb.ids,
		}
	}

	playlists := make([]model.PlaylistObject, len(snapshot.Playlists))
	playlistsByID := make(map[uint32]model.PlaylistObject, len(snapshot.Playlists))
	for i, pl := range snapshot.Playlists {
		cp := model.PlaylistObject{
			ID:      pl.ID,
			Name:    NormalizeNFC(pl.Name),
			ItemIDs: append([]uint32(nil), pl.ItemIDs...),
		}
		playlists[i] = cp
		playlistsByID[cp.ID] = cp
	}
	sort.Slice(playlists, func(i, j int) bool {
		return CompareNatural(playlists[i].Name, playlists[j].Name) < 0
	})

	ordered := append([]model.MediaItem(nil), snapshot.Items...)
	return &Index{
		itemsByID:         items,
		displayArtistByID: displayArtist,
		displayGenreByID:  displayGenre,
		albumArtistByID:   albumArtist,
		albumKeyByID:      albumKey,
		searchTextByID:    searchText,
		albumEntries:      entries,
		playlists:         playlists,
		playlistsByID:     playlistsByID,
		orderedItems:      ordered,
	}
}

// CountItem holds a normalized display name and its matching track count.
type CountItem struct {
	Name  string
	Count int
}

// ArtistCounts returns the total matching track count and per-artist counts in
// natural display order using a single pass over matching items.
func (idx *Index) ArtistCounts(query string) (int, []CountItem) {
	items := idx.matchingItems(query)
	counts := make(map[string]int)
	for _, item := range items {
		if a, ok := idx.displayArtistByID[item.ID]; ok {
			counts[a]++
		}
	}
	out := make([]CountItem, 0, len(counts))
	for a, n := range counts {
		out = append(out, CountItem{Name: a, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		return CompareNatural(out[i].Name, out[j].Name) < 0
	})
	return len(items), out
}

// GenreCounts returns the total matching track count and per-genre counts in
// natural display order using a single pass over matching items.
func (idx *Index) GenreCounts(query string) (int, []CountItem) {
	items := idx.matchingItems(query)
	counts := make(map[string]int)
	for _, item := range items {
		if g, ok := idx.displayGenreByID[item.ID]; ok {
			counts[g]++
		}
	}
	out := make([]CountItem, 0, len(counts))
	for g, n := range counts {
		out = append(out, CountItem{Name: g, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		return CompareNatural(out[i].Name, out[j].Name) < 0
	})
	return len(items), out
}

// Artists returns sorted display artists matching query.
func (idx *Index) Artists(query string) []string {
	seen := make(map[string]struct{})
	for _, item := range idx.matchingItems(query) {
		if a, ok := idx.displayArtistByID[item.ID]; ok {
			seen[a] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for a := range seen {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool {
		return CompareNatural(out[i], out[j]) < 0
	})
	return out
}

// Albums returns sorted AlbumEntries filtered by optional artist and query.
func (idx *Index) Albums(artist *string, query string) []model.AlbumEntry {
	seen := make(map[model.AlbumKey]struct{})
	for _, item := range idx.matchingItems(query) {
		if artist != nil && idx.displayArtistByID[item.ID] != *artist {
			continue
		}
		if key, ok := idx.albumKeyByID[item.ID]; ok {
			seen[key] = struct{}{}
		}
	}
	out := make([]model.AlbumEntry, 0, len(seen))
	for key := range seen {
		if entry, ok := idx.albumEntries[key]; ok {
			out = append(out, entry)
		}
	}
	sortAlbumEntries(out)
	return out
}

// Items returns tracks filtered by optional artist, album, and query in display order.
func (idx *Index) Items(artist *string, album *model.AlbumKey, query string) []model.MediaItem {
	groups := idx.SongGroups(artist, album, query)
	var out []model.MediaItem
	for _, g := range groups {
		for _, ag := range g.Albums {
			out = append(out, ag.Items...)
		}
	}
	return out
}

// SongGroups returns grouped sections for the Songs column.
func (idx *Index) SongGroups(artist *string, album *model.AlbumKey, query string) []SongArtistGroup {
	var filtered []model.MediaItem
	for _, item := range idx.matchingItems(query) {
		if artist != nil && idx.displayArtistByID[item.ID] != *artist {
			continue
		}
		if album != nil && idx.albumKeyByID[item.ID] != *album {
			continue
		}
		filtered = append(filtered, item)
	}
	return idx.group(filtered, artist, album)
}

func (idx *Index) group(items []model.MediaItem, artist *string, album *model.AlbumKey) []SongArtistGroup {
	if album != nil {
		if len(items) == 0 {
			return nil
		}
		name := album.AlbumArtist
		if artist != nil {
			name = *artist
		}
		return []SongArtistGroup{{
			Artist: name,
			Albums: []SongAlbumGroup{{
				Album: *album,
				Items: inTrackOrder(items),
			}},
		}}
	}

	byArtist := make(map[string][]model.MediaItem)
	for _, item := range items {
		a := idx.displayArtistByID[item.ID]
		if a == "" {
			a = UnknownArtist
		}
		byArtist[a] = append(byArtist[a], item)
	}
	artistNames := make([]string, 0, len(byArtist))
	for a := range byArtist {
		artistNames = append(artistNames, a)
	}
	sort.Slice(artistNames, func(i, j int) bool {
		return CompareNatural(artistNames[i], artistNames[j]) < 0
	})

	out := make([]SongArtistGroup, 0, len(artistNames))
	for _, name := range artistNames {
		byAlbum := make(map[model.AlbumKey][]model.MediaItem)
		for _, item := range byArtist[name] {
			ak, ok := idx.albumKeyByID[item.ID]
			if !ok {
				ak = model.AlbumKey{Name: UnknownAlbum, AlbumArtist: name}
			}
			byAlbum[ak] = append(byAlbum[ak], item)
		}
		keys := make([]model.AlbumKey, 0, len(byAlbum))
		for k := range byAlbum {
			keys = append(keys, k)
		}
		sortAlbumKeys(keys)

		ag := make([]SongAlbumGroup, 0, len(keys))
		for _, k := range keys {
			ag = append(ag, SongAlbumGroup{
				Album: k,
				Items: inTrackOrder(byAlbum[k]),
			})
		}
		out = append(out, SongArtistGroup{Artist: name, Albums: ag})
	}
	return out
}

// Item returns the MediaItem with id, if present.
func (idx *Index) Item(id uint32) (model.MediaItem, bool) {
	item, ok := idx.itemsByID[id]
	return item, ok
}

// AlbumArtist returns the display album artist for item id.
func (idx *Index) AlbumArtist(id uint32) string {
	if a, ok := idx.albumArtistByID[id]; ok {
		return a
	}
	return UnknownArtist
}

// DisplayArtist returns the display track artist for item id.
func (idx *Index) DisplayArtist(id uint32) string {
	if a, ok := idx.displayArtistByID[id]; ok {
		return a
	}
	return UnknownArtist
}

// DisplayGenre returns the normalized display genre for item id.
func (idx *Index) DisplayGenre(id uint32) string {
	if g, ok := idx.displayGenreByID[id]; ok {
		return g
	}
	return UnknownGenre
}

// Genres returns sorted display genres matching query.
func (idx *Index) Genres(query string) []string {
	seen := make(map[string]struct{})
	for _, item := range idx.matchingItems(query) {
		if g, ok := idx.displayGenreByID[item.ID]; ok {
			seen[g] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for g := range seen {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool {
		return CompareNatural(out[i], out[j]) < 0
	})
	return out
}

// ItemsByGenre returns tracks belonging to genre (or all if genre == nil) matching query.
func (idx *Index) ItemsByGenre(genre *string, query string) []model.MediaItem {
	var filtered []model.MediaItem
	for _, item := range idx.matchingItems(query) {
		if genre != nil && idx.displayGenreByID[item.ID] != *genre {
			continue
		}
		filtered = append(filtered, item)
	}
	groups := idx.group(filtered, nil, nil)
	var out []model.MediaItem
	for _, g := range groups {
		for _, ag := range g.Albums {
			out = append(out, ag.Items...)
		}
	}
	return out
}

// GenreSongRows builds flattened rows filtered by optional genre and query.
func BuildGenreSongRows(index *Index, genre *string, query string) []SongRow {
	if index == nil {
		return nil
	}
	var filtered []model.MediaItem
	for _, item := range index.matchingItems(query) {
		if genre != nil && index.displayGenreByID[item.ID] != *genre {
			continue
		}
		filtered = append(filtered, item)
	}
	groups := index.group(filtered, nil, nil)
	var rows []SongRow
	for _, g := range groups {
		rows = append(rows, SongRow{
			Kind:   RowArtistHeading,
			ID:     "g-artist\x1f" + g.Artist,
			Artist: g.Artist,
		})
		for _, ag := range g.Albums {
			rows = append(rows, SongRow{
				Kind:        RowAlbumHeading,
				ID:          "g-album\x1f" + g.Artist + "\x1f" + ag.Album.Name + "\x1f" + ag.Album.AlbumArtist,
				Album:       ag.Album,
				UnderArtist: g.Artist,
			})
			for _, item := range ag.Items {
				rows = append(rows, songRow(item))
			}
		}
	}
	return rows
}

// Playlists returns native playlists sorted naturally, filtered by query
// (matching playlist name or any contained track title/artist).
func (idx *Index) Playlists(query string) []model.PlaylistObject {
	q := NormalizeNFC(query)
	if q == "" {
		return append([]model.PlaylistObject(nil), idx.playlists...)
	}
	var out []model.PlaylistObject
	for _, pl := range idx.playlists {
		if ContainsFold(pl.Name, q) {
			out = append(out, pl)
			continue
		}
		for _, id := range pl.ItemIDs {
			if it, ok := idx.itemsByID[id]; ok {
				if ContainsFold(it.Title, q) || ContainsFold(idx.displayArtistByID[id], q) {
					out = append(out, pl)
					break
				}
			}
		}
	}
	return out
}

// PlaylistItems returns the tracks of playlistID in exact playlist playback order.
func (idx *Index) PlaylistItems(playlistID uint32, query string) []model.MediaItem {
	pl, ok := idx.playlistsByID[playlistID]
	if !ok {
		return nil
	}
	q := NormalizeNFC(query)
	out := make([]model.MediaItem, 0, len(pl.ItemIDs))
	for _, id := range pl.ItemIDs {
		it, exists := idx.itemsByID[id]
		if !exists {
			continue
		}
		if q != "" &&
			!ContainsFold(it.Title, q) &&
			!ContainsFold(idx.displayArtistByID[id], q) &&
			!ContainsFold(idx.albumKeyByID[id].Name, q) &&
			!ContainsFold(idx.displayGenreByID[id], q) {
			continue
		}
		out = append(out, it)
	}
	return out
}

// Resolve turns a Selection into its concrete list of MediaItems.
func (idx *Index) Resolve(sel model.Selection) []model.MediaItem {
	switch sel.Kind {
	case model.SelectionItems:
		out := make([]model.MediaItem, 0, len(sel.ItemIDs))
		for _, id := range sel.ItemIDs {
			if item, ok := idx.itemsByID[id]; ok {
				out = append(out, item)
			}
		}
		return out
	case model.SelectionAlbum:
		entry, ok := idx.albumEntries[sel.Album]
		if !ok {
			return nil
		}
		items := make([]model.MediaItem, 0, len(entry.ItemIDs))
		for _, id := range entry.ItemIDs {
			if item, ok := idx.itemsByID[id]; ok {
				items = append(items, item)
			}
		}
		return inTrackOrder(items)
	case model.SelectionArtist:
		artist := sel.Artist
		return idx.Items(&artist, nil, "")
	default:
		return nil
	}
}

func (idx *Index) matchingItems(query string) []model.MediaItem {
	fq := FoldGroup(query)
	if fq == "" {
		return idx.orderedItems
	}
	var out []model.MediaItem
	for _, item := range idx.orderedItems {
		if strings.Contains(idx.searchTextByID[item.ID], fq) {
			out = append(out, item)
		}
	}
	return out
}

func inTrackOrder(items []model.MediaItem) []model.MediaItem {
	out := append([]model.MediaItem(nil), items...)
	sort.Slice(out, func(i, j int) bool {
		ti, tj := out[i].TrackNumber, out[j].TrackNumber
		if ti == 0 {
			ti = math.MaxInt
		}
		if tj == 0 {
			tj = math.MaxInt
		}
		if ti != tj {
			return ti < tj
		}
		return CompareNatural(out[i].Title, out[j].Title) < 0
	})
	return out
}

func sortAlbumKeys(keys []model.AlbumKey) {
	sort.Slice(keys, func(i, j int) bool {
		if cmp := CompareNatural(keys[i].Name, keys[j].Name); cmp != 0 {
			return cmp < 0
		}
		return CompareNatural(keys[i].AlbumArtist, keys[j].AlbumArtist) < 0
	})
}

func sortAlbumEntries(entries []model.AlbumEntry) {
	sort.Slice(entries, func(i, j int) bool {
		if cmp := CompareNatural(entries[i].Key.Name, entries[j].Key.Name); cmp != 0 {
			return cmp < 0
		}
		return CompareNatural(entries[i].Key.AlbumArtist, entries[j].Key.AlbumArtist) < 0
	})
}
