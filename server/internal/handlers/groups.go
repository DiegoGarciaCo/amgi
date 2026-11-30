package handlers

import (
	"net/http"
)

type createGroupRequest struct {
	Name  string `json:"name"`
	Emoji string `json:"emoji"`
}

// HandleListGroups lists the signed-in user's groups.
func (cfg *apiCfg) HandleListGroups(w http.ResponseWriter, r *http.Request) {
	rows, err := cfg.DB.ListUserGroups(r.Context(), currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]any{"groups": rows})
}

// HandleCreateGroup makes a group owned by the caller.
func (cfg *apiCfg) HandleCreateGroup(w http.ResponseWriter, r *http.Request) {
	var req createGroupRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	g, err := cfg.Groups.Create(r.Context(), currentUser(r), req.Name, req.Emoji)
	if err != nil {
		respondError(w, r, err)
		return
	}
	d, err := cfg.Groups.Detail(r.Context(), g.ID, currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusCreated, d)
}

// HandleGetGroup returns a group with its members (members only).
func (cfg *apiCfg) HandleGetGroup(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	d, err := cfg.Groups.Detail(r.Context(), id, currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, d)
}

type updateGroupRequest struct {
	Name  *string `json:"name"`
	Emoji *string `json:"emoji"`
}

// HandleUpdateGroup renames a group (owner only).
func (cfg *apiCfg) HandleUpdateGroup(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	var req updateGroupRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	if _, err := cfg.Groups.Update(r.Context(), id, currentUser(r).ID, req.Name, req.Emoji); err != nil {
		respondError(w, r, err)
		return
	}
	cfg.HandleGetGroup(w, r)
}

// HandleDeleteGroup deletes a group for everyone (owner only).
func (cfg *apiCfg) HandleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Groups.Delete(r.Context(), id, currentUser(r).ID); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type joinGroupRequest struct {
	Code string `json:"code"`
}

// HandleJoinGroup joins the group with this invite code.
func (cfg *apiCfg) HandleJoinGroup(w http.ResponseWriter, r *http.Request) {
	var req joinGroupRequest
	if err := decodeJSON(w, r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	g, err := cfg.Groups.Join(r.Context(), currentUser(r), req.Code)
	if err != nil {
		respondError(w, r, err)
		return
	}
	d, err := cfg.Groups.Detail(r.Context(), g.ID, currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, d)
}

// HandleLeaveGroup takes the caller out of a group.
func (cfg *apiCfg) HandleLeaveGroup(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Groups.Leave(r.Context(), id, currentUser(r).ID); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleRemoveMember lets the owner remove someone.
func (cfg *apiCfg) HandleRemoveMember(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	target, err := pathUUID(r, "userID")
	if err != nil {
		respondError(w, r, err)
		return
	}
	if err := cfg.Groups.Remove(r.Context(), id, currentUser(r).ID, target); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// HandleRotateInvite replaces the invite code (owner only).
func (cfg *apiCfg) HandleRotateInvite(w http.ResponseWriter, r *http.Request) {
	id, err := pathUUID(r, "id")
	if err != nil {
		respondError(w, r, err)
		return
	}
	g, err := cfg.Groups.RotateInvite(r.Context(), id, currentUser(r).ID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respondWithJSON(w, http.StatusOK, map[string]string{"invite_code": g.InviteCode})
}
