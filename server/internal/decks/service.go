// Package decks owns group decks: the shared .apkg, its note list, each
// member's progress through it, and who is struggling with which word.
package decks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/days"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
	"github.com/DiegoGarciaCo/amgi/server/internal/groups"
	"github.com/DiegoGarciaCo/amgi/server/internal/reviews"
)

// MaxNotes caps a deck's note list (big enough for any real language deck).
const MaxNotes = 60_000

// MaxDecksPerGroup keeps the deck picker short.
const MaxDecksPerGroup = 20

type Service struct {
	Pool     *pgxpool.Pool
	DB       *database.Queries
	Groups   *groups.Service
	Dir      string // where .apkg files live
	MaxBytes int64  // package size cap
	Log      *slog.Logger
	Now      func() time.Time

	// OnCreate runs after a deck is created (Phase 4: activity feed). nil is fine.
	OnCreate func(ctx context.Context, d database.GroupDeck, by uuid.UUID)
	// OnPackage runs after a package upload (Phase 5: "deck updated" feed + push). nil is fine.
	OnPackage func(ctx context.Context, d database.GroupDeck, by uuid.UUID)
}

func New(pool *pgxpool.Pool, grp *groups.Service, dir string, maxBytes int64, log *slog.Logger) *Service {
	return &Service{Pool: pool, DB: database.New(pool), Groups: grp, Dir: dir, MaxBytes: maxBytes, Log: log, Now: time.Now}
}

// CardHook keeps user_cards in step with review uploads (a reviews.Hook).
func CardHook(ctx context.Context, q *database.Queries, user database.User, _ []reviews.Change, cards []reviews.CardKey) error {
	if len(cards) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var guids []string
	for _, c := range cards {
		if !seen[c.NoteGUID] {
			seen[c.NoteGUID] = true
			guids = append(guids, c.NoteGUID)
		}
	}
	if err := q.DeleteUserCards(ctx, database.DeleteUserCardsParams{UserID: user.ID, Guids: guids}); err != nil {
		return err
	}
	return q.RebuildUserCards(ctx, database.RebuildUserCardsParams{UserID: user.ID, Guids: guids})
}

// access loads a deck and checks the viewer is in its group.
func (s *Service) access(ctx context.Context, deckID, userID uuid.UUID) (database.GroupDeck, string, error) {
	d, err := s.DB.GetGroupDeck(ctx, deckID)
	if dbx.IsNoRows(err) {
		return d, "", apperr.NotFound("deck not found")
	}
	if err != nil {
		return d, "", err
	}
	role, err := s.Groups.Role(ctx, d.GroupID, userID)
	if apperr.Is404(err) {
		return d, "", apperr.NotFound("deck not found")
	}
	return d, role, err
}

// Access is access for other packages: the deck, the viewer's role in its group.
func (s *Service) Access(ctx context.Context, deckID, userID uuid.UUID) (database.GroupDeck, string, error) {
	return s.access(ctx, deckID, userID)
}

// canEdit: the person who added the deck, or the group owner.
func canEdit(d database.GroupDeck, role string, userID uuid.UUID) error {
	if role == "owner" || (d.CreatedBy != nil && *d.CreatedBy == userID) {
		return nil
	}
	return apperr.Forbidden("only whoever added this deck, or the group owner, can change it")
}

func cleanText(s string, max int, what string, required bool) (string, error) {
	s = strings.TrimSpace(s)
	n := utf8.RuneCountInString(s)
	if (required && n == 0) || n > max {
		if required {
			return "", apperr.BadRequest("%s must be 1-%d characters", what, max)
		}
		return "", apperr.BadRequest("%s must be at most %d characters", what, max)
	}
	return s, nil
}

// Create adds a deck to a group (any member).
func (s *Service) Create(ctx context.Context, groupID, userID uuid.UUID, name, desc string) (database.GroupDeck, error) {
	if _, err := s.Groups.Role(ctx, groupID, userID); err != nil {
		return database.GroupDeck{}, err
	}
	name, err := cleanText(name, 80, "name", true)
	if err != nil {
		return database.GroupDeck{}, err
	}
	if desc, err = cleanText(desc, 500, "description", false); err != nil {
		return database.GroupDeck{}, err
	}
	existing, err := s.DB.ListGroupDecks(ctx, database.ListGroupDecksParams{GroupID: groupID, UserID: userID})
	if err != nil {
		return database.GroupDeck{}, err
	}
	if len(existing) >= MaxDecksPerGroup {
		return database.GroupDeck{}, apperr.Conflict("a group can have at most %d decks", MaxDecksPerGroup)
	}
	d, err := s.DB.CreateGroupDeck(ctx, database.CreateGroupDeckParams{GroupID: groupID, Name: name, Description: desc, CreatedBy: &userID})
	if err == nil && s.OnCreate != nil {
		s.OnCreate(ctx, d, userID)
	}
	return d, err
}

