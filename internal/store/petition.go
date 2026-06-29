package store

import (
	"database/sql"
	"fmt"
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
}

// PublicData returns the current Petition Body and the Confirmed Count.
// Confirmed Count = signatures with status 'confirmed' (not 'rejected').
func (s *PetitionStore) PublicData() (PublicData, error) {
	const q = `
		SELECT pv.body,
		       (SELECT COUNT(*)
		        FROM signatures sig
		        WHERE sig.petition_id = p.id
		          AND sig.status = 'confirmed') AS confirmed_count
		FROM petitions p
		JOIN petition_versions pv
		  ON pv.petition_id = p.id
		  AND pv.id = (
		        SELECT id FROM petition_versions
		        WHERE petition_id = p.id
		        ORDER BY created_at DESC
		        LIMIT 1
		      )
		ORDER BY p.id
		LIMIT 1
	`
	var d PublicData
	if err := s.db.QueryRow(q).Scan(&d.Body, &d.ConfirmedCount); err != nil {
		return PublicData{}, fmt.Errorf("public data query: %w", err)
	}
	return d, nil
}
