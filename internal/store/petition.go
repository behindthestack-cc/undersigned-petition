package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"petition/internal/blocks"
)

type PetitionStore struct {
	db *sql.DB
}

func NewPetitionStore(db *sql.DB) *PetitionStore {
	return &PetitionStore{db: db}
}

type PublicData struct {
	Body           string
	Summary        string
	ConfirmedCount int
	Goal           *int64
	Open           bool
	ResolvedLocale string
	Stale          bool
}

// latestVersionID returns the ID of the most recent PetitionVersion row.
func (s *PetitionStore) latestVersionID() (int64, error) {
	var id int64
	if err := s.db.QueryRow(`
		SELECT id FROM petition_versions
		WHERE petition_id = (SELECT id FROM petitions ORDER BY id LIMIT 1)
		ORDER BY created_at DESC, id DESC LIMIT 1
	`).Scan(&id); err != nil {
		return 0, fmt.Errorf("latest version: %w", err)
	}
	return id, nil
}

// EditPetitionBody upserts the Working Copy content_document for the latest
// PetitionVersion. No audit entry is written (autosave is not audited).
func (s *PetitionStore) EditPetitionBody(doc *blocks.Document, hash, actor string, now time.Time) (newRev int, err error) {
	versionID, err := s.latestVersionID()
	if err != nil {
		return 0, err
	}

	docJSON, err := json.Marshal(doc)
	if err != nil {
		return 0, fmt.Errorf("marshal document: %w", err)
	}

	// Use direct INSERT ... ON CONFLICT DO UPDATE (upsert) without audit
	res, err := s.db.Exec(`
		INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, last_saved_hash, last_saved_by, last_saved_at, updated_at)
		VALUES ('petition_version', ?, 'working', 'en', ?, 1, ?, ?, ?, ?)
		ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
			document = excluded.document,
			rev = rev + 1,
			last_saved_hash = excluded.last_saved_hash,
			last_saved_by = excluded.last_saved_by,
			last_saved_at = excluded.last_saved_at,
			updated_at = excluded.updated_at`,
		versionID, string(docJSON), hash, actor, now, now,
	)
	if err != nil {
		return 0, fmt.Errorf("edit petition body: %w", err)
	}

	n, _ := res.RowsAffected()
	if n == 0 {
		return 0, fmt.Errorf("no rows affected editing petition body version=%d", versionID)
	}

	// Read back the new rev
	var newRevVal int
	if err := s.db.QueryRow(
		`SELECT rev FROM content_documents WHERE entity_type='petition_version' AND entity_id=? AND stage='working' AND locale='en'`,
		versionID,
	).Scan(&newRevVal); err != nil {
		return 0, fmt.Errorf("read back rev: %w", err)
	}

	return newRevVal, nil
}

// EditPetitionBodyOptimistic is like EditPetitionBody but checks rev for
// optimistic concurrency. Returns (newRev, nil) on success or (0, conflict, nil)
// on rev mismatch.
func (s *PetitionStore) EditPetitionBodyOptimistic(doc *blocks.Document, rev int, hash, actor string, now time.Time) (newRev int, conflict *RevInfo, err error) {
	versionID, err := s.latestVersionID()
	if err != nil {
		return 0, nil, err
	}

	docJSON, err := json.Marshal(doc)
	if err != nil {
		return 0, nil, fmt.Errorf("marshal document: %w", err)
	}

	res, err := s.db.Exec(`
		UPDATE content_documents
		SET document = ?, rev = rev + 1, last_saved_hash = ?, last_saved_by = ?, last_saved_at = ?, updated_at = ?
		WHERE entity_type = 'petition_version' AND entity_id = ? AND stage = 'working' AND locale = 'en' AND rev = ?`,
		string(docJSON), hash, actor, now, now, versionID, rev,
	)
	if err != nil {
		return 0, nil, fmt.Errorf("edit petition body optimistic: %w", err)
	}

	n, err := res.RowsAffected()
	if err != nil {
		return 0, nil, fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		conflict, err = s.GetPetitionContentDocumentRev()
		if err != nil {
			return 0, nil, err
		}
		if conflict == nil {
			return 0, nil, fmt.Errorf("petition has no working copy")
		}
		return 0, conflict, nil
	}

	// Read back the new rev
	var newRevVal int
	if err := s.db.QueryRow(
		`SELECT rev FROM content_documents WHERE entity_type='petition_version' AND entity_id=? AND stage='working' AND locale='en'`,
		versionID,
	).Scan(&newRevVal); err != nil {
		return 0, nil, fmt.Errorf("read back rev: %w", err)
	}

	return newRevVal, nil, nil
}

