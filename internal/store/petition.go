package store

import (
	"database/sql"
	"encoding/json"
	"errors"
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
// PetitionVersion. No audit entry is written (this is the form save path's
// pre-save, run before Publish).
func (s *PetitionStore) EditPetitionBody(doc *blocks.Document, hash, actor string, now time.Time) (newRev int, err error) {
	versionID, err := s.latestVersionID()
	if err != nil {
		return 0, err
	}

	raw, err := encode(doc)
	if err != nil {
		return 0, fmt.Errorf("marshal document: %w", err)
	}

	stamp := &saveStamp{Hash: hash, SavedBy: actor, SavedAt: now}
	return upsertWorking(s.db, entityRef{kind: entityKindPetitionVersion, id: versionID}, editorLocale, raw, stamp, now)
}

// EditPetitionBodyOptimistic is like EditPetitionBody but checks rev for
// optimistic concurrency. This is the autosave path. Returns (newRev, nil)
// on success or (0, conflict, nil) on rev mismatch.
func (s *PetitionStore) EditPetitionBodyOptimistic(doc *blocks.Document, rev int, hash, actor string, now time.Time) (newRev int, conflict *RevInfo, err error) {
	versionID, err := s.latestVersionID()
	if err != nil {
		return 0, nil, err
	}

	raw, err := encode(doc)
	if err != nil {
		return 0, nil, fmt.Errorf("marshal document: %w", err)
	}

	stamp := saveStamp{Hash: hash, SavedBy: actor, SavedAt: now}
	newRev, conflict, err = saveWorking(s.db, entityRef{kind: entityKindPetitionVersion, id: versionID}, editorLocale, raw, rev, stamp, now)
	if errors.Is(err, errNoWorkingCopy) {
		return 0, nil, fmt.Errorf("petition has no working copy")
	}
	if err != nil {
		return 0, nil, err
	}
	return newRev, conflict, nil
}

// PublishPetitionBody runs the Petition Publish operation's store half. It
// re-checks rev against the latest Version's Working Copy inside the
// audited transaction — a mismatch is ErrPublishConflict — then applies the
// Petition's own Unpublished changes rule (the stored Working and Published
// bytes differ). With no changes, nothing is written: no Version, no audit
// entry (the unexported errNoOp sentinel rolls the transaction back, mapped
// to (0, nil) below). Otherwise it mints a new Version from the bytes read
// inside the transaction, seeding both stages identically, stamps the
// minted Working Copy with actor, now and the digest of those bytes — the
// same digest function autosave uses (#221) — and leaves the minted
// Published Copy unstamped. One petition_published entry is written.
func (s *PetitionStore) PublishPetitionBody(rev int, actor string, now time.Time) (versionID int64, err error) {
	var petitionID int64
	if err := s.db.QueryRow(`SELECT id FROM petitions ORDER BY id LIMIT 1`).Scan(&petitionID); err != nil {
		return 0, fmt.Errorf("get petition id: %w", err)
	}

	latestID, err := s.latestVersionID()
	if err != nil {
		return 0, err
	}

	var mintedID int64
	err = s.audited(func(tx *sql.Tx) (AuditEntry, error) {
		ref := entityRef{kind: entityKindPetitionVersion, id: latestID}

		working, err := load(tx, ref, stageWorking, editorLocale)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("read working copy: %w", err)
		}
		if working == nil {
			return AuditEntry{}, fmt.Errorf("read working copy: no working copy for petition version %d", latestID)
		}
		if working.Rev != rev {
			return AuditEntry{}, ErrPublishConflict
		}

		published, err := load(tx, ref, stagePublished, editorLocale)
		if err != nil {
			return AuditEntry{}, fmt.Errorf("read published copy: %w", err)
		}
		if published != nil && published.Raw == working.Raw {
			return AuditEntry{}, errNoOp
		}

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

		newRef := entityRef{kind: entityKindPetitionVersion, id: newVersionID}
		stamp := &saveStamp{Hash: blocks.DocumentDigest([]byte(working.Raw)), SavedBy: actor, SavedAt: now}
		if err := insert(tx, newRef, stageWorking, editorLocale, working.Raw, stamp, now); err != nil {
			return AuditEntry{}, fmt.Errorf("insert content_document working: %w", err)
		}
		if err := insert(tx, newRef, stagePublished, editorLocale, working.Raw, nil, now); err != nil {
			return AuditEntry{}, fmt.Errorf("insert content_document published: %w", err)
		}

		mintedID = newVersionID
		return AuditEntry{Timestamp: now, Actor: actor, Action: "petition_published", TargetID: &newVersionID}, nil
	})
	if errors.Is(err, errNoOp) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return mintedID, nil
}

// PetitionWorkingCopy holds the latest Petition Version's Working Copy raw
// bytes and rev, read in one query.
type PetitionWorkingCopy struct {
	Raw string
	Rev int
}