// List returns a group's decks with how many cards the viewer has seen in each.
func (s *Service) List(ctx context.Context, groupID, userID uuid.UUID) ([]database.ListGroupDecksRow, error) {
	if _, err := s.Groups.Role(ctx, groupID, userID); err != nil {
		return nil, err
	}
	return s.DB.ListGroupDecks(ctx, database.ListGroupDecksParams{GroupID: groupID, UserID: userID})
}

// Update renames a deck or edits its description.
func (s *Service) Update(ctx context.Context, deckID, userID uuid.UUID, name, desc *string) (database.GroupDeck, error) {
	d, role, err := s.access(ctx, deckID, userID)
	if err != nil {
		return d, err
	}
	if err := canEdit(d, role, userID); err != nil {
		return d, err
	}
	p := database.UpdateGroupDeckParams{ID: deckID}
	if name != nil {
		n, err := cleanText(*name, 80, "name", true)
		if err != nil {
			return d, err
		}
		p.Name = &n
	}
	if desc != nil {
		x, err := cleanText(*desc, 500, "description", false)
		if err != nil {
			return d, err
		}
		p.Description = &x
	}
	return s.DB.UpdateGroupDeck(ctx, p)
}

// Delete removes a deck and its package. Members' own reviews are untouched.
func (s *Service) Delete(ctx context.Context, deckID, userID uuid.UUID) error {
	d, role, err := s.access(ctx, deckID, userID)
	if err != nil {
		return err
	}
	if err := canEdit(d, role, userID); err != nil {
		return err
	}
	if err := s.DB.DeleteGroupDeck(ctx, deckID); err != nil {
		return err
	}
	if err := os.Remove(s.packagePath(deckID)); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.Log.Warn("remove deck package", "deck", deckID, "err", err)
	}
	return nil
}

func (s *Service) packagePath(id uuid.UUID) string { return filepath.Join(s.Dir, id.String()+".apkg") }

// zipMagic: an .apkg is a zip file.
var zipMagic = []byte("PK\x03\x04")

// SavePackage stores an uploaded .apkg, replacing the previous one atomically.
func (s *Service) SavePackage(ctx context.Context, deckID, userID uuid.UUID, body io.Reader) (database.GroupDeck, error) {
	d, role, err := s.access(ctx, deckID, userID)
	if err != nil {
		return d, err
	}
	if err := canEdit(d, role, userID); err != nil {
		return d, err
	}
	if err := os.MkdirAll(s.Dir, 0o750); err != nil {
		return d, err
	}
	tmp, err := os.CreateTemp(s.Dir, ".upload-*")
	if err != nil {
		return d, err
	}
	defer os.Remove(tmp.Name()) // no-op after the rename
	h := sha256.New()
	limited := &io.LimitedReader{R: body, N: s.MaxBytes + 1}
	n, err := io.Copy(io.MultiWriter(tmp, h), limited)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return d, err
	}
	if n > s.MaxBytes {
		return d, apperr.BadRequest("deck package is larger than %d MB", s.MaxBytes>>20)
	}
	if n < int64(len(zipMagic)) {
		return d, apperr.BadRequest("that isn't an .apkg file")
	}
	head := make([]byte, len(zipMagic))
	f, err := os.Open(tmp.Name())
	if err != nil {
		return d, err
	}
	_, err = io.ReadFull(f, head)
	f.Close()
	if err != nil || string(head) != string(zipMagic) {
		return d, apperr.BadRequest("that isn't an .apkg file")
	}
	if err := os.Rename(tmp.Name(), s.packagePath(deckID)); err != nil {
		return d, err
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if d.PackageSha256 != nil && *d.PackageSha256 == sum {
		return d, nil // same file again: no new version, nobody is told to update
	}
	d, err = s.DB.SetGroupDeckPackage(ctx, database.SetGroupDeckPackageParams{
		ID: deckID, PackageSize: &n, PackageSha256: &sum,
	})
	if err != nil {
		return d, err
	}
	// The uploader already has this version.
	if err := s.DB.UpsertInstall(ctx, database.UpsertInstallParams{GroupDeckID: deckID, UserID: userID, Version: d.Version}); err != nil {
		return d, err
	}
	if s.OnPackage != nil {
		s.OnPackage(ctx, d, userID)
	}
	return d, nil
}

func ptr[T any](v T) *T { return &v }

