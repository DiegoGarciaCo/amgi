// Package help is how a group helps each other with the words someone keeps
// missing: memory tricks per word, "help me with these" requests, rescue
// suggestions ("you know 6 of Maya's struggling words"), and the safety tools
// that come with user content: report, block, a content filter, owner removal.
package help

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/DiegoGarciaCo/amgi/server/internal/accountability"
	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
	"github.com/DiegoGarciaCo/amgi/server/internal/decks"
	"github.com/DiegoGarciaCo/amgi/server/internal/groups"
	"github.com/DiegoGarciaCo/amgi/server/internal/moderation"
)

// ReportsToHide: a tip reported by this many different people disappears.
const ReportsToHide = 3

// StruggleWindow matches the deck screens' "lately".
const StruggleWindow = 14 * 24 * time.Hour

// MaxHelpWords per request; a request with no words picks your top struggles.
const MaxHelpWords = 10

type Service struct {
	Pool   *pgxpool.Pool
	DB     *database.Queries
	Groups *groups.Service
	Decks  *decks.Service
	Acc    *accountability.Service
	Filter *moderation.Filter
	Log    *slog.Logger
	Now    func() time.Time
}

func New(pool *pgxpool.Pool, grp *groups.Service, dk *decks.Service, acc *accountability.Service, filter *moderation.Filter, log *slog.Logger) *Service {
	return &Service{Pool: pool, DB: database.New(pool), Groups: grp, Decks: dk, Acc: acc, Filter: filter, Log: log, Now: time.Now}
}

// Tip is a memory trick as the app shows it.
type Tip struct {
	ID        uuid.UUID `json:"id"`
	NoteGUID  string    `json:"note_guid"`
	Body      string    `json:"body"`
	Author    Person    `json:"author"`
	Helpful   int32     `json:"helpful"`
	IFoundIt  bool      `json:"i_found_helpful"`
	Mine      bool      `json:"mine"`
	CanDelete bool      `json:"can_delete"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Person is someone in a group.
type Person struct {
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"display_name"`
	Emoji  string    `json:"emoji"`
}

func (s *Service) labels(ctx context.Context, deckID uuid.UUID, guids []string) (map[string]string, error) {
	rows, err := s.DB.DeckNoteLabels(ctx, database.DeckNoteLabelsParams{GroupDeckID: deckID, Guids: guids})
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.NoteGuid] = r.Label
	}
	return out, nil
}