// PublishPetitionBody mints a new PetitionVersion from the current Working Copy,
// seeds both stages of the new version identically, and writes an audit entry.
func (s *PetitionStore) PublishPetitionBody(actor string, now time.Time) (versionID int64, err error) {
	var petitionID int64
	if err := s.db.QueryRow(`SELECT id FROM petitions ORDER BY id LIMIT 1`).Scan(&petitionID); err != nil {
		return 0, fmt.Errorf("get petition id: %w", err)
	}

	versionID, err = s.latestVersionID()
	if err != nil {
		return 0, err
	}

	// Read the current working copy
	var workingDocJSON string
	if err := s.db.QueryRow(
		`SELECT document FROM content_documents WHERE entity_type='petition_version' AND entity_id=? AND stage='working' AND locale='en'`,
		versionID,
	).Scan(&workingDocJSON); err != nil {
		return 0, fmt.Errorf("read working copy: %w", err)
	}

	err = s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		res, err := tx.Exec(
			`INSERT INTO petition_versions (petition_id, source_locale, created_at) VALUES (?, 'en', ?)`,
			petitionID, now,
		)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("insert petition version: %w", err)
		}
		newVersionID, err := res.LastInsertId()
		if err != nil {
			return AuditEntry{}, err
		}

		for _, stage := range []string{"working", "published"} {
			if _, err := tx.Exec(`
				INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
				VALUES (?, ?, ?, 'en', ?, 1, ?)`,
				"petition_version", newVersionID, stage, workingDocJSON, now,
			); err != nil {
				return AuditEntry{}, fmt.Errorf("insert content_document %s: %w", stage, err)
			}
		}

		return AuditEntry{Timestamp: now, Actor: actor, Action: "petition_published", TargetID: &newVersionID}, nil
	})
	if err != nil {
		return 0, err
	}

	// Return the new version ID
	versionID, err = s.latestVersionID()
	if err != nil {
		return 0, err
	}
	return versionID, nil
}

// GetPetitionContentDocumentRev returns the current revision info for the latest
// petition version's working copy. Returns nil if no working copy exists.
func (s *PetitionStore) GetPetitionContentDocumentRev() (*RevInfo, error) {
	versionID, err := s.latestVersionID()
	if err != nil {
		return nil, err
	}

	var info RevInfo
	var hash, savedBy sql.NullString
	var savedAt sql.NullTime
	err = s.db.QueryRow(
		`SELECT rev, last_saved_hash, last_saved_by, last_saved_at
		 FROM content_documents
		 WHERE entity_type = 'petition_version' AND entity_id = ? AND stage = 'working' AND locale = 'en'`,
		versionID,
	).Scan(&info.Rev, &hash, &savedBy, &savedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get petition content document rev: %w", err)
	}
	if hash.Valid {
		info.Hash = hash.String
	}
	if savedBy.Valid {
		info.SavedBy = savedBy.String
	}
	if savedAt.Valid {
		info.SavedAt = savedAt.Time
	}
	return &info, nil
}

// PetitionBodyInfo holds both the Working and Published copies of the Petition Body.
type PetitionBodyInfo struct {
	WorkingDocJSON   string
	PublishedDocJSON string
	PublishedTitle   string
	PublishedBody    string
}

// GetPetitionBodyInfo reads both the Working and Published content_documents for
// the latest petition version. Used to detect unpublished changes.
func (s *PetitionStore) GetPetitionBodyInfo() (*PetitionBodyInfo, error) {
	versionID, err := s.latestVersionID()
	if err != nil {
		return nil, err
	}

	var info PetitionBodyInfo
	var wDoc, pDoc sql.NullString

	if err := s.db.QueryRow(
		`SELECT document FROM content_documents WHERE entity_type='petition_version' AND entity_id=? AND stage='published' AND locale='en'`,
		versionID,
	).Scan(&pDoc); err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("read published doc: %w", err)
	}

	if err := s.db.QueryRow(
		`SELECT document FROM content_documents WHERE entity_type='petition_version' AND entity_id=? AND stage='working' AND locale='en'`,
		versionID,
	).Scan(&wDoc); err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("read working doc: %w", err)
	}

	if wDoc.Valid {
		info.WorkingDocJSON = wDoc.String
	}
	if pDoc.Valid {
		info.PublishedDocJSON = pDoc.String
		var doc blocks.Document
		if err := json.Unmarshal([]byte(pDoc.String), &doc); err == nil {
			info.PublishedTitle = blocks.DocumentTitle(&doc)
			info.PublishedBody = string(blocks.RenderHTML(&doc))
		}
	}

	return &info, nil
}

// HasUnpublishedPetitionBodyChanges returns true when the latest version's
// Working Copy differs from its Published Copy.
func (s *PetitionStore) HasUnpublishedPetitionBodyChanges() (bool, error) {
	info, err := s.GetPetitionBodyInfo()
	if err != nil {
		return false, err
	}
	return info.WorkingDocJSON != info.PublishedDocJSON, nil
}

