package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"petition/internal/blocks"
	"petition/internal/web/i18n"
)

type adminPetitionData struct {
	i18n.Loc
	AdminEmail         string
	CSRFToken          string
	BypassActive       bool
	CurrentBody        string
	CurrentGoal        *int64
	PetitionOpen       bool
	Saved              bool
	ActiveAdminNav     string
	UnpublishedChanges bool
	ReadOnly           bool
	Rev                int
	LastHash           string
	DocumentJSON       string
}

func (h *Handler) registerPetitionAdminRoutes() {
	h.mux.HandleFunc("GET /admin/petition", h.adminPetitionPage)
	h.mux.HandleFunc("POST /admin/petition/autosave", h.adminJSON(h.adminPetitionAutosave))
	h.mux.HandleFunc("POST /admin/petition/publish", h.adminPost(h.adminPetitionPublish))
	h.mux.HandleFunc("POST /admin/petition/goal", h.adminPost(h.adminPetitionGoal))
	h.mux.HandleFunc("POST /admin/petition/open", h.adminPost(h.adminPetitionOpen))
}

func (h *Handler) adminPetitionPage(w http.ResponseWriter, r *http.Request) {
	adminEmail, ok := h.requireAdmin(w, r)
	if !ok {
		return
	}
	loc := h.adminLoc(r)

	view, err := h.svc.GetPublicView()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	bodyInfo, err := h.svc.GetBodyInfo()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	revInfo, _ := h.svc.GetContentDocumentRev()
	var rev int
	var lastHash string
	if revInfo != nil {
		rev = revInfo.Rev
		lastHash = revInfo.Hash
	}

	unpublishedChanges, _ := h.svc.HasUnpublishedChanges()

	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_petition.html", adminPetitionData{
		Loc:                loc,
		AdminEmail:         adminEmail,
		CSRFToken:          csrfToken,
		BypassActive:       h.bypassActive(),
		CurrentBody:        view.Body,
		CurrentGoal:        view.Goal,
		PetitionOpen:       view.Open,
		ActiveAdminNav:     "petition",
		DocumentJSON:       bodyInfo.WorkingDocJSON,
		UnpublishedChanges: unpublishedChanges,
		Rev:                rev,
		LastHash:           lastHash,
	})
}

func (h *Handler) adminPetitionAutosave(w http.ResponseWriter, r *http.Request, adminEmail string) (interface{}, int, error) {
	var req autosaveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return nil, http.StatusBadRequest, err
	}

	hash := blocks.DocumentDigest(req.Document)

	var doc blocks.Document
	if err := json.Unmarshal(req.Document, &doc); err != nil {
		return nil, http.StatusBadRequest, err
	}

	if !blocks.SchemaSupported(&doc) {
		return nil, http.StatusUnprocessableEntity, fmt.Errorf("document schema %d is not supported by this version", doc.Schema)
	}

	newRev, conflict, err := h.svc.AutosaveEdit(&doc, req.Rev, hash, adminEmail)
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	if conflict != nil {
		return autosaveConflictResponse{
			Rev:     conflict.Rev,
			Hash:    conflict.Hash,
			SavedBy: conflict.SavedBy,
			SavedAt: conflict.SavedAt.Format("2006-01-02T15:04:05Z07:00"),
		}, http.StatusConflict, nil
	}

	return autosaveResponse{Rev: newRev, Hash: hash}, 0, nil
}

func (h *Handler) adminPetitionPublish(w http.ResponseWriter, r *http.Request, adminEmail string) {
	loc := h.adminLoc(r)

	body := r.FormValue("body")
	if body == "" {
		http.Error(w, "body is required", http.StatusUnprocessableEntity)
		return
	}

	var doc *blocks.Document
	if len(body) > 0 && body[0] == '{' {
		var parsed blocks.Document
		if err := json.Unmarshal([]byte(body), &parsed); err == nil {
			doc = &parsed
		}
	}
	if doc == nil {
		http.Error(w, "body must be a valid JSON document", http.StatusUnprocessableEntity)
		return
	}

	// Save the working copy first (ensures what the editor shows is what gets published)
	if err := h.svc.EditBody(doc, adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	// Publish (mints a new Version)
	if _, err := h.svc.PublishBody(adminEmail); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	view, _ := h.svc.GetPublicView()
	bodyInfo, _ := h.svc.GetBodyInfo()
	csrfToken := h.ensureCSRFCookie(w, r)
	h.renderTemplate(w, "admin_petition.html", adminPetitionData{
		Loc:            loc,
		AdminEmail:     adminEmail,
		CSRFToken:      csrfToken,
		BypassActive:   h.bypassActive(),
		CurrentBody:    view.Body,
		CurrentGoal:    view.Goal,
		PetitionOpen:   view.Open,
		Saved:          true,
		ActiveAdminNav: "petition",
		DocumentJSON:   bodyInfo.WorkingDocJSON,
	})
}

func (h *Handler) adminPetitionGoal(w http.ResponseWriter, r *http.Request, adminEmail string) {
	goalStr := r.FormValue("goal")
	if goalStr == "" {
		if err := h.svc.ClearGoal(adminEmail); err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
	} else {
		goal, err := strconv.ParseInt(goalStr, 10, 64)
		if err != nil || goal <= 0 {
			http.Error(w, "goal must be a positive integer", http.StatusUnprocessableEntity)
			return
		}
		if err := h.svc.SetGoal(goal, adminEmail); err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
	}
	http.Redirect(w, r, "/admin/petition", http.StatusSeeOther)
}

func (h *Handler) adminPetitionOpen(w http.ResponseWriter, r *http.Request, adminEmail string) {
	action := r.FormValue("action")
	switch action {
	case "close":
		_ = h.svc.ClosePetition(adminEmail)
	case "open":
		_ = h.svc.OpenPetition(adminEmail)
	}
	http.Redirect(w, r, "/admin/petition", http.StatusSeeOther)
}
