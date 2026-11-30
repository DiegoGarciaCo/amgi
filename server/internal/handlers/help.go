package handlers

import (
	"net/http"
)

// Note GUIDs can contain '/', '#' and '?', so words travel in query strings and
// bodies, never in the path.

// HandleWordTips lists a word's memory tricks (?guid=).
func (cfg *apiCfg) HandleWordTips(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	guid := r.URL.Query().Get("guid")
	if guid == "" {
		respondError(w, r, badRequest("guid is required"))
		return
	}
	tips, err := cfg.Help.Tips(r.Context(), id, currentUser(r).ID, guid)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]any{"tips": tips})
}

type tipRequest struct {
	NoteGUID string `json:"note_guid"`
	Body     string `json:"body"`
}

// HandleSaveTip posts or edits the caller's trick for a word.
func (cfg *apiCfg) HandleSaveTip(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req tipRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	tip, err := cfg.Help.SaveTip(r.Context(), id, currentUser(r), req.NoteGUID, req.Body)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, tip)
}

// HandleDeleteTip removes a trick (author or group owner).
func (cfg *apiCfg) HandleDeleteTip(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "tipID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Help.DeleteTip(r.Context(), id, currentUser(r).ID); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type helpfulRequest struct {
	Helpful bool `json:"helpful"`
}

// HandleTipHelpful marks a trick helpful (or not).
func (cfg *apiCfg) HandleTipHelpful(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "tipID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req helpfulRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	n, err := cfg.Help.SetHelpful(r.Context(), id, currentUser(r).ID, req.Helpful)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]any{"helpful": n})
}

type reportRequest struct {
	Reason string `json:"reason"`
}

// HandleReportTip flags a trick for the group owner.
func (cfg *apiCfg) HandleReportTip(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "tipID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req reportRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	hidden, err := cfg.Help.Report(r.Context(), id, currentUser(r), req.Reason)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]any{"hidden": hidden})
}

type askHelpRequest struct {
	NoteGUIDs []string `json:"note_guids"` // empty = my current struggles
	Message   string   `json:"message"`
}

// HandleAskForHelp shares the caller's stuck words with the group.
func (cfg *apiCfg) HandleAskForHelp(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req askHelpRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	h, err := cfg.Help.AskForHelp(r.Context(), id, currentUser(r), req.NoteGUIDs, req.Message)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusCreated, h)
}

// HandleOpenHelp lists a deck's open help requests.
func (cfg *apiCfg) HandleOpenHelp(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	reqs, err := cfg.Help.OpenRequests(r.Context(), id, currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]any{"requests": reqs})
}

// HandleResolveHelp closes the caller's own request.
func (cfg *apiCfg) HandleResolveHelp(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "helpID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Help.Resolve(r.Context(), id, currentUser(r).ID); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleSuggestions lists ways the caller could help someone in the group now.
func (cfg *apiCfg) HandleSuggestions(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	s, err := cfg.Help.Suggestions(r.Context(), id, currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]any{"suggestions": s})
}

// HandleListBlocks lists who the caller blocked.
func (cfg *apiCfg) HandleListBlocks(w http.ResponseWriter, r *http.Request) {
	people, err := cfg.Help.Blocks(r.Context(), currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]any{"blocked": people})
}

// HandleBlock blocks someone.
func (cfg *apiCfg) HandleBlock(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "userID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Help.Block(r.Context(), currentUser(r).ID, id); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleUnblock unblocks someone.
func (cfg *apiCfg) HandleUnblock(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "userID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Help.Unblock(r.Context(), currentUser(r).ID, id); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type targetRequest struct {
	TargetDate *string `json:"target_date"` // YYYY-MM-DD, or null to clear
}

// HandleSetDeckTarget sets the group's "finish by" date for a deck.
func (cfg *apiCfg) HandleSetDeckTarget(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req targetRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	if _, err := cfg.Decks.SetTarget(r.Context(), id, currentUser(r).ID, req.TargetDate); err != nil {
		respondError(w, r, err)
		return
	}
	cfg.HandleGetDeck(w, r)
}

type installedRequest struct {
	Version int32 `json:"version"`
}

// HandleMarkInstalled records the package version the caller imported.
func (cfg *apiCfg) HandleMarkInstalled(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "deckID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req installedRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Decks.MarkInstalled(r.Context(), id, currentUser(r).ID, req.Version); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
