package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"petition/internal/blocks"
)

// querier is satisfied by both *sql.DB and *sql.Tx. The store's connection
// pool has a single open connection, so an operation called inside the audit
// runner (see audited) must be given the runner's *sql.Tx: reaching for the
// store's own *sql.DB handle there hangs waiting for the connection the
// runner's transaction is already holding, rather than failing.
type querier interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// The two kinds of entity that own a Content Document, stored as today's
// strings in content_documents.entity_type.
const (
	entityKindArticle         = "article"
	entityKindPetitionVersion = "petition_version"
)

// The two stages a Content Document can be stored at.
const (
	stageWorking   = "working"
	stagePublished = "published"
)

// editorLocale is the Locale editor paths read and write, until per-Locale
// editing (translation review spec) lets an editor work in the entity's own
// Source Locale.
const editorLocale = "en"

// entityRef identifies one entity: its kind plus its id.
type entityRef struct {
	kind string
	id   int64
}

// storedDocument is a Content Document as read from content_documents: the
// raw stored JSON, its rev, and its last-saved hash, saver and time. The
// stamp fields are empty or zero when the column is NULL, matching how
// today's callers read them.
type storedDocument struct {
	Raw     string
	Rev     int
	Hash    string
	SavedBy string
	SavedAt time.Time
}

// saveStamp is the last-saved hash, saver and time written alongside a save.
type saveStamp struct {
	Hash    string
	SavedBy string
	SavedAt time.Time
}

// RevInfo holds the current revision metadata for a content document.
type RevInfo struct {
	Rev     int
	Hash    string
	SavedBy string
	SavedAt time.Time
}

// ResolvedDocument is the result of resolving a Content Document's locale
// against the requested locale and fallback chain.
type ResolvedDocument struct {
	Locale   string
	Document *blocks.Document
	Stale    bool
}

// errNoWorkingCopy is returned by saveWorking when the entity has no Working
// Copy at all. Each entity maps this sentinel onto its own error text.
var errNoWorkingCopy = errors.New("content document: no working copy")

// ErrPublishConflict reports that a Publish operation's in-transaction rev
// re-check found the Working Copy's rev no longer matches the rev the
// operation validated against: something saved over it since. Shared
// across entities (ADR-0043): the service layer maps it to its own
// conflict error.
var ErrPublishConflict = errors.New("content document: working copy changed since it was last read")

// checkRev re-checks a Content Document's Working Copy rev against want,
// using q (the Publish operation's transaction). A mismatch, or no Working
// Copy at all, is ErrPublishConflict.
func checkRev(q querier, ref entityRef, locale string, want int) error {
	info, err := revInfo(q, ref, locale)
	if err != nil {
		return err
	}
	if info == nil || info.Rev != want {
		return ErrPublishConflict
	}
	return nil
}

// load returns the stored Content Document for ref at stage and locale, or
// nil if absent.
func load(q querier, ref entityRef, stage, locale string) (*storedDocument, error) {
	var sd storedDocument
	var hash, savedBy sql.NullString
	var savedAt sql.NullTime
	err := q.QueryRow(
		`SELECT document, rev, last_saved_hash, last_saved_by, last_saved_at
		 FROM content_documents
		 WHERE entity_type = ? AND entity_id = ? AND stage = ? AND locale = ?`,
		ref.kind, ref.id, stage, locale,
	).Scan(&sd.Raw, &sd.Rev, &hash, &savedBy, &savedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load content document: %w", err)
	}
	if hash.Valid {
		sd.Hash = hash.String
	}
	if savedBy.Valid {
		sd.SavedBy = savedBy.String
	}
	if savedAt.Valid {
		sd.SavedAt = savedAt.Time
	}
	return &sd, nil
}