// PublicData returns the current Petition document body, Confirmed Count, Goal, and Open status.
func (s *PetitionStore) PublicData() (PublicData, error) {
	const q = `
		SELECT cd.document, p.confirmed_count, p.goal, p.open
		FROM petitions p
		JOIN petition_versions pv
		  ON pv.petition_id = p.id
		  AND pv.id = (
		        SELECT id FROM petition_versions
		        WHERE petition_id = p.id
		        ORDER BY created_at DESC, id DESC
		        LIMIT 1
		      )
		JOIN content_documents cd
		  ON cd.entity_type = 'petition_version'
		  AND cd.entity_id = pv.id
		  AND cd.stage = 'published'
		  AND cd.locale = COALESCE(pv.source_locale, 'en')
		ORDER BY p.id
		LIMIT 1
	`
	var docJSON string
	var open int
	var d PublicData
	if err := s.db.QueryRow(q).Scan(&docJSON, &d.ConfirmedCount, &d.Goal, &open); err != nil {
		return PublicData{}, fmt.Errorf("public data query: %w", err)
	}
	d.Open = open == 1

	var doc blocks.Document
	if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
		return PublicData{}, fmt.Errorf("unmarshal document: %w", err)
	}
	d.Body = string(blocks.RenderHTML(&doc))
	d.Summary = blocks.Summary(&doc)
	return d, nil
}

// PublicDataByLocale resolves the petition body through the fallback chain,
// walking requested locale first, then chain entries excluding requested.
// Returns the resolved body with ResolvedLocale and Stale fields set.
func (s *PetitionStore) PublicDataByLocale(requestedLocale string, chain []string) (PublicData, error) {
	// Get petition info + latest version ID + source_locale
	const infoQ = `
		SELECT p.confirmed_count, p.goal, p.open, pv.id, COALESCE(pv.source_locale, 'en')
		FROM petitions p
		JOIN petition_versions pv
		  ON pv.petition_id = p.id
		  AND pv.id = (
		        SELECT id FROM petition_versions
		        WHERE petition_id = p.id
		        ORDER BY created_at DESC, id DESC
		        LIMIT 1
		      )
		ORDER BY p.id
		LIMIT 1
	`
	var open int
	var d PublicData
	var versionID int64
	var sourceLocale string
	if err := s.db.QueryRow(infoQ).Scan(&d.ConfirmedCount, &d.Goal, &open, &versionID, &sourceLocale); err != nil {
		return PublicData{}, fmt.Errorf("public data by locale query: %w", err)
	}
	d.Open = open == 1

	// Query content_documents for all chain locales in one round trip
	placeholders := make([]string, len(chain))
	for i := range chain {
		placeholders[i] = "?"
	}
	placeholdersStr := strings.Join(placeholders, ",")
	docQ := fmt.Sprintf(`
		SELECT cd.locale, cd.document
		FROM content_documents cd
		WHERE cd.entity_type = 'petition_version'
		  AND cd.entity_id = ?
		  AND cd.stage = 'published'
		  AND cd.locale IN (%s)`, placeholdersStr)
	args := []interface{}{versionID}
	for _, loc := range chain {
		args = append(args, loc)
	}
	rows, err := s.db.Query(docQ, args...)
	if err != nil {
		return PublicData{}, fmt.Errorf("query content_documents: %w", err)
	}
	defer rows.Close()

	docsByLocale := make(map[string]*blocks.Document)
	for rows.Next() {
		var loc string
		var docJSON string
		if err := rows.Scan(&loc, &docJSON); err != nil {
			return PublicData{}, fmt.Errorf("scan content_document: %w", err)
		}
		var doc blocks.Document
		if err := json.Unmarshal([]byte(docJSON), &doc); err != nil {
			return PublicData{}, fmt.Errorf("unmarshal content_document: %w", err)
		}
		docsByLocale[loc] = &doc
	}
	if err := rows.Err(); err != nil {
		return PublicData{}, fmt.Errorf("iterate content_documents: %w", err)
	}

	// Walk: requested locale first, then chain without requested, then source locale
	order := make([]string, 0, len(chain)+2)
	order = append(order, requestedLocale)
	for _, loc := range chain {
		if loc != requestedLocale {
			order = append(order, loc)
		}
	}
	if !localeInSlice(sourceLocale, order) {
		order = append(order, sourceLocale)
	}

	var winner *blocks.Document
	var winnerLocale string
	for _, loc := range order {
		if doc, ok := docsByLocale[loc]; ok {
			winner = doc
			winnerLocale = loc
			break
		}
	}
	if winner == nil {
		return PublicData{}, fmt.Errorf("no content_document found for petition version %d", versionID)
	}

	// Staleness — always false for petitions (version bodies are frozen, no sidecars)
	// but computed for future-proofing
	stale := false
	if winnerLocale != sourceLocale && len(winner.Translation) > 0 {
		srcDoc := docsByLocale[sourceLocale]
		if srcDoc != nil {
			for path, entry := range winner.Translation {
				srcHash := blocks.SourceHashForSlot(srcDoc, path)
				if srcHash != "" && srcHash != entry.SourceHash {
					stale = true
					break
				}
			}
		}
	}

	d.Body = string(blocks.RenderHTML(winner))
	d.Summary = blocks.Summary(winner)
	d.ResolvedLocale = winnerLocale
	d.Stale = stale
	return d, nil
}

