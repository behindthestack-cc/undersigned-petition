package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"petition/internal/blocks"
)

// uploadAgeThreshold is the minimum age of an unreferenced upload before it
// can be deleted by garbage collection. Set to 7 days.
const uploadAgeThreshold = 7 * 24 * time.Hour

// UploadsGarbageCollect finds orphaned upload files in uploadDir that are not
// referenced by any content document or article hero path and are older than
// 7 days. When dryRun is true, it only lists orphans; when false, it deletes
// them. Returns the list of orphan filenames (relative to uploadDir).
func UploadsGarbageCollect(db *sql.DB, uploadDir string, now time.Time, dryRun bool) ([]string, error) {
	refs, err := collectReferencedPaths(db)
	if err != nil {
		return nil, fmt.Errorf("collect referenced paths: %w", err)
	}

	entries, err := os.ReadDir(uploadDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read upload dir: %w", err)
	}

	var orphans []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()

		// Skip files in referenced set
		if refs[name] {
			continue
		}

		info, err := entry.Info()
		if err != nil {
			return nil, fmt.Errorf("stat %s: %w", name, err)
		}

		age := now.Sub(info.ModTime())
		if age < uploadAgeThreshold {
			continue
		}

		if !dryRun {
			path := filepath.Join(uploadDir, name)
			if err := os.Remove(path); err != nil {
				return nil, fmt.Errorf("remove %s: %w", name, err)
			}
		}

		orphans = append(orphans, name)
	}

	return orphans, nil
}

// collectReferencedPaths gathers all upload filenames referenced by
// content_documents (image block src fields) and articles (image_path,
// published_image_path). Returns a set of bare filenames.
func collectReferencedPaths(db *sql.DB) (map[string]bool, error) {
	refs := make(map[string]bool)

	// Collect from content_documents — all stages, all locales
	rows, err := db.Query(`SELECT document FROM content_documents`)
	if err != nil {
		return nil, fmt.Errorf("query content_documents: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var docJSON string
		if err := rows.Scan(&docJSON); err != nil {
			return nil, fmt.Errorf("scan document: %w", err)
		}
		if docJSON == "" {
			continue
		}
		collectImageSrcs([]byte(docJSON), refs)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows iteration: %w", err)
	}

	// Collect from articles — working and published image paths
	aRows, err := db.Query(`SELECT COALESCE(image_path,''), COALESCE(published_image_path,'') FROM articles`)
	if err != nil {
		return nil, fmt.Errorf("query articles: %w", err)
	}
	defer aRows.Close()

	for aRows.Next() {
		var imgPath, pubImgPath string
		if err := aRows.Scan(&imgPath, &pubImgPath); err != nil {
			return nil, fmt.Errorf("scan article paths: %w", err)
		}
		if name := pathFromUpload(imgPath); name != "" {
			refs[name] = true
		}
		if name := pathFromUpload(pubImgPath); name != "" {
			refs[name] = true
		}
	}
	if err := aRows.Err(); err != nil {
		return nil, fmt.Errorf("article rows iteration: %w", err)
	}

	return refs, nil
}

// collectImageSrcs parses a document JSON and adds any image block src values
// that reference the /uploads/ directory to the refs set.
func collectImageSrcs(docJSON []byte, refs map[string]bool) {
	var doc blocks.Document
	if err := doc.UnmarshalJSON(docJSON); err != nil {
		return
	}
	for _, b := range doc.Blocks {
		if b.Type == blocks.BlockTypeImage && b.Image != nil {
			if name := pathFromUpload(b.Image.Src); name != "" {
				refs[name] = true
			}
		}
	}
}

// pathFromUpload extracts the bare filename from a path like
// "/uploads/abc123.jpg" and returns "abc123.jpg". Returns "" if the path does
// not start with "/uploads/".
func pathFromUpload(p string) string {
	const prefix = "/uploads/"
	if strings.HasPrefix(p, prefix) {
		return p[len(prefix):]
	}
	return ""
}