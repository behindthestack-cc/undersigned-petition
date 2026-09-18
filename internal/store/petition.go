package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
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
	ConfirmedCount int
	Goal           *int64
	Open           bool
}

// CreatePetitionVersion inserts a new immutable PetitionVersion row, writes both
// content_documents rows (working and published), and records an audit entry.
func (s *PetitionStore) CreatePetitionVersion(body, actor string, now time.Time) (versionID int64, err error) {
	var petitionID int64
	if err := s.db.QueryRow(`SELECT id FROM petitions ORDER BY id LIMIT 1`).Scan(&petitionID); err != nil {
		return 0, fmt.Errorf("get petition id: %w", err)
	}

	err = s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		res, err := tx.Exec(
			`INSERT INTO petition_versions (petition_id, source_locale, created_at) VALUES (?, 'en', ?)`,
			petitionID, now,
		)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("insert petition version: %w", err)
		}
		versionID, err = res.LastInsertId()
		if err != nil {
			return AuditEntry{}, err
		}

		doc := blocks.PetitionBodyToDocument(body)
		docJSON, err := json.Marshal(doc)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("marshal document: %w", err)
		}

		for _, stage := range []string{"working", "published"} {
			if _, err := tx.Exec(`
				INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
				VALUES (?, ?, ?, 'en', ?, 1, ?)`,
				"petition_version", versionID, stage, string(docJSON), now,
			); err != nil {
				return AuditEntry{}, fmt.Errorf("insert content_document %s: %w", stage, err)
			}
		}

		return AuditEntry{Timestamp: now, Actor: actor, Action: "petition_body_edited", TargetID: &versionID}, nil
	})
	return versionID, err
}

// PublicData returns the current Petition document body, Confirmed Count, Goal, and Open status.
// The document is read from content_documents for the latest version's published stage.
func (s *PetitionStore) PublicData(locale string) (PublicData, error) {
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
	d.Body = blocks.DocumentHTML(&doc)
	return d, nil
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