// loadMany returns the stored Content Documents for every id in ids, of the
// given kind, at stage and locale, keyed by entity id. Absent ids are
// missing from the map.
func loadMany(q querier, kind string, ids []int64, stage, locale string) (map[int64]*storedDocument, error) {
	result := make(map[int64]*storedDocument)
	if len(ids) == 0 {
		return result, nil
	}

	placeholders := make([]string, len(ids))
	args := make([]interface{}, 0, len(ids)+3)
	args = append(args, kind)
	for i, id := range ids {
		placeholders[i] = "?"
		args = append(args, id)
	}
	args = append(args, stage, locale)

	query := fmt.Sprintf(
		`SELECT entity_id, document, rev, last_saved_hash, last_saved_by, last_saved_at
		 FROM content_documents
		 WHERE entity_type = ? AND entity_id IN (%s) AND stage = ? AND locale = ?`,
		strings.Join(placeholders, ","),
	)
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("load many content documents: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id int64
		var sd storedDocument
		var hash, savedBy sql.NullString
		var savedAt sql.NullTime
		if err := rows.Scan(&id, &sd.Raw, &sd.Rev, &hash, &savedBy, &savedAt); err != nil {
			return nil, fmt.Errorf("scan content document: %w", err)
		}
		if hash.Valid {
			sd.Hash = hash.String
		}
		if savedBy.Valid {
			sd.SavedBy = savedBy.String
		}
		if savedAt.Valid {
			sd.SavedAt = savedAt.Time
		}
		result[id] = &sd
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate content documents: %w", err)
	}
	return result, nil
}

// insert writes a new Content Document at rev 1. A nil stamp leaves the
// three stamp columns NULL.
func insert(q querier, ref entityRef, stage, locale, raw string, stamp *saveStamp, now time.Time) error {
	var hash, savedBy interface{}
	var savedAt interface{}
	if stamp != nil {
		hash, savedBy, savedAt = stamp.Hash, stamp.SavedBy, stamp.SavedAt
	}
	_, err := q.Exec(`
		INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, last_saved_hash, last_saved_by, last_saved_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, ?)`,
		ref.kind, ref.id, stage, locale, raw, hash, savedBy, savedAt, now,
	)
	if err != nil {
		return fmt.Errorf("insert content document: %w", err)
	}
	return nil
}

// upsertWorking inserts the Working Copy at rev 1, or else sets its document,
// rev + 1 and updated_at. A non-nil stamp also sets the three stamp columns
// on both branches; a nil stamp leaves them untouched on update (NULL on
// insert). Returns the resulting rev.
func upsertWorking(q querier, ref entityRef, locale, raw string, stamp *saveStamp, now time.Time) (int, error) {
	var err error
	if stamp != nil {
		_, err = q.Exec(`
			INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, last_saved_hash, last_saved_by, last_saved_at, updated_at)
			VALUES (?, ?, 'working', ?, ?, 1, ?, ?, ?, ?)
			ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
				document = excluded.document,
				rev = rev + 1,
				last_saved_hash = excluded.last_saved_hash,
				last_saved_by = excluded.last_saved_by,
				last_saved_at = excluded.last_saved_at,
				updated_at = excluded.updated_at`,
			ref.kind, ref.id, locale, raw, stamp.Hash, stamp.SavedBy, stamp.SavedAt, now,
		)
	} else {
		_, err = q.Exec(`
			INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
			VALUES (?, ?, 'working', ?, ?, 1, ?)
			ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
				document = excluded.document,
				rev = rev + 1,
				updated_at = excluded.updated_at`,
			ref.kind, ref.id, locale, raw, now,
		)
	}
	if err != nil {
		return 0, fmt.Errorf("upsert working content document: %w", err)
	}

	var rev int
	if err := q.QueryRow(
		`SELECT rev FROM content_documents WHERE entity_type = ? AND entity_id = ? AND stage = 'working' AND locale = ?`,
		ref.kind, ref.id, locale,
	).Scan(&rev); err != nil {
		return 0, fmt.Errorf("read back rev: %w", err)
	}
	return rev, nil
}

