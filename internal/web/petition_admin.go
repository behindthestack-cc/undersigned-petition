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
	CurrentGoal        *int64
	PetitionOpen       bool
	ActiveAdminNav     string
	UnpublishedChanges bool
	Rev                int
	LastHash           string
	DocumentJSON       string
	PublishBanner      string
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
		CurrentGoal:        view.Goal,
		PetitionOpen:       view.Open,
		ActiveAdminNav:     "petition",
		DocumentJSON:       bodyInfo.WorkingDocJSON,
		UnpublishedChanges: unpublishedChanges,
		Rev:                rev,
		LastHash:           lastHash,
		PublishBanner:      publishBanner(loc, r.URL.Query().Get("publish")),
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
	rev, err := strconv.Atoi(r.FormValue("rev"))
	if err != nil {
		http.Redirect(w, r, "/admin/petition?publish="+publishCodeConflict, http.StatusSeeOther)
		return
	}

	err = h.svc.PublishPetition(rev, adminEmail)
	code := publishOutcomeCode(err)
	if err != nil && code == "" {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	redirectURL := "/admin/petition"
	if code != "" {
		redirectURL += "?publish=" + code
	}
	http.Redirect(w, r, redirectURL, http.StatusSeeOther)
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
