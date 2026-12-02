package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"petition/internal/blocks"
)

// newContentDocumentTestDB opens a fresh temp SQLite DB with the schema
// migrated, with no seeded rows: the module's operations take entity ids and
// kinds directly, with no foreign key onto articles or petition_versions.
func newContentDocumentTestDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := filepath.Join(t.TempDir(), "content_document_test.db")
	db, err := Open(dsn)
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := Migrate(db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func mustEncode(t *testing.T, doc *blocks.Document) string {
	t.Helper()
	raw, err := encode(doc)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	return raw
}

func TestContentDocumentInsert(t *testing.T) {
	now := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)

	t.Run("with stamp", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 1}
		stamp := &saveStamp{Hash: "h1", SavedBy: "alice", SavedAt: now}

		if err := insert(db, ref, stageWorking, editorLocale, `{"schema":1}`, stamp, now); err != nil {
			t.Fatalf("insert: %v", err)
		}

		sd, err := load(db, ref, stageWorking, editorLocale)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if sd == nil {
			t.Fatal("load returned nil")
		}
		if sd.Raw != `{"schema":1}` || sd.Rev != 1 || sd.Hash != "h1" || sd.SavedBy != "alice" || !sd.SavedAt.Equal(now) {
			t.Errorf("stored = %+v", sd)
		}
	})

	t.Run("without stamp", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 2}

		if err := insert(db, ref, stageWorking, editorLocale, `{"schema":1}`, nil, now); err != nil {
			t.Fatalf("insert: %v", err)
		}

		sd, err := load(db, ref, stageWorking, editorLocale)
		if err != nil {
			t.Fatalf("load: %v", err)
		}
		if sd == nil {
			t.Fatal("load returned nil")
		}
		if sd.Rev != 1 || sd.Hash != "" || sd.SavedBy != "" || !sd.SavedAt.IsZero() {
			t.Errorf("stored = %+v, want empty/zero stamp columns", sd)
		}
	})
}

func TestContentDocumentUpsertWorking(t *testing.T) {
	now := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)

	t.Run("insert branch, no stamp", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 1}

		rev, err := upsertWorking(db, ref, editorLocale, `{"v":1}`, nil, now)
		if err != nil {
			t.Fatalf("upsertWorking: %v", err)
		}
		if rev != 1 {
			t.Errorf("rev = %d, want 1", rev)
		}
		sd, _ := load(db, ref, stageWorking, editorLocale)
		if sd.Hash != "" || sd.SavedBy != "" || !sd.SavedAt.IsZero() {
			t.Errorf("stamp = %+v, want empty on unstamped insert", sd)
		}
	})

	t.Run("insert branch, with stamp", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 2}
		stamp := &saveStamp{Hash: "h1", SavedBy: "alice", SavedAt: now}

		rev, err := upsertWorking(db, ref, editorLocale, `{"v":1}`, stamp, now)
		if err != nil {
			t.Fatalf("upsertWorking: %v", err)
		}
		if rev != 1 {
			t.Errorf("rev = %d, want 1", rev)
		}
		sd, _ := load(db, ref, stageWorking, editorLocale)
		if sd.Hash != "h1" || sd.SavedBy != "alice" || !sd.SavedAt.Equal(now) {
			t.Errorf("stamp = %+v, want h1/alice/%v", sd, now)
		}
	})

	t.Run("update branch, no stamp leaves previous stamp", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 3}
		stamp := &saveStamp{Hash: "h1", SavedBy: "alice", SavedAt: now}
		if _, err := upsertWorking(db, ref, editorLocale, `{"v":1}`, stamp, now); err != nil {
			t.Fatalf("seed upsertWorking: %v", err)
		}

		rev, err := upsertWorking(db, ref, editorLocale, `{"v":2}`, nil, later)
		if err != nil {
			t.Fatalf("upsertWorking: %v", err)
		}
		if rev != 2 {
			t.Errorf("rev = %d, want 2", rev)
		}
		sd, _ := load(db, ref, stageWorking, editorLocale)
		if sd.Raw != `{"v":2}` {
			t.Errorf("document = %q, want updated", sd.Raw)
		}
		if sd.Hash != "h1" || sd.SavedBy != "alice" || !sd.SavedAt.Equal(now) {
			t.Errorf("previous stamp did not survive: %+v", sd)
		}
	})

	t.Run("update branch, with stamp", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 4}
		if _, err := upsertWorking(db, ref, editorLocale, `{"v":1}`, nil, now); err != nil {
			t.Fatalf("seed upsertWorking: %v", err)
		}

		stamp := &saveStamp{Hash: "h2", SavedBy: "bob", SavedAt: later}
		rev, err := upsertWorking(db, ref, editorLocale, `{"v":2}`, stamp, later)
		if err != nil {
			t.Fatalf("upsertWorking: %v", err)
		}
		if rev != 2 {
			t.Errorf("rev = %d, want 2", rev)
		}
		sd, _ := load(db, ref, stageWorking, editorLocale)
		if sd.Hash != "h2" || sd.SavedBy != "bob" || !sd.SavedAt.Equal(later) {
			t.Errorf("stamp not updated: %+v", sd)
		}
	})
}

