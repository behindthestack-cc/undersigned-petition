package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"petition/internal/blocks"
)

// SignatureFilter controls which signatures are returned by ListSignatures.
type SignatureFilter struct {
	Status             string // "pending", "confirmed", "rejected", or "" for all
	PublishQueue       bool   // confirmed, consented, not yet published
	VerificationMethod string // "email", "bypassed", or "" for all
	Search             string // free-text: name or email LIKE '%search%'
	Page               int    // 1-based; default 1
	PerPage            int    // default 20
}

// SignatureRow is a summary row for the review table.
type SignatureRow struct {
	ID                 int64
	Name               string
	Email              string
	Country            string
	Profession         string
	Comment            string
	PublishConsent     bool
	Published          bool
	Status             string
	RejectedAt         sql.NullTime
	VerificationMethod string
	CreatedAt          time.Time
}

// SignatureStats holds the at-a-glance counts for the stats header.
type SignatureStats struct {
	Confirmed int
	Pending   int
	Rejected  int
	Published int
	Withdrawn int // Tombstone count
}

// FullSignatureDetail is the complete record shown on the detail page.
type FullSignatureDetail struct {
	ID                  int64
	Name                string
	Email               string
	Country             string
	Profession          string
	Comment             string
	PublishConsent      bool
	Published           bool
	Status              string
	RejectedAt          sql.NullTime
	VerificationMethod  string
	CreatedAt           time.Time
	PetitionVersionID   int64
	PetitionVersionBody string
	Locale              string
	AuditHistory        []AuditEntry
}

// ListSignatures returns a paginated, filtered list of signatures.
func (s *PetitionStore) ListSignatures(f SignatureFilter) ([]SignatureRow, int, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = 20
	}

	where, args := buildSignatureWhere(f)

	// Count total
	countQuery := `SELECT COUNT(*) FROM signatures WHERE email IS NOT NULL` // exclude withdrawn
	if where != "" {
		countQuery += " AND " + where
	}
	var total int
	if err := s.db.QueryRow(countQuery, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count signatures: %w", err)
	}

	// Fetch page
	listQuery := `
		SELECT id, COALESCE(name,''), COALESCE(email,''), COALESCE(country,''), COALESCE(profession,''),
		       COALESCE(comment,''), publish_consent, published, status, rejected_at, verification_method, created_at
		FROM signatures
		WHERE email IS NOT NULL`
	if where != "" {
		listQuery += " AND " + where
	}
	listQuery += ` ORDER BY id DESC LIMIT ? OFFSET ?`
	offset := (f.Page - 1) * f.PerPage
	args = append(args, f.PerPage, offset)

	rows, err := s.db.Query(listQuery, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list signatures: %w", err)
	}
	defer rows.Close()

	var sigs []SignatureRow
	for rows.Next() {
		var sig SignatureRow
		var publishConsent, published int
		if err := rows.Scan(
			&sig.ID, &sig.Name, &sig.Email, &sig.Country, &sig.Profession, &sig.Comment,
			&publishConsent, &published, &sig.Status, &sig.RejectedAt, &sig.VerificationMethod, &sig.CreatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan signature row: %w", err)
		}
		sig.PublishConsent = publishConsent == 1
		sig.Published = published == 1
		sigs = append(sigs, sig)
	}
	return sigs, total, rows.Err()
}

func buildSignatureWhere(f SignatureFilter) (string, []interface{}) {
	var clauses []string
	var args []interface{}

	if f.PublishQueue {
		clauses = append(clauses, "status = 'confirmed' AND rejected_at IS NULL AND publish_consent = 1 AND published = 0")
	} else if f.Status != "" {
		if f.Status == "rejected" {
			clauses = append(clauses, "rejected_at IS NOT NULL")
		} else {
			clauses = append(clauses, "status = ? AND rejected_at IS NULL")
			args = append(args, f.Status)
		}
	}

	if f.VerificationMethod != "" {
		clauses = append(clauses, "verification_method = ?")
		args = append(args, f.VerificationMethod)
	}

	if f.Search != "" {
		like := "%" + f.Search + "%"
		clauses = append(clauses, "(name LIKE ? OR email LIKE ?)")
		args = append(args, like, like)
	}

	return strings.Join(clauses, " AND "), args
}