// saveWorking updates the Working Copy only where rev matches, setting
// rev + 1 and the stamp. On no match, if a Working Copy exists, its current
// rev info is returned as the conflict. If none exists, errNoWorkingCopy is
// returned so that each entity can map it onto its own error text.
func saveWorking(q querier, ref entityRef, locale, raw string, rev int, stamp saveStamp, now time.Time) (newRev int, conflict *RevInfo, err error) {
	res, err := q.Exec(`
		UPDATE content_documents
		SET document = ?, rev = rev + 1, last_saved_hash = ?, last_saved_by = ?, last_saved_at = ?, updated_at = ?
		WHERE entity_type = ? AND entity_id = ? AND stage = 'working' AND locale = ? AND rev = ?`,
		raw, stamp.Hash, stamp.SavedBy, stamp.SavedAt, now, ref.kind, ref.id, locale, rev,
	)
	if err != nil {
		return 0, nil, fmt.Errorf("save working content document: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, nil, fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		info, err := revInfo(q, ref, locale)
		if err != nil {
			return 0, nil, err
		}
		if info == nil {
			return 0, nil, errNoWorkingCopy
		}
		return 0, info, nil
	}
	return rev + 1, nil, nil
}

// promote copies the Working Copy's document into the Published Copy. Rev is
// the Working Copy's rev on insert, or the Working Copy's rev + 1 when a
// Published Copy already exists. Stamp columns are not copied: NULL on
// insert, untouched on update. No-op if no Working Copy exists.
func promote(q querier, ref entityRef, locale string, now time.Time) error {
	_, err := q.Exec(`
		INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
		SELECT entity_type, entity_id, 'published', locale, document, rev, ?
		FROM content_documents
		WHERE entity_type = ? AND entity_id = ? AND stage = 'working' AND locale = ?
		ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
			document = excluded.document,
			rev = excluded.rev + 1,
			updated_at = excluded.updated_at`,
		now, ref.kind, ref.id, locale,
	)
	if err != nil {
		return fmt.Errorf("promote content document: %w", err)
	}
	return nil
}

// reset is the mirror of promote, Published → Working. On insert (no
// existing Working Copy) it is unchanged: rev is the Published Copy's rev,
// stamps stay NULL. On update (#219) it sets rev to one more than the larger
// of the existing Working Copy's rev and the Published Copy's rev, so the
// new Working Copy's rev is never lower than either, and stamps
// last_saved_by/at/hash with actor, now, and the digest of the reset bytes
// (#221), using the same digest function autosave uses. No-op if no
// Published Copy exists.
func reset(q querier, ref entityRef, locale, actor string, now time.Time) error {
	pub, err := load(q, ref, stagePublished, locale)
	if err != nil {
		return fmt.Errorf("reset content document: %w", err)
	}
	if pub == nil {
		return nil
	}
	hash := blocks.DocumentDigest([]byte(pub.Raw))
	_, err = q.Exec(`
		INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at)
		VALUES (?, ?, 'working', ?, ?, ?, ?)
		ON CONFLICT(entity_type, entity_id, stage, locale) DO UPDATE SET
			document = excluded.document,
			rev = max(excluded.rev, content_documents.rev) + 1,
			last_saved_hash = ?,
			last_saved_by = ?,
			last_saved_at = ?,
			updated_at = excluded.updated_at`,
		ref.kind, ref.id, locale, pub.Raw, pub.Rev, now,
		hash, actor, now,
	)
	if err != nil {
		return fmt.Errorf("reset content document: %w", err)
	}
	return nil
}

// revInfo returns the Working Copy's rev, hash, saver and time, or nil if it
// does not exist.
func revInfo(q querier, ref entityRef, locale string) (*RevInfo, error) {
	var info RevInfo
	var hash, savedBy sql.NullString
	var savedAt sql.NullTime
	err := q.QueryRow(
		`SELECT rev, last_saved_hash, last_saved_by, last_saved_at
		 FROM content_documents
		 WHERE entity_type = ? AND entity_id = ? AND stage = 'working' AND locale = ?`,
		ref.kind, ref.id, locale,
	).Scan(&info.Rev, &hash, &savedBy, &savedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("content document rev info: %w", err)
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

// resolvePublished fetches the Published Copies for the chain's locales in
// one query, decoding each one, then walks the requested locale first and
// the chain without it. It returns the winner, or nil when no locale has a
// document. Stale follows the post-#210 staleness rule: the source locale is
// never stale; an empty translation record and a missing source document
// mean not stale; otherwise it is stale when StaleSlots is non-empty. There
// is no source locale append: ADR-0042 records it as dead.
func resolvePublished(q querier, ref entityRef, sourceLocale, requestedLocale string, chain []string) (*ResolvedDocument, error) {
	placeholders := make([]string, len(chain))
	args := make([]interface{}, 0, len(chain)+2)
	args = append(args, ref.kind, ref.id)
	for i, loc := range chain {
		placeholders[i] = "?"
		args = append(args, loc)
	}

	query := fmt.Sprintf(`
		SELECT locale, document
		FROM content_documents
		WHERE entity_type = ? AND entity_id = ? AND stage = 'published' AND locale IN (%s)`,
		strings.Join(placeholders, ","),
	)
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("resolve published content documents: %w", err)
	}
	defer rows.Close()

	docsByLocale := make(map[string]*blocks.Document)
	for rows.Next() {
		var loc, raw string
		if err := rows.Scan(&loc, &raw); err != nil {
			return nil, fmt.Errorf("scan resolved document: %w", err)
		}
		doc, err := decode(raw)
		if err != nil {
			return nil, fmt.Errorf("decode resolved document: %w", err)
		}
		docsByLocale[loc] = doc
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate resolved documents: %w", err)
	}

	order := make([]string, 0, len(chain)+1)
	order = append(order, requestedLocale)
	for _, loc := range chain {
		if loc != requestedLocale {
			order = append(order, loc)
		}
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
		return nil, nil
	}

	stale := false
	if winnerLocale != sourceLocale {
		if srcDoc := docsByLocale[sourceLocale]; srcDoc != nil {
			stale = len(blocks.StaleSlots(winner, srcDoc)) > 0
		}
	}

	return &ResolvedDocument{
		Locale:   winnerLocale,
		Document: winner,
		Stale:    stale,
	}, nil
}

// encode is today's json.Marshal of a Block Document.
func encode(doc *blocks.Document) (string, error) {
	raw, err := json.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("encode content document: %w", err)
	}
	return string(raw), nil
}

// decode is today's json.Unmarshal of a Block Document.
func decode(raw string) (*blocks.Document, error) {
	var doc blocks.Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, fmt.Errorf("decode content document: %w", err)
	}
	return &doc, nil
}