func TestContentDocumentSaveWorking(t *testing.T) {
	now := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)

	t.Run("match", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 1}
		if err := insert(db, ref, stageWorking, editorLocale, `{"v":1}`, nil, now); err != nil {
			t.Fatalf("insert: %v", err)
		}

		newRev, conflict, err := saveWorking(db, ref, editorLocale, `{"v":2}`, 1, saveStamp{Hash: "h2", SavedBy: "bob", SavedAt: later}, later)
		if err != nil {
			t.Fatalf("saveWorking: %v", err)
		}
		if conflict != nil {
			t.Fatalf("conflict = %+v, want nil", conflict)
		}
		if newRev != 2 {
			t.Errorf("newRev = %d, want 2", newRev)
		}
		sd, _ := load(db, ref, stageWorking, editorLocale)
		if sd.Raw != `{"v":2}` || sd.Rev != 2 || sd.Hash != "h2" || sd.SavedBy != "bob" || !sd.SavedAt.Equal(later) {
			t.Errorf("stored = %+v", sd)
		}
	})

	t.Run("mismatch", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 2}
		stamp := &saveStamp{Hash: "h1", SavedBy: "alice", SavedAt: now}
		if err := insert(db, ref, stageWorking, editorLocale, `{"v":1}`, stamp, now); err != nil {
			t.Fatalf("insert: %v", err)
		}

		newRev, conflict, err := saveWorking(db, ref, editorLocale, `{"v":2}`, 99, saveStamp{Hash: "h2", SavedBy: "bob", SavedAt: later}, later)
		if err != nil {
			t.Fatalf("saveWorking: %v", err)
		}
		if newRev != 0 {
			t.Errorf("newRev = %d, want 0 on conflict", newRev)
		}
		if conflict == nil {
			t.Fatal("conflict = nil, want current rev info")
		}
		if conflict.Rev != 1 || conflict.Hash != "h1" || conflict.SavedBy != "alice" || !conflict.SavedAt.Equal(now) {
			t.Errorf("conflict = %+v, want current row's rev info", conflict)
		}
		// The row itself must be untouched.
		sd, _ := load(db, ref, stageWorking, editorLocale)
		if sd.Raw != `{"v":1}` || sd.Rev != 1 {
			t.Errorf("row changed on mismatch: %+v", sd)
		}
	})

	t.Run("absent", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 3}

		_, conflict, err := saveWorking(db, ref, editorLocale, `{"v":2}`, 1, saveStamp{Hash: "h2", SavedBy: "bob", SavedAt: later}, later)
		if !errors.Is(err, errNoWorkingCopy) {
			t.Fatalf("err = %v, want errNoWorkingCopy", err)
		}
		if conflict != nil {
			t.Errorf("conflict = %+v, want nil", conflict)
		}
	})
}