// blockedEither is everyone this person blocked or was blocked by.
func (s *Service) blockedEither(ctx context.Context, userID uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	mine, err := s.DB.ListBlocks(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, b := range mine {
		out[b.ID] = true
	}
	by, err := s.DB.BlockedBy(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, id := range by {
		out[id] = true
	}
	return out, nil
}

// Tips lists the visible memory tricks for one word.
func (s *Service) Tips(ctx context.Context, deckID, viewer uuid.UUID, guid string) ([]Tip, error) {
	d, role, err := s.Decks.Access(ctx, deckID, viewer)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.WordTips(ctx, database.WordTipsParams{GroupDeckID: d.ID, NoteGuid: guid, ViewerID: viewer})
	if err != nil {
		return nil, err
	}
	out := make([]Tip, 0, len(rows))
	for _, r := range rows {
		out = append(out, Tip{
			ID: r.ID, NoteGUID: r.NoteGuid, Body: r.Body, Helpful: r.Helpful, IFoundIt: r.IFoundHelpful,
			Author:    Person{UserID: r.AuthorID, Name: r.AuthorName, Emoji: r.AuthorEmoji},
			Mine:      r.AuthorID == viewer,
			CanDelete: r.AuthorID == viewer || role == "owner",
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		})
	}
	return out, nil
}

// SaveTip posts (or edits) the author's memory trick for a word. A new trick
// pings, privately, everyone in the group stuck on that word.
// ErrTermsFirst: posting needs agreement to the community guidelines (App Review 1.2).
var ErrTermsFirst = apperr.Forbidden("please agree to the community guidelines first")

func (s *Service) SaveTip(ctx context.Context, deckID uuid.UUID, author database.User, guid, body string) (Tip, error) {
	if author.TermsAcceptedAt == nil {
		return Tip{}, ErrTermsFirst
	}
	d, _, err := s.Decks.Access(ctx, deckID, author.ID)
	if err != nil {
		return Tip{}, err
	}
	labels, err := s.labels(ctx, deckID, []string{guid})
	if err != nil {
		return Tip{}, err
	}
	label, ok := labels[guid]
	if !ok {
		return Tip{}, apperr.NotFound("that word isn't in this deck")
	}
	if body, err = s.Filter.Clean(body, 500, "memory trick"); err != nil {
		return Tip{}, err
	}
	t, err := s.DB.UpsertTip(ctx, database.UpsertTipParams{GroupDeckID: deckID, NoteGuid: guid, AuthorID: author.ID, Body: body})
	if err != nil {
		return Tip{}, err
	}
	if t.Inserted {
		if err := s.announceTip(ctx, d, author, t.ID, guid, label); err != nil {
			s.Log.Warn("announce tip", "tip", t.ID, "err", err)
		}
	}
	return Tip{
		ID: t.ID, NoteGUID: t.NoteGuid, Body: t.Body, Mine: true, CanDelete: true,
		Author:    Person{UserID: author.ID, Name: author.DisplayName, Emoji: author.Emoji},
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt,
	}, nil
}

func (s *Service) announceTip(ctx context.Context, d database.GroupDeck, author database.User, tipID uuid.UUID, guid, label string) error {
	// The feed says a trick was shared, not which word (that's card text).
	if _, err := s.DB.InsertActivity(ctx, database.InsertActivityParams{
		GroupID: d.GroupID, ActorID: &author.ID, Kind: "tip",
		Data: jsonRaw(map[string]any{"deck_id": d.ID, "deck": d.Name}),
	}); err != nil {
		return err
	}
	strugglers, err := s.DB.WordStrugglers(ctx, database.WordStrugglersParams{GroupID: d.GroupID, NoteGuid: guid, Since: s.Now().Add(-StruggleWindow)})
	if err != nil {
		return err
	}
	blocked, err := s.blockedEither(ctx, author.ID)
	if err != nil {
		return err
	}
	for _, uid := range strugglers {
		if uid == author.ID || blocked[uid] {
			continue
		}
		u, err := s.DB.GetUser(ctx, uid)
		if err != nil {
			return err
		}
		if _, err := s.Acc.Notify(ctx, s.DB, u, accountability.Note{
			Kind:   accountability.KindTip,
			Title:  fmt.Sprintf("💡 %s shared a memory trick", author.DisplayName),
			Body:   fmt.Sprintf("For “%s”, a word you've been missing.", short(label, 60)),
			Data:   map[string]any{"group_id": d.GroupID.String(), "deck_id": d.ID.String(), "note_guid": guid},
			Dedupe: fmt.Sprintf("tip:%s:%s", tipID, uid),
		}); err != nil {
			return err
		}
	}
	return nil
}

func short(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// tipAccess loads a tip and checks the viewer is in its deck's group.
func (s *Service) tipAccess(ctx context.Context, tipID, viewer uuid.UUID) (database.DeckTip, database.GroupDeck, string, error) {
	t, err := s.DB.GetTip(ctx, tipID)
	if dbx.IsNoRows(err) {
		return t, database.GroupDeck{}, "", apperr.NotFound("that memory trick is gone")
	}
	if err != nil {
		return t, database.GroupDeck{}, "", err
	}
	d, role, err := s.Decks.Access(ctx, t.GroupDeckID, viewer)
	if apperr.Is404(err) {
		return t, d, "", apperr.NotFound("that memory trick is gone")
	}
	return t, d, role, err
}

// DeleteTip removes a trick: its author, or the group owner (moderation).
func (s *Service) DeleteTip(ctx context.Context, tipID, viewer uuid.UUID) error {
	t, _, role, err := s.tipAccess(ctx, tipID, viewer)
	if err != nil {
		return err
	}
	if t.AuthorID != viewer && role != "owner" {
		return apperr.Forbidden("only its author or the group owner can remove a memory trick")
	}
	return s.DB.DeleteTip(ctx, tipID)
}

// SetHelpful marks (or unmarks) a trick as helpful; returns the new count.
func (s *Service) SetHelpful(ctx context.Context, tipID, viewer uuid.UUID, on bool) (int32, error) {
	t, _, _, err := s.tipAccess(ctx, tipID, viewer)
	if err != nil {
		return 0, err
	}
	if t.AuthorID == viewer {
		return 0, apperr.BadRequest("you can't vote for your own trick")
	}
	if on {
		err = s.DB.AddTipVote(ctx, database.AddTipVoteParams{TipID: tipID, UserID: viewer})
	} else {
		err = s.DB.RemoveTipVote(ctx, database.RemoveTipVoteParams{TipID: tipID, UserID: viewer})
	}
	if err != nil {
		return 0, err
	}
	return s.DB.CountTipVotes(ctx, tipID)
}

// Report flags a trick. Enough reports hide it; the group owner is told either way.
func (s *Service) Report(ctx context.Context, tipID uuid.UUID, reporter database.User, reason string) (hidden bool, err error) {
	t, d, _, err := s.tipAccess(ctx, tipID, reporter.ID)
	if err != nil {
		return false, err
	}
	if t.AuthorID == reporter.ID {
		return false, apperr.BadRequest("delete your own trick instead")
	}
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 300 {
		reason = string([]rune(reason)[:300])
	}
	n, err := s.DB.AddTipReport(ctx, database.AddTipReportParams{TipID: tipID, ReporterID: reporter.ID, Reason: reason})
	if err != nil || n == 0 {
		return t.Hidden, err // already reported by this person
	}
	count, err := s.DB.CountTipReports(ctx, tipID)
	if err != nil {
		return false, err
	}
	hidden = t.Hidden
	if count >= ReportsToHide && !t.Hidden {
		if err := s.DB.HideTip(ctx, tipID); err != nil {
			return false, err
		}
		hidden = true
	}
	g, err := s.DB.GetGroup(ctx, d.GroupID)
	if err != nil {
		return hidden, err
	}
	owner, err := s.DB.GetUser(ctx, g.OwnerID)
	if err != nil {
		return hidden, err
	}
	status := "Review it in the deck's words."
	if hidden {
		status = "It's hidden now; delete it or leave it hidden."
	}
	_, err = s.Acc.Notify(ctx, s.DB, owner, accountability.Note{
		Kind:   accountability.KindModeration,
		Title:  "🚩 A memory trick was reported in " + g.Name,
		Body:   fmt.Sprintf("“%s” in %s. %s", short(t.Body, 60), d.Name, status),
		Data:   map[string]any{"group_id": g.ID.String(), "deck_id": d.ID.String(), "tip_id": t.ID.String()},
		Dedupe: fmt.Sprintf("report:%s:%s", tipID, reporter.ID),
	})
	return hidden, err
}

// Block hides someone's tips, help requests and feed items from you, and stops
// their nudges and cheers. They aren't told.
func (s *Service) Block(ctx context.Context, blocker, blocked uuid.UUID) error {
	if blocker == blocked {
		return apperr.BadRequest("you can't block yourself")
	}
	if _, err := s.DB.GetUser(ctx, blocked); dbx.IsNoRows(err) {
		return apperr.NotFound("person not found")
	} else if err != nil {
		return err
	}
	return s.DB.BlockUser(ctx, database.BlockUserParams{BlockerID: blocker, BlockedID: blocked})
}

// Unblock undoes Block.
func (s *Service) Unblock(ctx context.Context, blocker, blocked uuid.UUID) error {
	return s.DB.UnblockUser(ctx, database.UnblockUserParams{BlockerID: blocker, BlockedID: blocked})
}

// Blocks lists who the user blocked.
func (s *Service) Blocks(ctx context.Context, userID uuid.UUID) ([]Person, error) {
	rows, err := s.DB.ListBlocks(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]Person, 0, len(rows))
	for _, r := range rows {
		out = append(out, Person{UserID: r.ID, Name: r.DisplayName, Emoji: r.Emoji})
	}
	return out, nil
}