// BulkAvailableLocales returns, for each entity ID, the distinct locale codes
// that have a content_document row for the given entity type and stage, in one
// bulk query. IDs with no rows are absent from the map.
func (s *PetitionStore) BulkAvailableLocales(entityType string, entityIDs []int64, stage string) (map[int64][]string, error) {
	if len(entityIDs) == 0 {
		return map[int64][]string{}, nil
	}

	placeholders := make([]string, len(entityIDs))
	args := make([]interface{}, 0, len(entityIDs)+2)
	args = append(args, entityType)
	for i, id := range entityIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}
	args = append(args, stage)

	query := fmt.Sprintf(
		`SELECT entity_id, locale FROM content_documents WHERE entity_type = ? AND entity_id IN (%s) AND stage = ?`,
		strings.Join(placeholders, ","),
	)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("bulk available locales: %w", err)
	}
	defer rows.Close()

	result := make(map[int64][]string)
	for rows.Next() {
		var entityID int64
		var locale string
		if err := rows.Scan(&entityID, &locale); err != nil {
			return nil, fmt.Errorf("scan bulk available locale: %w", err)
		}
		result[entityID] = append(result[entityID], locale)
	}
	return result, rows.Err()
}

// AvailableLocales returns the distinct locale codes that have a content_document
// row for the given entity type, entity ID, and stage.
func (s *PetitionStore) AvailableLocales(entityType string, entityID int64, stage string) ([]string, error) {
	rows, err := s.db.Query(
		`SELECT DISTINCT locale FROM content_documents WHERE entity_type = ? AND entity_id = ? AND stage = ?`,
		entityType, entityID, stage,
	)
	if err != nil {
		return nil, fmt.Errorf("available locales: %w", err)
	}
	defer rows.Close()
	var locales []string
	for rows.Next() {
		var loc string
		if err := rows.Scan(&loc); err != nil {
			return nil, fmt.Errorf("scan available locale: %w", err)
		}
		locales = append(locales, loc)
	}
	return locales, rows.Err()
}