func TestContentDocumentPromote(t *testing.T) {
	now := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)

	t.Run("insert branch", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 1}
		if err := insert(db, ref, stageWorking, editorLocale, `{"v":1}`, nil, now); err != nil {
			t.Fatalf("insert working: %v", err)
		}
		// Bump the working rev to 3 so the insert branch's rev-equals-working
		// assertion is not trivially true at rev 1.
		if _, _, err := saveWorking(db, ref, editorLocale, `{"v":1}`, 1, saveStamp{SavedAt: now}, now); err != nil {
			t.Fatalf("bump rev: %v", err)
		}
		if _, _, err := saveWorking(db, ref, editorLocale, `{"v":1}`, 2, saveStamp{SavedAt: now}, now); err != nil {
			t.Fatalf("bump rev: %v", err)
		}

		if err := promote(db, ref, editorLocale, later); err != nil {
			t.Fatalf("promote: %v", err)
		}
		pub, err := load(db, ref, stagePublished, editorLocale)
		if err != nil {
			t.Fatalf("load published: %v", err)
		}
		if pub == nil {
			t.Fatal("promote did not create a published row")
		}
		if pub.Rev != 3 {
			t.Errorf("published rev = %d, want working rev 3", pub.Rev)
		}
		if pub.Hash != "" || pub.SavedBy != "" || !pub.SavedAt.IsZero() {
			t.Errorf("published stamp = %+v, want NULL on insert", pub)
		}
	})

	t.Run("update branch", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 2}
		pubStamp := &saveStamp{Hash: "pub-hash", SavedBy: "carol", SavedAt: now}
		if err := insert(db, ref, stagePublished, editorLocale, `{"v":0}`, pubStamp, now); err != nil {
			t.Fatalf("seed published: %v", err)
		}
		if err := insert(db, ref, stageWorking, editorLocale, `{"v":1}`, nil, now); err != nil {
			t.Fatalf("insert working: %v", err)
		}

		if err := promote(db, ref, editorLocale, later); err != nil {
			t.Fatalf("promote: %v", err)
		}
		pub, err := load(db, ref, stagePublished, editorLocale)
		if err != nil {
			t.Fatalf("load published: %v", err)
		}
		if pub.Rev != 2 {
			t.Errorf("published rev = %d, want working rev(1) + 1 = 2", pub.Rev)
		}
		if pub.Raw != `{"v":1}` {
			t.Errorf("published document = %q, want working's document", pub.Raw)
		}
		if pub.Hash != "pub-hash" || pub.SavedBy != "carol" || !pub.SavedAt.Equal(now) {
			t.Errorf("published stamp changed on promote: %+v, want untouched", pub)
		}
	})

	t.Run("no-op without a working copy", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 3}

		if err := promote(db, ref, editorLocale, now); err != nil {
			t.Fatalf("promote: %v", err)
		}
		pub, err := load(db, ref, stagePublished, editorLocale)
		if err != nil {
			t.Fatalf("load published: %v", err)
		}
		if pub != nil {
			t.Errorf("promote created a published row with no working copy: %+v", pub)
		}
	})
}

