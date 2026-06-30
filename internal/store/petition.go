package store

import (
	"database/sql"
	"fmt"
	"time"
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

// CreatePetitionVersion inserts a new immutable PetitionVersion row and writes an audit entry.
// The new version becomes "current" automatically because PublicData picks the latest by created_at.
func (s *PetitionStore) CreatePetitionVersion(body, actor string, now time.Time) (int64, error) {
	var petitionID int64
	if err := s.db.QueryRow(`SELECT id FROM petitions ORDER BY id LIMIT 1`).Scan(&petitionID); err != nil {
		return 0, fmt.Errorf("get petition id: %w", err)
	}

	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck

	res, err := tx.Exec(
		`INSERT INTO petition_versions (petition_id, body, created_at) VALUES (?, ?, ?)`,
		petitionID, body, now,
	)
	if err != nil {
		return 0, fmt.Errorf("insert petition version: %w", err)
	}
	versionID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}

	if err := writeAuditTx(tx, AuditEntry{Timestamp: now, Actor: actor, Action: "petition_body_edited"}); err != nil {
		return 0, err
	}

	return versionID, tx.Commit()
}

// PublicData returns the current Petition Body, Confirmed Count, Goal, and Open status.
// The count is maintained as a cached column on the petitions row, not recomputed per request.
func (s *PetitionStore) PublicData() (PublicData, error) {
	const q = `
		SELECT pv.body, p.confirmed_count, p.goal, p.open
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
	var d PublicData
	var open int
	if err := s.db.QueryRow(q).Scan(&d.Body, &d.ConfirmedCount, &d.Goal, &open); err != nil {
		return PublicData{}, fmt.Errorf("public data query: %w", err)
	}
	d.Open = open == 1
	return d, nil
}

// SetPetitionGoal sets or clears the optional signature goal and writes an audit entry.
func (s *PetitionStore) SetPetitionGoal(goal *int64, actor string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if _, err := tx.Exec(`UPDATE petitions SET goal = ? WHERE id = (SELECT id FROM petitions ORDER BY id LIMIT 1)`, goal); err != nil {
		return fmt.Errorf("set petition goal: %w", err)
	}

	action := "goal_set"
	if goal == nil {
		action = "goal_cleared"
	}
	if err := writeAuditTx(tx, AuditEntry{Timestamp: now, Actor: actor, Action: action}); err != nil {
		return err
	}
	return tx.Commit()
}

// SetPetitionOpen sets the open flag and writes an audit entry.
func (s *PetitionStore) SetPetitionOpen(open bool, actor string, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	openVal := 0
	if open {
		openVal = 1
	}
	if _, err := tx.Exec(
		`UPDATE petitions SET open = ? WHERE id = (SELECT id FROM petitions ORDER BY id LIMIT 1)`, openVal,
	); err != nil {
		return fmt.Errorf("set petition open: %w", err)
	}

	action := "petition_closed"
	if open {
		action = "petition_opened"
	}
	if err := writeAuditTx(tx, AuditEntry{Timestamp: now, Actor: actor, Action: action}); err != nil {
		return err
	}
	return tx.Commit()
}