// GetSignatureStats returns at-a-glance counts.
func (s *PetitionStore) GetSignatureStats() (SignatureStats, error) {
	const q = `
		SELECT
			COALESCE(SUM(CASE WHEN status = 'confirmed' AND rejected_at IS NULL AND email IS NOT NULL THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'pending'   AND rejected_at IS NULL AND email IS NOT NULL THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN rejected_at IS NOT NULL AND email IS NOT NULL THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN published = 1        AND email IS NOT NULL THEN 1 ELSE 0 END), 0),
			(SELECT COUNT(*) FROM tombstones)
		FROM signatures
	`
	var st SignatureStats
	err := s.db.QueryRow(q).Scan(
		&st.Confirmed, &st.Pending, &st.Rejected, &st.Published, &st.Withdrawn,
	)
	if err != nil {
		return SignatureStats{}, fmt.Errorf("signature stats: %w", err)
	}
	return st, nil
}

// ExportSignatures returns all confirmed, email-verified signatures for CSV export.
// No pagination — the full dataset is returned.
func (s *PetitionStore) ExportSignatures() ([]SignatureRow, error) {
	const q = `
		SELECT id, COALESCE(name,''), COALESCE(email,''), COALESCE(country,''), COALESCE(profession,''),
		       COALESCE(comment,''), publish_consent, published, status, rejected_at, verification_method, created_at
		FROM signatures
		WHERE email IS NOT NULL
		  AND status = 'confirmed'
		  AND rejected_at IS NULL
		  AND verification_method = 'email'
		ORDER BY id ASC
	`
	rows, err := s.db.Query(q)
	if err != nil {
		return nil, fmt.Errorf("export signatures: %w", err)
	}
	defer rows.Close()

	var sigs []SignatureRow
	for rows.Next() {
		var sig SignatureRow
		var publishConsent, published int
		if err := rows.Scan(
			&sig.ID, &sig.Name, &sig.Email, &sig.Country, &sig.Profession, &sig.Comment,
			&publishConsent, &published, &sig.Status, &sig.RejectedAt, &sig.VerificationMethod, &sig.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan export row: %w", err)
		}
		sig.PublishConsent = publishConsent == 1
		sig.Published = published == 1
		sigs = append(sigs, sig)
	}
	return sigs, rows.Err()
}

// GetSignatureDetail returns the full record, petition version document body, and audit history.
func (s *PetitionStore) GetSignatureDetail(sigID int64) (*FullSignatureDetail, error) {
	var d FullSignatureDetail
	var publishConsent, published int
	var email, name, country, profession, comment sql.NullString
	var docJSON sql.NullString
	err := s.db.QueryRow(`
		SELECT sig.id, sig.name, sig.email, sig.country, sig.profession, sig.comment,
		       sig.publish_consent, sig.published, sig.status, sig.rejected_at, sig.verification_method, sig.created_at,
		       sig.petition_version_id, cd.document, pv.source_locale
		FROM signatures sig
		JOIN petition_versions pv ON pv.id = sig.petition_version_id
		LEFT JOIN content_documents cd
		  ON cd.entity_type = 'petition_version'
		  AND cd.entity_id = pv.id
		  AND cd.stage = 'published'
		  AND cd.locale = COALESCE(pv.source_locale, 'en')
		WHERE sig.id = ?`, sigID,
	).Scan(
		&d.ID, &name, &email, &country, &profession, &comment,
		&publishConsent, &published, &d.Status, &d.RejectedAt, &d.VerificationMethod, &d.CreatedAt,
		&d.PetitionVersionID, &docJSON, &d.Locale,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get signature detail: %w", err)
	}
	d.Name = name.String
	d.Email = email.String
	d.Country = country.String
	d.Profession = profession.String
	d.Comment = comment.String
	d.PublishConsent = publishConsent == 1
	d.Published = published == 1

	// Decode the document to extract the body
	if docJSON.Valid {
		var doc blocks.Document
		if err := json.Unmarshal([]byte(docJSON.String), &doc); err == nil {
			d.PetitionVersionBody = string(blocks.RenderHTML(&doc))
		}
	}

	// Audit history
	rows, err := s.db.Query(
		`SELECT timestamp, actor, action, target_id, detail FROM audit_log WHERE target_id = ? ORDER BY id DESC`,
		sigID,
	)
	if err != nil {
		return nil, fmt.Errorf("get signature audit history: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var e AuditEntry
		var targetID sql.NullInt64
		var detail sql.NullString
		if err := rows.Scan(&e.Timestamp, &e.Actor, &e.Action, &targetID, &detail); err != nil {
			return nil, fmt.Errorf("scan audit entry: %w", err)
		}
		if targetID.Valid {
			v := targetID.Int64
			e.TargetID = &v
		}
		e.Detail = detail.String
		d.AuditHistory = append(d.AuditHistory, e)
	}
	return &d, rows.Err()
}