func TestContentDocumentReset(t *testing.T) {
	now := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)

	t.Run("insert branch", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 1}
		pubStamp := &saveStamp{Hash: "pub-hash", SavedBy: "carol", SavedAt: now}
		if err := insert(db, ref, stagePublished, editorLocale, `{"pub":1}`, pubStamp, now); err != nil {
			t.Fatalf("insert published: %v", err)
		}

		if err := reset(db, ref, editorLocale, "dave", later); err != nil {
			t.Fatalf("reset: %v", err)
		}
		working, err := load(db, ref, stageWorking, editorLocale)
		if err != nil {
			t.Fatalf("load working: %v", err)
		}
		if working == nil {
			t.Fatal("reset did not create a working row")
		}
		if working.Rev != 1 || working.Raw != `{"pub":1}` {
			t.Errorf("working = %+v, want published's rev(1) and document", working)
		}
		if working.Hash != "" || working.SavedBy != "" || !working.SavedAt.IsZero() {
			t.Errorf("working stamp = %+v, want untouched (NULL): the insert branch is unchanged", working)
		}
	})

	t.Run("update branch (#219 fixed): publish at rev 5, save to 6, reset gives 7", func(t *testing.T) { // FLIPPED: T6
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 2}

		// Seed a Working Copy already at rev 5, as if it had been saved there.
		if _, err := db.Exec(
			`INSERT INTO content_documents (entity_type, entity_id, stage, locale, document, rev, updated_at) VALUES (?, ?, 'working', ?, ?, 5, ?)`,
			ref.kind, ref.id, editorLocale, `{"v":5}`, now,
		); err != nil {
			t.Fatalf("seed working rev 5: %v", err)
		}

		// Publish at rev 5: insert branch of promote.
		if err := promote(db, ref, editorLocale, now); err != nil {
			t.Fatalf("promote: %v", err)
		}
		pub, _ := load(db, ref, stagePublished, editorLocale)
		if pub.Rev != 5 {
			t.Fatalf("published rev = %d, want 5", pub.Rev)
		}

		// One save bumps Working to rev 6.
		newRev, conflict, err := saveWorking(db, ref, editorLocale, `{"v":6}`, 5, saveStamp{SavedAt: now}, now)
		if err != nil {
			t.Fatalf("saveWorking: %v", err)
		}
		if conflict != nil || newRev != 6 {
			t.Fatalf("saveWorking = (%d, %+v), want (6, nil)", newRev, conflict)
		}

		// FLIPPED: T6 — reset now derives the new Working rev from one more
		// than the larger of the Working (6) and Published (5) revs, so it
		// never lands below either (#219), and stamps the actor, the time
		// and the digest of the reset (published) bytes (#221).
		if err := reset(db, ref, editorLocale, "erin", later); err != nil {
			t.Fatalf("reset: %v", err)
		}
		working, err := load(db, ref, stageWorking, editorLocale)
		if err != nil {
			t.Fatalf("load working: %v", err)
		}
		if working.Rev != 7 {
			t.Errorf("working rev = %d, want 7 (max(working 6, published 5) + 1)", working.Rev)
		}
		if working.Raw != `{"v":5}` {
			t.Errorf("working document = %q, want published's document", working.Raw)
		}
		wantHash := blocks.DocumentDigest([]byte(`{"v":5}`))
		if working.Hash != wantHash || working.SavedBy != "erin" || !working.SavedAt.Equal(later) {
			t.Errorf("working stamp = %+v, want hash=%q by=%q at=%v", working, wantHash, "erin", later)
		}
	})
}

func TestContentDocumentRevInfo(t *testing.T) {
	now := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)

	t.Run("absent", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 1}

		info, err := revInfo(db, ref, editorLocale)
		if err != nil {
			t.Fatalf("revInfo: %v", err)
		}
		if info != nil {
			t.Errorf("info = %+v, want nil", info)
		}
	})

	t.Run("present", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 2}
		stamp := &saveStamp{Hash: "h1", SavedBy: "alice", SavedAt: now}
		if err := insert(db, ref, stageWorking, editorLocale, `{"v":1}`, stamp, now); err != nil {
			t.Fatalf("insert: %v", err)
		}

		info, err := revInfo(db, ref, editorLocale)
		if err != nil {
			t.Fatalf("revInfo: %v", err)
		}
		if info == nil {
			t.Fatal("info = nil, want present")
		}
		if info.Rev != 1 || info.Hash != "h1" || info.SavedBy != "alice" || !info.SavedAt.Equal(now) {
			t.Errorf("info = %+v", info)
		}
	})
}

