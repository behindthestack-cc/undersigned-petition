package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// contentDocumentTableName is the Content Document table.
const contentDocumentTableName = "content_documents"

// filesAllowedToNameTheTable are the only store files permitted to contain
// the Content Document table name:
//   - the module's own file, which owns every read and write;
//   - db.go, the schema/migration/seed file, frozen history (ADR-0033);
//   - the Uploads reference reader, in either of its forms: today's
//     garbage-collector file, or the image-reference file #214 introduces.
//     Allow both names; a missing one is not an error.
var filesAllowedToNameTheTable = map[string]bool{
	"content_document.go": true,
	"db.go":                true,
	"uploads_gc.go":        true,
	"uploads.go":           true,
}

// TestContentDocumentOwnership fails, naming the file, when any store
// package .go file other than the allowed ones names the Content Document
// table. This keeps the module's ownership of Content Documents checkable
// (spec #224, ADR-0042).
func TestContentDocumentOwnership(t *testing.T) {
	dir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		if filesAllowedToNameTheTable[name] {
			continue
		}

		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if strings.Contains(string(raw), contentDocumentTableName) {
			t.Errorf("%s names the Content Document table %q; only the module, db.go and the Uploads reference reader may", name, contentDocumentTableName)
		}
	}
}