// OpenPackage returns the deck's .apkg for a member to download.
func (s *Service) OpenPackage(ctx context.Context, deckID, userID uuid.UUID) (database.GroupDeck, *os.File, error) {
	d, _, err := s.access(ctx, deckID, userID)
	if err != nil {
		return d, nil, err
	}
	f, err := os.Open(s.packagePath(deckID))
	if errors.Is(err, os.ErrNotExist) {
		return d, nil, apperr.NotFound("nobody has uploaded this deck's file yet")
	}
	return d, f, err
}

// Note is one entry of a deck's note list.
type Note struct {
	GUID  string `json:"guid"`
	Label string `json:"label"`
	Cards int16  `json:"cards"`
}

var tagRE = regexp.MustCompile(`<[^>]*>`)

// plainLabel turns a sort field into a short plain-text label.
func plainLabel(s string) string {
	s = html.UnescapeString(tagRE.ReplaceAllString(s, " "))
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > 120 {
		r := []rune(s)
		s = string(r[:119]) + "…"
	}
	return s
}

// SetNotes replaces the deck's note list. The phone that uploads the package
// reads it from its own collection and sends it here.
func (s *Service) SetNotes(ctx context.Context, deckID, userID uuid.UUID, notes []Note) (database.GroupDeck, error) {
	d, role, err := s.access(ctx, deckID, userID)
	if err != nil {
		return d, err
	}
	if err := canEdit(d, role, userID); err != nil {
		return d, err
	}
	if len(notes) > MaxNotes {
		return d, apperr.BadRequest("at most %d notes per deck", MaxNotes)
	}
	seen := make(map[string]bool, len(notes))
	clean := make([]Note, 0, len(notes))
	for _, n := range notes {
		n.GUID = strings.TrimSpace(n.GUID)
		if n.GUID == "" || len(n.GUID) > 64 {
			return d, apperr.BadRequest("every note needs a guid")
		}
		if seen[n.GUID] {
			continue
		}
		seen[n.GUID] = true
		n.Label = plainLabel(n.Label)
		n.Cards = min(max(n.Cards, 1), 50)
		clean = append(clean, n)
	}
	payload, err := json.Marshal(clean)
	if err != nil {
		return d, err
	}
	err = dbx.InTx(ctx, s.Pool, func(tx pgx.Tx) error {
		q := s.DB.WithTx(tx)
		if err := q.ClearDeckNotes(ctx, deckID); err != nil {
			return err
		}
		if _, err := q.InsertDeckNotes(ctx, database.InsertDeckNotesParams{DeckID: deckID, Notes: payload}); err != nil {
			return err
		}
		d, err = q.SetDeckCounts(ctx, deckID)
		return err
	})
	return d, err
}

// MemberProgress is one member's position in a deck.
type MemberProgress struct {
	UserID    uuid.UUID `json:"user_id"`
	Name      string    `json:"display_name"`
	Emoji     string    `json:"emoji"`
	Seen      int32     `json:"seen"`
	Learning  int32     `json:"learning"`
	Young     int32     `json:"young"`  // interval 1-20 days
	Mature    int32     `json:"mature"` // interval 21+ days
	Unseen    int32     `json:"unseen"`
	Reviews7d int32     `json:"reviews_7d"`
	Agains7d  int32     `json:"agains_7d"`
	Started   bool      `json:"started"`
	// Phase 5: the pace check and which package version they imported (0 = not yet).
	Pace             Pace  `json:"pace"`
	InstalledVersion int32 `json:"installed_version"`
}

// Detail is a deck with everyone's progress.
type Detail struct {
	database.GroupDeck
	HasPackage bool             `json:"has_package"`
	CanEdit    bool             `json:"can_edit"`
	Members    []MemberProgress `json:"members"`
	// Phase 5: the viewer's imported version, and whether a newer one is waiting.
	MyInstalledVersion int32 `json:"my_installed_version"`
	UpdateAvailable    bool  `json:"update_available"`
}

