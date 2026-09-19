package web

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"

	"petition/internal/blocks"
)

// autosaveRequest is the JSON body for an autosave.
type autosaveRequest struct {
	Document json.RawMessage `json:"document"`
	Rev      int             `json:"rev"`
}

// autosaveResponse is the JSON response on success.
type autosaveResponse struct {
	Rev  int    `json:"rev"`
	Hash string `json:"hash"`
}

// autosaveCreateResponse extends autosaveResponse with the new article ID.
type autosaveCreateResponse struct {
	ID   int64  `json:"id"`
	Rev  int    `json:"rev"`
	Hash string `json:"hash"`
}

// autosaveConflictResponse is the JSON response on a 409 conflict.
type autosaveConflictResponse struct {
	Rev     int    `json:"rev"`
	Hash    string `json:"hash"`
	SavedBy string `json:"saved_by"`
	SavedAt string `json:"saved_at"`
}

// adminJSON wraps an admin POST handler that consumes a JSON body and checks
// CSRF via the X-CSRF-Token header. After the wrapped handler returns, it
// writes the returned interface{} as JSON.
func (h *Handler) adminJSON(next func(w http.ResponseWriter, r *http.Request, adminEmail string) (interface{}, int, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		adminEmail, ok := h.requireAdmin(w, r)
		if !ok {
			return
		}

		// CSRF via X-CSRF-Token header
		headerToken := r.Header.Get("X-CSRF-Token")
		cookie, err := r.Cookie("csrf_token")
		if err != nil || cookie.Value == "" || cookie.Value != headerToken {
			http.Error(w, "invalid CSRF token", http.StatusForbidden)
			return
		}

		result, status, handlerErr := next(w, r, adminEmail)
		if handlerErr != nil {
			http.Error(w, handlerErr.Error(), status)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if status != 0 {
			w.WriteHeader(status)
		}
		if result != nil {
			if err := json.NewEncoder(w).Encode(result); err != nil {
				log.Printf("encode JSON response: %v", err)
			}
		}
	}
}

// adminArticleAutosaveCreate handles the first autosave: POST /admin/articles/autosave
// Creates the article and returns {id, rev, hash}.
func (h *Handler) adminArticleAutosaveCreate(w http.ResponseWriter, r *http.Request, adminEmail string) (interface{}, int, error) {
	var req autosaveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return nil, http.StatusBadRequest, err
	}

	// Compute digest over raw document bytes as received
	hash := blocks.DocumentDigest(req.Document)

	var doc blocks.Document
	if err := json.Unmarshal(req.Document, &doc); err != nil {
		return nil, http.StatusBadRequest, err
	}

	// Reject documents with a schema this build does not understand
	if !blocks.SchemaSupported(&doc) {
		return nil, http.StatusUnprocessableEntity, fmt.Errorf("document schema %d is not supported by this version", doc.Schema)
	}

	id, rev, _, err := h.articles.AutosaveCreate(&doc, adminEmail)
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}

	return autosaveCreateResponse{ID: id, Rev: rev, Hash: hash}, 0, nil
}

// adminArticleAutosaveSave handles subsequent autosaves: POST /admin/articles/{id}/autosave
// Updates the working copy and returns {rev, hash}, or 409 with conflict info.
func (h *Handler) adminArticleAutosaveEdit(w http.ResponseWriter, r *http.Request, adminEmail string) (interface{}, int, error) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		return nil, http.StatusNotFound, err
	}

	var req autosaveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return nil, http.StatusBadRequest, err
	}

	// Compute digest over raw document bytes as received
	hash := blocks.DocumentDigest(req.Document)

	var doc blocks.Document
	if err := json.Unmarshal(req.Document, &doc); err != nil {
		return nil, http.StatusBadRequest, err
	}

	// Reject documents with a schema this build does not understand
	if !blocks.SchemaSupported(&doc) {
		return nil, http.StatusUnprocessableEntity, fmt.Errorf("document schema %d is not supported by this version", doc.Schema)
	}

	newRev, conflict, err := h.articles.AutosaveEdit(id, &doc, req.Rev, hash, adminEmail)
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