// GetPetitionWorkingCopy reads the latest Version's Working Copy bytes and
// rev in one read, through the Content Document module. Returns nil if no
// Working Copy exists.
func (s *PetitionStore) GetPetitionWorkingCopy() (*PetitionWorkingCopy, error) {
	versionID, err := s.latestVersionID()
	if err != nil {
		return nil, err
	}
	sd, err := load(s.db, entityRef{kind: entityKindPetitionVersion, id: versionID}, stageWorking, editorLocale)
	if err != nil {
		return nil, err
	}
	if sd == nil {
		return nil, nil
	}
	return &PetitionWorkingCopy{Raw: sd.Raw, Rev: sd.Rev}, nil
}

// GetPetitionContentDocumentRev returns the current revision info for the latest
// petition version's working copy. Returns nil if no working copy exists.
func (s *PetitionStore) GetPetitionContentDocumentRev() (*RevInfo, error) {
	versionID, err := s.latestVersionID()
	if err != nil {
		return nil, err
	}
	return revInfo(s.db, entityRef{kind: entityKindPetitionVersion, id: versionID}, editorLocale)
}

// PetitionBodyInfo holds both the Working and Published copies of the Petition Body.
type PetitionBodyInfo struct {
	WorkingDocJSON   string
	PublishedDocJSON string
	PublishedTitle   string
	PublishedBody    string
}

// GetPetitionBodyInfo reads both the Working and Published Content Documents
// for the latest petition version. Used to detect unpublished changes.
func (s *PetitionStore) GetPetitionBodyInfo() (*PetitionBodyInfo, error) {
	versionID, err := s.latestVersionID()
	if err != nil {
		return nil, err
	}
	ref := entityRef{kind: entityKindPetitionVersion, id: versionID}

	var info PetitionBodyInfo

	published, err := load(s.db, ref, stagePublished, editorLocale)
	if err != nil {
		return nil, fmt.Errorf("read published doc: %w", err)
	}
	if published != nil {
		info.PublishedDocJSON = published.Raw
		if doc, err := decode(published.Raw); err == nil {
			info.PublishedTitle = blocks.DocumentTitle(doc)
			info.PublishedBody = string(blocks.RenderHTML(doc))
		}
	}

	working, err := load(s.db, ref, stageWorking, editorLocale)
	if err != nil {
		return nil, fmt.Errorf("read working doc: %w", err)
	}
	if working != nil {
		info.WorkingDocJSON = working.Raw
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

// petitionInfo reads the current petition's count, goal, open state, plus
// the latest Version's id and Source Locale.
func (s *PetitionStore) petitionInfo() (confirmedCount int, goal *int64, open bool, versionID int64, sourceLocale string, err error) {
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
	var openVal int
	if err := s.db.QueryRow(infoQ).Scan(&confirmedCount, &goal, &openVal, &versionID, &sourceLocale); err != nil {
		return 0, nil, false, 0, "", fmt.Errorf("petition info query: %w", err)
	}
	return confirmedCount, goal, openVal == 1, versionID, sourceLocale, nil
}

// PublicData returns the current Petition document body, Confirmed Count, Goal, and Open status.
func (s *PetitionStore) PublicData() (PublicData, error) {
	confirmedCount, goal, open, versionID, sourceLocale, err := s.petitionInfo()
	if err != nil {
		return PublicData{}, err
	}

	sd, err := load(s.db, entityRef{kind: entityKindPetitionVersion, id: versionID}, stagePublished, sourceLocale)
	if err != nil {
		return PublicData{}, err
	}
	if sd == nil {
		return PublicData{}, fmt.Errorf("no content_document found for petition version %d", versionID)
	}
	doc, err := decode(sd.Raw)
	if err != nil {
		return PublicData{}, fmt.Errorf("unmarshal document: %w", err)
	}

	return PublicData{
		Body:           string(blocks.RenderHTML(doc)),
		Summary:        blocks.Summary(doc),
		ConfirmedCount: confirmedCount,
		Goal:           goal,
		Open:           open,
	}, nil
}

// PublicDataByLocale resolves the petition body through the fallback chain,
// walking requested locale first, then chain entries excluding requested.
// Returns the resolved body with ResolvedLocale and Stale fields set.
func (s *PetitionStore) PublicDataByLocale(requestedLocale string, chain []string) (PublicData, error) {
	confirmedCount, goal, open, versionID, sourceLocale, err := s.petitionInfo()
	if err != nil {
		return PublicData{}, err
	}

	resolved, err := resolvePublished(s.db, entityRef{kind: entityKindPetitionVersion, id: versionID}, sourceLocale, requestedLocale, chain)
	if err != nil {
		return PublicData{}, err
	}
	if resolved == nil {
		return PublicData{}, fmt.Errorf("no content_document found for petition version %d", versionID)
	}

	return PublicData{
		Body:           string(blocks.RenderHTML(resolved.Document)),
		Summary:        blocks.Summary(resolved.Document),
		ConfirmedCount: confirmedCount,
		Goal:           goal,
		Open:           open,
		ResolvedLocale: resolved.Locale,
		Stale:          resolved.Stale,
	}, nil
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
