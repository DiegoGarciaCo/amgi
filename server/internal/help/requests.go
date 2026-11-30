package help

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/DiegoGarciaCo/amgi/server/internal/accountability"
	"github.com/DiegoGarciaCo/amgi/server/internal/apperr"
	"github.com/DiegoGarciaCo/amgi/server/internal/database"
	"github.com/DiegoGarciaCo/amgi/server/internal/dbx"
)

// HelpOpenFor is how long an unresolved request stays on the deck screen.
const HelpOpenFor = 14 * 24 * time.Hour

func jsonRaw(v map[string]any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// Word is one word in a request or suggestion.
type Word struct {
	NoteGUID string `json:"note_guid"`
	Label    string `json:"label"`
	Tips     int32  `json:"tips"`
	IKnowIt  bool   `json:"i_know_it"`
	ITipped  bool   `json:"i_tipped"`
}

// Request is an open "help me with these".
type Request struct {
	ID        uuid.UUID `json:"id"`
	From      Person    `json:"from"`
	Message   string    `json:"message"`
	Words     []Word    `json:"words"`
	Mine      bool      `json:"mine"`
	CreatedAt time.Time `json:"created_at"`
}

// AskForHelp shares the words the asker is stuck on with the group. With no
// words given, their current top struggles are used. Sharing them here is the
// asker's choice, so it works even with word-level sharing off. Once a day per deck.
func (s *Service) AskForHelp(ctx context.Context, deckID uuid.UUID, asker database.User, guids []string, message string) (Request, error) {
	if asker.TermsAcceptedAt == nil {
		return Request{}, ErrTermsFirst
	}
	d, _, err := s.Decks.Access(ctx, deckID, asker.ID)
	if err != nil {
		return Request{}, err
	}
	if strings.TrimSpace(message) != "" {
		if message, err = s.Filter.Clean(message, 300, "message"); err != nil {
			return Request{}, err
		}
	} else {
		message = ""
	}
	recent, err := s.DB.RecentHelpRequests(ctx, database.RecentHelpRequestsParams{GroupDeckID: deckID, UserID: asker.ID, Since: s.Now().Add(-20 * time.Hour)})
	if err != nil {
		return Request{}, err
	}
	if recent > 0 {
		return Request{}, apperr.TooMany("you already asked for help with this deck today")
	}
	if len(guids) == 0 {
		rows, err := s.DB.DeckStruggles(ctx, database.DeckStrugglesParams{
			GroupDeckID: deckID, GroupID: d.GroupID, Since: s.Now().Add(-StruggleWindow), OnlyUser: &asker.ID,
		})
		if err != nil {
			return Request{}, err
		}
		for _, r := range rows {
			guids = append(guids, r.NoteGuid)
		}
		if len(guids) == 0 {
			return Request{}, apperr.BadRequest("you're not stuck on any words in this deck right now 🎉")
		}
	}
	slices.Sort(guids)
	guids = slices.Compact(guids)
	if len(guids) > MaxHelpWords {
		guids = guids[:MaxHelpWords]
	}
	labels, err := s.labels(ctx, deckID, guids)
	if err != nil {
		return Request{}, err
	}
	kept := guids[:0]
	for _, g := range guids {
		if _, ok := labels[g]; ok {
			kept = append(kept, g)
		}
	}
	if len(kept) == 0 {
		return Request{}, apperr.BadRequest("none of those words are in this deck")
	}
	h, err := s.DB.CreateHelpRequest(ctx, database.CreateHelpRequestParams{GroupDeckID: deckID, UserID: asker.ID, NoteGuids: kept, Message: message})
	if err != nil {
		return Request{}, err
	}
	if err := s.announceHelp(ctx, d, asker, h); err != nil {
		s.Log.Warn("announce help", "help", h.ID, "err", err)
	}
	reqs, err := s.requests(ctx, d, asker.ID, []database.OpenHelpRequestsRow{{
		ID: h.ID, UserID: asker.ID, NoteGuids: h.NoteGuids, Message: h.Message, CreatedAt: h.CreatedAt,
		DisplayName: asker.DisplayName, Emoji: asker.Emoji,
	}})
	if err != nil || len(reqs) == 0 {
		return Request{}, err
	}
	return reqs[0], nil
}

// announceHelp: a feed line (no word text) and a push to whoever knows the words
// well, or the whole group if nobody does yet.
func (s *Service) announceHelp(ctx context.Context, d database.GroupDeck, asker database.User, h database.HelpRequest) error {
	if _, err := s.DB.InsertActivity(ctx, database.InsertActivityParams{
		GroupID: d.GroupID, ActorID: &asker.ID, Kind: "help_request",
		Data: jsonRaw(map[string]any{"deck_id": d.ID, "deck": d.Name, "words": len(h.NoteGuids)}),
	}); err != nil {
		return err
	}
	helpers, err := s.DB.StrongForWords(ctx, database.StrongForWordsParams{GroupID: d.GroupID, Guids: h.NoteGuids})
	if err != nil {
		return err
	}
	if len(helpers) == 0 {
		members, err := s.Groups.Members(ctx, d.GroupID)
		if err != nil {
			return err
		}
		for _, m := range members {
			helpers = append(helpers, m.ID)
		}
	}
	blocked, err := s.blockedEither(ctx, asker.ID)
	if err != nil {
		return err
	}
	for _, uid := range helpers {
		if uid == asker.ID || blocked[uid] {
			continue
		}
		u, err := s.DB.GetUser(ctx, uid)
		if err != nil {
			return err
		}
		if _, err := s.Acc.Notify(ctx, s.DB, u, accountability.Note{
			Kind:   accountability.KindTip,
			Title:  fmt.Sprintf("🙋 %s asked for help", asker.DisplayName),
			Body:   fmt.Sprintf("%d word%s in %s. Got a memory trick?", len(h.NoteGuids), plural(len(h.NoteGuids)), d.Name),
			Data:   map[string]any{"group_id": d.GroupID.String(), "deck_id": d.ID.String(), "help_id": h.ID.String()},
			Dedupe: fmt.Sprintf("help:%s:%s", h.ID, uid),
		}); err != nil {
			return err
		}
	}
	return nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// OpenRequests lists the deck's unresolved requests (last two weeks).
func (s *Service) OpenRequests(ctx context.Context, deckID, viewer uuid.UUID) ([]Request, error) {
	d, _, err := s.Decks.Access(ctx, deckID, viewer)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.OpenHelpRequests(ctx, database.OpenHelpRequestsParams{GroupDeckID: deckID, Since: s.Now().Add(-HelpOpenFor), ViewerID: viewer})
	if err != nil {
		return nil, err
	}
	return s.requests(ctx, d, viewer, rows)
}

func (s *Service) requests(ctx context.Context, d database.GroupDeck, viewer uuid.UUID, rows []database.OpenHelpRequestsRow) ([]Request, error) {
	var all []string
	for _, r := range rows {
		all = append(all, r.NoteGuids...)
	}
	if len(all) == 0 {
		return []Request{}, nil
	}
	labels, err := s.labels(ctx, d.ID, all)
	if err != nil {
		return nil, err
	}
	counts, err := s.DB.TipCounts(ctx, database.TipCountsParams{GroupDeckID: d.ID, Guids: all, ViewerID: viewer})
	if err != nil {
		return nil, err
	}
	tips := map[string]int32{}
	for _, c := range counts {
		tips[c.NoteGuid] = c.Tips
	}
	strong, err := s.DB.MyStrongNotes(ctx, database.MyStrongNotesParams{UserID: viewer, Guids: all})
	if err != nil {
		return nil, err
	}
	mineTipped, err := s.DB.MyTipGuids(ctx, database.MyTipGuidsParams{GroupDeckID: d.ID, AuthorID: viewer})
	if err != nil {
		return nil, err
	}
	out := make([]Request, 0, len(rows))
	for _, r := range rows {
		req := Request{
			ID: r.ID, Message: r.Message, Mine: r.UserID == viewer, CreatedAt: r.CreatedAt,
			From: Person{UserID: r.UserID, Name: r.DisplayName, Emoji: r.Emoji},
		}
		for _, g := range r.NoteGuids {
			label, ok := labels[g]
			if !ok {
				continue // dropped from the deck since
			}
			req.Words = append(req.Words, Word{
				NoteGUID: g, Label: label, Tips: tips[g],
				IKnowIt: slices.Contains(strong, g), ITipped: slices.Contains(mineTipped, g),
			})
		}
		if len(req.Words) > 0 {
			out = append(out, req)
		}
	}
	return out, nil
}

// Resolve closes the asker's own request.
func (s *Service) Resolve(ctx context.Context, helpID, viewer uuid.UUID) error {
	h, err := s.DB.GetHelpRequest(ctx, helpID)
	if dbx.IsNoRows(err) {
		return apperr.NotFound("request not found")
	}
	if err != nil {
		return err
	}
	if h.UserID != viewer {
		return apperr.Forbidden("only the person who asked can close a request")
	}
	return s.DB.ResolveHelpRequest(ctx, helpID)
}

// Suggestion is a way the viewer could help right now.
type Suggestion struct {
	Kind     string     `json:"kind"` // help (they asked) | rescue (they're struggling, you know it)
	Person   Person     `json:"person"`
	DeckID   uuid.UUID  `json:"deck_id"`
	DeckName string     `json:"deck_name"`
	HelpID   *uuid.UUID `json:"help_id,omitempty"`
	Words    []Word     `json:"words"`
	Message  string     `json:"message"`
}

// Suggestions finds words the viewer knows well that someone in the group is
// stuck on (and shares), plus open requests they could answer. Words the
// viewer already left a trick for are skipped.
func (s *Service) Suggestions(ctx context.Context, groupID, viewer uuid.UUID) ([]Suggestion, error) {
	if _, err := s.Groups.Role(ctx, groupID, viewer); err != nil {
		return nil, err
	}
	deckRows, err := s.DB.ListGroupDecks(ctx, database.ListGroupDecksParams{GroupID: groupID, UserID: viewer})
	if err != nil {
		return nil, err
	}
	people, err := s.Groups.Members(ctx, groupID)
	if err != nil {
		return nil, err
	}
	byID := map[uuid.UUID]Person{}
	for _, m := range people {
		byID[m.ID] = Person{UserID: m.ID, Name: m.Name, Emoji: m.Emoji}
	}
	blocked, err := s.blockedEither(ctx, viewer)
	if err != nil {
		return nil, err
	}
	var help, rescue []Suggestion
	for _, dr := range deckRows {
		d, _, err := s.Decks.Access(ctx, dr.ID, viewer)
		if err != nil {
			return nil, err
		}
		reqs, err := s.OpenRequests(ctx, d.ID, viewer)
		if err != nil {
			return nil, err
		}
		for _, r := range reqs {
			if r.Mine || blocked[r.From.UserID] {
				continue
			}
			var canHelp []Word
			for _, w := range r.Words {
				if w.IKnowIt && !w.ITipped {
					canHelp = append(canHelp, w)
				}
			}
			if len(canHelp) > 0 {
				id := r.ID
				help = append(help, Suggestion{
					Kind: "help", Person: r.From, DeckID: d.ID, DeckName: d.Name, HelpID: &id, Words: canHelp,
					Message: fmt.Sprintf("%s asked for help. You know %d of the words well.", r.From.Name, len(canHelp)),
				})
			}
		}
		rows, err := s.DB.DeckStruggles(ctx, database.DeckStrugglesParams{GroupDeckID: d.ID, GroupID: groupID, Since: s.Now().Add(-StruggleWindow)})
		if err != nil {
			return nil, err
		}
		var guids []string
		for _, r := range rows {
			guids = append(guids, r.NoteGuid)
		}
		if len(guids) == 0 {
			continue
		}
		strong, err := s.DB.MyStrongNotes(ctx, database.MyStrongNotesParams{UserID: viewer, Guids: guids})
		if err != nil {
			return nil, err
		}
		tipped, err := s.DB.MyTipGuids(ctx, database.MyTipGuidsParams{GroupDeckID: d.ID, AuthorID: viewer})
		if err != nil {
			return nil, err
		}
		perPerson := map[uuid.UUID][]Word{}
		var order []uuid.UUID
		for _, r := range rows {
			if r.UserID == viewer || blocked[r.UserID] || !slices.Contains(strong, r.NoteGuid) || slices.Contains(tipped, r.NoteGuid) {
				continue
			}
			if _, ok := perPerson[r.UserID]; !ok {
				order = append(order, r.UserID)
			}
			perPerson[r.UserID] = append(perPerson[r.UserID], Word{NoteGUID: r.NoteGuid, Label: r.Label, IKnowIt: true})
		}
		for _, uid := range order {
			p, ok := byID[uid]
			if !ok {
				continue
			}
			ws := perPerson[uid]
			rescue = append(rescue, Suggestion{
				Kind: "rescue", Person: p, DeckID: d.ID, DeckName: d.Name, Words: ws,
				Message: fmt.Sprintf("You know %d of %s's struggling words well. Share a trick?", len(ws), p.Name),
			})
		}
	}
	slices.SortStableFunc(rescue, func(a, b Suggestion) int { return len(b.Words) - len(a.Words) })
	out := append(help, rescue...)
	if len(out) > 20 {
		out = out[:20]
	}
	if out == nil {
		out = []Suggestion{}
	}
	return out, nil
}