func TestContentDocumentLoadMany(t *testing.T) {
	db := newContentDocumentTestDB(t)
	now := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)

	for _, id := range []int64{1, 2} {
		ref := entityRef{kind: entityKindArticle, id: id}
		if err := insert(db, ref, stageWorking, editorLocale, `{"id":1}`, nil, now); err != nil {
			t.Fatalf("insert %d: %v", id, err)
		}
	}
	// id 3 is deliberately absent.

	got, err := loadMany(db, entityKindArticle, []int64{1, 2, 3}, stageWorking, editorLocale)
	if err != nil {
		t.Fatalf("loadMany: %v", err)
	}
	if _, ok := got[1]; !ok {
		t.Error("id 1 missing from result")
	}
	if _, ok := got[2]; !ok {
		t.Error("id 2 missing from result")
	}
	if _, ok := got[3]; ok {
		t.Error("id 3 present in result, want absent")
	}
	if len(got) != 2 {
		t.Errorf("len(got) = %d, want 2", len(got))
	}
}

// resolveFixtureSidecar builds a translation record covering every Text Slot
// of src, hashed through blocks.Extract + blocks.SourceHash — the same
// technique used by TestOracleStale (#211/#213), reused here rather than
// invented again.
func resolveFixtureSidecar(src *blocks.Document) blocks.TranslationSidecar {
	sidecar := blocks.TranslationSidecar{}
	for _, slot := range blocks.Extract(src) {
		sidecar[slot.Path] = blocks.TranslationEntry{
			SourceHash: blocks.SourceHash(slot.Text, slot.Markup),
			Provenance: "machine",
		}
	}
	return sidecar
}

func insertPublished(t *testing.T, db *sql.DB, ref entityRef, locale string, doc *blocks.Document) {
	t.Helper()
	raw := mustEncode(t, doc)
	if err := insert(db, ref, stagePublished, locale, raw, nil, time.Now()); err != nil {
		t.Fatalf("insert published %s: %v", locale, err)
	}
}