// Detail returns the deck and every member's progress through it.
func (s *Service) Detail(ctx context.Context, deckID, userID uuid.UUID) (Detail, error) {
	d, role, err := s.access(ctx, deckID, userID)
	if err != nil {
		return Detail{}, err
	}
	members, err := s.Groups.Members(ctx, d.GroupID)
	if err != nil {
		return Detail{}, err
	}
	prog, err := s.DB.DeckProgress(ctx, database.DeckProgressParams{GroupDeckID: deckID, GroupID: d.GroupID})
	if err != nil {
		return Detail{}, err
	}
	recent, err := s.DB.DeckRecentActivity(ctx, database.DeckRecentActivityParams{GroupDeckID: deckID, GroupID: d.GroupID, Since: s.Now().Add(-7 * 24 * time.Hour)})
	if err != nil {
		return Detail{}, err
	}
	byUser := map[uuid.UUID]database.DeckProgressRow{}
	for _, p := range prog {
		byUser[p.UserID] = p
	}
	act := map[uuid.UUID]database.DeckRecentActivityRow{}
	for _, a := range recent {
		act[a.UserID] = a
	}
	now := s.Now()
	pace, err := s.DB.DeckPace(ctx, database.DeckPaceParams{GroupDeckID: deckID, GroupID: d.GroupID, Since: now.AddDate(0, 0, -PaceWindowDays)})
	if err != nil {
		return Detail{}, err
	}
	newSince := map[uuid.UUID]int32{}
	for _, p := range pace {
		newSince[p.UserID] = p.NewSince
	}
	installs, err := s.DB.DeckInstalls(ctx, deckID)
	if err != nil {
		return Detail{}, err
	}
	installed := map[uuid.UUID]int32{}
	for _, i := range installs {
		installed[i.UserID] = i.Version
	}
	out := Detail{GroupDeck: d, HasPackage: d.PackageSize != nil, CanEdit: canEdit(d, role, userID) == nil}
	out.MyInstalledVersion = installed[userID]
	out.UpdateAvailable = out.HasPackage && out.MyInstalledVersion > 0 && out.MyInstalledVersion < d.Version
	for _, m := range members {
		p, a := byUser[m.ID], act[m.ID]
		unseen := max(d.CardCount-p.Seen, 0)
		today := days.For(now, m.Timezone, int(m.Rollover))
		out.Members = append(out.Members, MemberProgress{
			UserID: m.ID, Name: m.Name, Emoji: m.Emoji,
			Seen: p.Seen, Learning: p.Learning, Young: p.Young, Mature: p.Mature,
			Unseen: unseen, Reviews7d: a.Reviews, Agains7d: a.Agains,
			Started:          p.Seen > 0,
			Pace:             ComputePace(unseen, newSince[m.ID], PaceWindowDays, today, d.TargetDate),
			InstalledVersion: installed[m.ID],
		})
	}
	slices.SortStableFunc(out.Members, func(a, b MemberProgress) int {
		if a.Mature != b.Mature {
			return int(b.Mature - a.Mature)
		}
		return int(b.Seen - a.Seen)
	})
	return out, nil
}