func localeInSlice(code string, list []string) bool {
	for _, c := range list {
		if c == code {
			return true
		}
	}
	return false
}

// SetPetitionGoal sets or clears the optional signature goal and writes an audit entry.
func (s *PetitionStore) SetPetitionGoal(goal *int64, actor string, now time.Time) error {
	action := "goal_set"
	if goal == nil {
		action = "goal_cleared"
	}
	return s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		if _, err := tx.Exec(`UPDATE petitions SET goal = ? WHERE id = (SELECT id FROM petitions ORDER BY id LIMIT 1)`, goal); err != nil {
			return AuditEntry{}, fmt.Errorf("set petition goal: %w", err)
		}
		return AuditEntry{Timestamp: now, Actor: actor, Action: action}, nil
	})
}

// ConfirmedCountResult holds the cached vs actual count for one petition.
type ConfirmedCountResult struct {
	PetitionID int64 `json:"petition_id"`
	Cached     int   `json:"cached"`
	Actual     int   `json:"actual"`
	Delta      int   `json:"delta"` // Actual − Cached (positive = undercount, negative = overcount)
}

// VerifyConfirmedCount computes the true COUNT(*) per petition and compares it
// against the cached confirmed_count column. Safe to run against a live database.
func (s *PetitionStore) VerifyConfirmedCount() ([]ConfirmedCountResult, error) {
	const q = `
		SELECT p.id, p.confirmed_count,
		       COALESCE((
		           SELECT COUNT(*) FROM signatures
		           WHERE petition_id = p.id
		             AND status = 'confirmed'
		             AND rejected_at IS NULL
		             AND email IS NOT NULL
		       ), 0) AS actual_count
		FROM petitions p
		ORDER BY p.id
	`
	rows, err := s.db.Query(q)
	if err != nil {
		return nil, fmt.Errorf("verify confirmed count: %w", err)
	}
	defer rows.Close()

	var results []ConfirmedCountResult
	for rows.Next() {
		var r ConfirmedCountResult
		if err := rows.Scan(&r.PetitionID, &r.Cached, &r.Actual); err != nil {
			return nil, fmt.Errorf("verify: scan: %w", err)
		}
		r.Delta = r.Actual - r.Cached
		results = append(results, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("verify: rows: %w", err)
	}
	return results, nil
}

// RepairConfirmedCount writes the true count back for any petition where the
// cached confirmed_count disagrees with the actual COUNT(*). Each repair is
// audit-logged with action "confirmed_count_repair" and detail JSON carrying
// petition_id, before, and after. No-op when the count is already correct.
func (s *PetitionStore) RepairConfirmedCount(actor string, now time.Time) error {
	results, err := s.VerifyConfirmedCount()
	if err != nil {
		return err
	}

	for _, r := range results {
		if r.Delta == 0 {
			continue
		}
		if err := s.audited(func(tx *sql.Tx) (AuditEntry, error) {
			if _, err := tx.Exec(`UPDATE petitions SET confirmed_count = ? WHERE id = ?`, r.Actual, r.PetitionID); err != nil {
				return AuditEntry{}, fmt.Errorf("repair confirmed count: %w", err)
			}
			detail, _ := json.Marshal(map[string]any{
				"petition_id": r.PetitionID,
				"before":      r.Cached,
				"after":       r.Actual,
			})
			return AuditEntry{
				Timestamp: now,
				Actor:     actor,
				Action:    "confirmed_count_repair",
				Detail:    string(detail),
			}, nil
		}); err != nil {
			return fmt.Errorf("repair petition %d: %w", r.PetitionID, err)
		}
	}
	return nil
}

func (s *PetitionStore) SetPetitionOpen(open bool, actor string, now time.Time) error {
	openVal := 0
	if open {
		openVal = 1
	}
	action := "petition_closed"
	if open {
		action = "petition_opened"
	}
	return s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		if _, err := tx.Exec(
			`UPDATE petitions SET open = ? WHERE id = (SELECT id FROM petitions ORDER BY id LIMIT 1)`, openVal,
		); err != nil {
			return AuditEntry{}, fmt.Errorf("set petition open: %w", err)
		}
		return AuditEntry{Timestamp: now, Actor: actor, Action: action}, nil
	})
}
