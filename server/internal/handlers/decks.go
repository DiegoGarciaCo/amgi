package handlers

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/DiegoGarciaCo/amgi/server/internal/decks"
)

type deckRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
}

// HandleListDecks lists a group's decks.
func (cfg *apiCfg) HandleListDecks(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	rows, err := cfg.Decks.List(r.Context(), id, currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]any{"decks": rows})
}

// HandleCreateDeck adds a deck to a group. Upload the .apkg and note list next.
func (cfg *apiCfg) HandleCreateDeck(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req deckRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	if req.Name == nil {
		respondError(w, r, badRequest("name is required"))
		return
	}
	desc := ""
	if req.Description != nil {
		desc = *req.Description
	}
	d, err := cfg.Decks.Create(r.Context(), id, currentUser(r).ID, *req.Name, desc)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusCreated, d)
}

// HandleGetDeck returns a deck with every member's progress.
func (cfg *apiCfg) HandleGetDeck(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	d, err := cfg.Decks.Detail(r.Context(), id, currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, d)
}

// HandleUpdateDeck renames a deck.
func (cfg *apiCfg) HandleUpdateDeck(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req deckRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	d, err := cfg.Decks.Update(r.Context(), id, currentUser(r).ID, req.Name, req.Description)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, d)
}

// HandleDeleteDeck removes a deck from the group.
func (cfg *apiCfg) HandleDeleteDeck(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Decks.Delete(r.Context(), id, currentUser(r).ID); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleUploadPackage stores the deck's .apkg (raw request body).
func (cfg *apiCfg) HandleUploadPackage(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	// Big decks with audio take a while over a home connection.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(30 * time.Minute))
	_ = rc.SetWriteDeadline(time.Now().Add(31 * time.Minute))
	d, err := cfg.Decks.SavePackage(r.Context(), id, currentUser(r).ID, r.Body)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, d)
}

// HandleDownloadPackage streams the deck's .apkg to a member.
func (cfg *apiCfg) HandleDownloadPackage(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	d, f, err := cfg.Decks.OpenPackage(r.Context(), id, currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	defer f.Close()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(30 * time.Minute))
	name := strings.Map(func(c rune) rune {
		if c == '"' || c == '\\' || c < 32 {
			return '_'
		}
		return c
	}, d.Name)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.apkg"`, name))
	if d.PackageSha256 != nil {
		w.Header().Set("ETag", `"`+*d.PackageSha256+`"`)
	}
	w.Header().Set("X-Deck-Version", strconv.Itoa(int(d.Version)))
	st, err := f.Stat()
	if err != nil {
		respondInternalError(w, r, err)
		return
	}
	http.ServeContent(w, r, name+".apkg", st.ModTime(), f)
}

type notesRequest struct {
	Notes []decks.Note `json:"notes"`
}

// HandleSetNotes replaces the deck's note list (GUID + label per note).
func (cfg *apiCfg) HandleSetNotes(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req notesRequest
	if err := decodeJSONLimit(w, r, &req, 16<<20); err != nil {
		respondError(w, r, err)
		return
	}
	d, err := cfg.Decks.SetNotes(r.Context(), id, currentUser(r).ID, req.Notes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, d)
}

func intQuery(r *http.Request, name string, def int) (int, error) {
	v := r.URL.Query().Get(name)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, badRequest("%s must be a number", name)
	}
	return n, nil
}

// HandleHardWords lists the words the group struggles with most (?days=14&limit=20).
func (cfg *apiCfg) HandleHardWords(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	nDays, err := intQuery(r, "days", 14)
	if err != nil {
		respondError(w, r, err)
		return
	}
	limit, err := intQuery(r, "limit", 20)
	if err != nil {
		respondError(w, r, err)
		return
	}
	words, err := cfg.Decks.HardWords(r.Context(), id, currentUser(r).ID, nDays, limit)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]any{"words": words})
}

// HandleMemberStruggles lists the words one member is struggling with (?days=14).
func (cfg *apiCfg) HandleMemberStruggles(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	target, err := pathUUID(r, "userID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	nDays, err := intQuery(r, "days", 14)
	if err != nil {
		respondError(w, r, err)
		return
	}
	words, hidden, err := cfg.Decks.MemberStruggles(r.Context(), id, currentUser(r).ID, target, nDays)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]any{"words": words, "hidden": hidden})
}