func TestContentDocumentResolvePublished(t *testing.T) {
	chain := []string{"en", "de", "fr"}

	t.Run("requested locale wins", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 1}
		insertPublished(t, db, ref, "en", oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour"))
		insertPublished(t, db, ref, "de", oracleStaleDoc("DE: Why we act", "<p>DE: Sign now</p>", "DE: Every tree counts", "DE: A neighbour"))

		rd, err := resolvePublished(db, ref, "en", "de", chain)
		if err != nil {
			t.Fatalf("resolvePublished: %v", err)
		}
		if rd == nil || rd.Locale != "de" {
			t.Fatalf("rd = %+v, want locale de", rd)
		}
	})

	t.Run("chain order when requested locale is absent", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 2}
		insertPublished(t, db, ref, "en", oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour"))
		insertPublished(t, db, ref, "fr", oracleStaleDoc("FR: Why we act", "<p>FR: Sign now</p>", "FR: Every tree counts", "FR: A neighbour"))

		// Requested 'de' is absent; chain order (en, de, fr) without 'de'
		// walks to 'en' before 'fr'.
		rd, err := resolvePublished(db, ref, "en", "de", chain)
		if err != nil {
			t.Fatalf("resolvePublished: %v", err)
		}
		if rd == nil || rd.Locale != "en" {
			t.Fatalf("rd = %+v, want locale en", rd)
		}
	})

	t.Run("nil when no locale has a document", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 3}

		rd, err := resolvePublished(db, ref, "en", "de", chain)
		if err != nil {
			t.Fatalf("resolvePublished: %v", err)
		}
		if rd != nil {
			t.Errorf("rd = %+v, want nil", rd)
		}
	})

	t.Run("stale against a changed source", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 4}
		before := oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
		sidecar := resolveFixtureSidecar(before)
		after := oracleStaleDoc("Why we act", "<p>Sign today</p>", "Every tree counts", "A neighbour")
		translated := oracleStaleTranslated(before, sidecar)

		insertPublished(t, db, ref, "en", after)
		insertPublished(t, db, ref, "de", translated)

		rd, err := resolvePublished(db, ref, "en", "de", chain)
		if err != nil {
			t.Fatalf("resolvePublished: %v", err)
		}
		if rd == nil || !rd.Stale {
			t.Fatalf("rd = %+v, want Stale true", rd)
		}
	})

	t.Run("source locale is never stale", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 5}
		before := oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
		sidecar := resolveFixtureSidecar(before)
		after := oracleStaleDoc("Why we act", "<p>Sign today</p>", "Every tree counts", "A neighbour")
		translated := oracleStaleTranslated(before, sidecar)

		insertPublished(t, db, ref, "en", after)
		insertPublished(t, db, ref, "de", translated)

		// Requesting the source locale itself must never be marked Stale,
		// even though 'de' (above) would be.
		rd, err := resolvePublished(db, ref, "en", "en", chain)
		if err != nil {
			t.Fatalf("resolvePublished: %v", err)
		}
		if rd == nil || rd.Locale != "en" {
			t.Fatalf("rd = %+v, want locale en", rd)
		}
		if rd.Stale {
			t.Error("Stale = true, want false (source locale is never stale)")
		}
	})

	t.Run("empty translation record is not stale", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 6}
		after := oracleStaleDoc("Why we act", "<p>Sign today</p>", "Every tree counts", "A neighbour")
		// 'de' document carries no translation record at all.
		deDoc := oracleStaleDoc("DE: Why we act", "<p>DE: Sign now</p>", "DE: Every tree counts", "DE: A neighbour")

		insertPublished(t, db, ref, "en", after)
		insertPublished(t, db, ref, "de", deDoc)

		rd, err := resolvePublished(db, ref, "en", "de", chain)
		if err != nil {
			t.Fatalf("resolvePublished: %v", err)
		}
		if rd == nil {
			t.Fatal("rd = nil")
		}
		if rd.Stale {
			t.Error("Stale = true, want false (empty translation record is never stale)")
		}
	})

	t.Run("missing source document is not stale", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 7}
		before := oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")
		sidecar := resolveFixtureSidecar(before)
		translated := oracleStaleTranslated(before, sidecar)

		// No 'en' (source) document published at all.
		insertPublished(t, db, ref, "de", translated)

		rd, err := resolvePublished(db, ref, "en", "de", chain)
		if err != nil {
			t.Fatalf("resolvePublished: %v", err)
		}
		if rd == nil {
			t.Fatal("rd = nil")
		}
		if rd.Stale {
			t.Error("Stale = true, want false (missing source document is never stale)")
		}
	})

	t.Run("decode failure is returned as an error", func(t *testing.T) {
		db := newContentDocumentTestDB(t)
		ref := entityRef{kind: entityKindArticle, id: 8}
		// A duplicate Block id makes blocks.Document's custom UnmarshalJSON
		// fail, as in TestOracleContentDocumentDecodeFailure (#225/#224).
		const duplicateBlockIDDoc = `{"schema":1,"title":"Broken","blocks":[` +
			`{"id":"00000000-0000-0000-0000-000000000001","type":"rich_text","html":"<p>One</p>"},` +
			`{"id":"00000000-0000-0000-0000-000000000001","type":"rich_text","html":"<p>Two</p>"}` +
			`]}`
		if err := insert(db, ref, stagePublished, "en", duplicateBlockIDDoc, nil, time.Now()); err != nil {
			t.Fatalf("insert malformed doc: %v", err)
		}

		_, err := resolvePublished(db, ref, "en", "en", chain)
		if err == nil {
			t.Fatal("resolvePublished returned nil error, want decode failure")
		}
	})
}

func TestContentDocumentEncodeDecode(t *testing.T) {
	doc := oracleStaleDoc("Why we act", "<p>Sign now</p>", "Every tree counts", "A neighbour")

	raw, err := encode(doc)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	var want []byte
	want, err = json.Marshal(doc)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if raw != string(want) {
		t.Errorf("encode = %q, want %q", raw, string(want))
	}

	got, err := decode(raw)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Blocks[0].Heading.Text != doc.Blocks[0].Heading.Text {
		t.Errorf("decoded heading = %q, want %q", got.Blocks[0].Heading.Text, doc.Blocks[0].Heading.Text)
	}
}