// Person is a member reference inside word lists.
type Person struct {
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"display_name"`
	Emoji  string    `json:"emoji"`
}

// HardWord is a word several members keep forgetting.
type HardWord struct {
	NoteGUID   string   `json:"note_guid"`
	Label      string   `json:"label"`
	Agains     int      `json:"agains"`
	Struggling []Person `json:"struggling"`
	// People who know it well: ask them for a memory trick.
	Strong []Person `json:"strong"`
	Tips   int32    `json:"tips"` // visible memory tricks for this word (Phase 5)
}

func windowDays(n int) int {
	if n <= 0 {
		return 14
	}
	return min(n, 90)
}

// HardWords ranks the deck's words by how many members are struggling with them.
func (s *Service) HardWords(ctx context.Context, deckID, userID uuid.UUID, nDays, limit int) ([]HardWord, error) {
	d, _, err := s.access(ctx, deckID, userID)
	if err != nil {
		return nil, err
	}
	limit = min(max(limit, 1), 100)
	rows, err := s.DB.DeckStruggles(ctx, database.DeckStrugglesParams{
		GroupDeckID: deckID, GroupID: d.GroupID, Since: s.Now().AddDate(0, 0, -windowDays(nDays)),
	})
	if err != nil {
		return nil, err
	}
	people, err := s.people(ctx, d.GroupID)
	if err != nil {
		return nil, err
	}
	byNote := map[string]*HardWord{}
	var order []string
	for _, r := range rows {
		w, ok := byNote[r.NoteGuid]
		if !ok {
			w = &HardWord{NoteGUID: r.NoteGuid, Label: r.Label}
			byNote[r.NoteGuid] = w
			order = append(order, r.NoteGuid)
		}
		w.Agains += int(r.Agains)
		if p, ok := people[r.UserID]; ok {
			w.Struggling = append(w.Struggling, p)
		}
	}
	words := make([]HardWord, 0, len(order))
	for _, g := range order {
		words = append(words, *byNote[g])
	}
	slices.SortStableFunc(words, func(a, b HardWord) int {
		if len(a.Struggling) != len(b.Struggling) {
			return len(b.Struggling) - len(a.Struggling)
		}
		return b.Agains - a.Agains
	})
	if len(words) > limit {
		words = words[:limit]
	}
	if err := s.addStrong(ctx, d.GroupID, deckID, userID, words, people); err != nil {
		return nil, err
	}
	return words, nil
}

func (s *Service) people(ctx context.Context, groupID uuid.UUID) (map[uuid.UUID]Person, error) {
	members, err := s.Groups.Members(ctx, groupID)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Person, len(members))
	for _, m := range members {
		out[m.ID] = Person{UserID: m.ID, Name: m.Name, Emoji: m.Emoji}
	}
	return out, nil
}

func (s *Service) addStrong(ctx context.Context, groupID, deckID, viewer uuid.UUID, words []HardWord, people map[uuid.UUID]Person) error {
	if len(words) == 0 {
		return nil
	}
	guids := make([]string, len(words))
	idx := map[string]int{}
	for i, w := range words {
		guids[i] = w.NoteGUID
		idx[w.NoteGUID] = i
		words[i].Strong = []Person{}
		if words[i].Struggling == nil {
			words[i].Struggling = []Person{}
		}
	}
	strong, err := s.DB.StrongMembers(ctx, database.StrongMembersParams{GroupID: groupID, Guids: guids})
	if err != nil {
		return err
	}
	counts, err := s.DB.TipCounts(ctx, database.TipCountsParams{GroupDeckID: deckID, Guids: guids, ViewerID: viewer})
	if err != nil {
		return err
	}
	for _, c := range counts {
		words[idx[c.NoteGuid]].Tips = c.Tips
	}
	for _, r := range strong {
		if p, ok := people[r.UserID]; ok {
			i := idx[r.NoteGuid]
			words[i].Strong = append(words[i].Strong, p)
		}
	}
	for i := range words {
		slices.SortFunc(words[i].Strong, func(a, b Person) int { return strings.Compare(a.Name, b.Name) })
	}
	return nil
}

// Struggle is one word one person keeps forgetting.
type Struggle struct {
	NoteGUID     string   `json:"note_guid"`
	Label        string   `json:"label"`
	Agains       int32    `json:"agains"`
	Lapses       int32    `json:"lapses"`
	IntervalDays int32    `json:"interval_days"`
	Tips         int32    `json:"tips"`
	Strong       []Person `json:"strong"`
}

// MemberStruggles lists the words one member is struggling with in this deck,
// with who in the group knows each one well. Hidden if they opted out.
func (s *Service) MemberStruggles(ctx context.Context, deckID, viewer, target uuid.UUID, nDays int) ([]Struggle, bool, error) {
	d, _, err := s.access(ctx, deckID, viewer)
	if err != nil {
		return nil, false, err
	}
	if _, err := s.Groups.Role(ctx, d.GroupID, target); err != nil {
		return nil, false, apperr.NotFound("that person isn't in this group")
	}
	if viewer != target {
		u, err := s.DB.GetUser(ctx, target)
		if err != nil {
			return nil, false, err
		}
		if !u.ShareStruggles {
			return []Struggle{}, true, nil
		}
	}
	rows, err := s.DB.DeckStruggles(ctx, database.DeckStrugglesParams{
		GroupDeckID: deckID, GroupID: d.GroupID, Since: s.Now().AddDate(0, 0, -windowDays(nDays)), OnlyUser: &target,
	})
	if err != nil {
		return nil, false, err
	}
	if len(rows) > 50 {
		rows = rows[:50]
	}
	people, err := s.people(ctx, d.GroupID)
	if err != nil {
		return nil, false, err
	}
	words := make([]HardWord, len(rows))
	for i, r := range rows {
		words[i] = HardWord{NoteGUID: r.NoteGuid}
	}
	if err := s.addStrong(ctx, d.GroupID, deckID, viewer, words, people); err != nil {
		return nil, false, err
	}
	out := make([]Struggle, len(rows))
	for i, r := range rows {
		strong := words[i].Strong[:0:0]
		for _, p := range words[i].Strong {
			if p.UserID != target {
				strong = append(strong, p)
			}
		}
		out[i] = Struggle{NoteGUID: r.NoteGuid, Label: r.Label, Agains: r.Agains, Lapses: r.Lapses, IntervalDays: r.IntervalDays, Strong: strong, Tips: words[i].Tips}
	}
	return out, false, nil
}

// SetSharing turns struggle sharing on or off for the user.
func (s *Service) SetSharing(ctx context.Context, userID uuid.UUID, on bool) error {
	_, err := s.DB.SetShareStruggles(ctx, database.SetShareStrugglesParams{ID: userID, ShareStruggles: on})
	return err
}
