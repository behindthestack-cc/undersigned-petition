package store

import (
	"database/sql"
	"fmt"

	"petition/internal/blocks"
)

// ImageReferences returns every raw Upload reference in the database: every
// Image Block's src from every content_documents row (every entity, stage
// and Locale), and every non-empty article hero path, working and
// published. A reference is returned as-is; it is the caller's job (the
// uploads package) to decide which references are its own (ADR-0041).
//
// It fails closed: the first content document that cannot be decoded aborts
// the walk and returns nil and an error naming the row, wrapping the decode
// error with %w. Empty documents are skipped.
func ImageReferences(db *sql.DB) ([]string, error) {
	var refs []string

	rows, err := db.Query(`SELECT entity_type, entity_id, stage, locale, document FROM content_documents`)
	if err != nil {
		return nil, fmt.Errorf("query content_documents: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var entityType, stage, locale, docJSON string
		var entityID int64
		if err := rows.Scan(&entityType, &entityID, &stage, &locale, &docJSON); err != nil {
			return nil, fmt.Errorf("scan content document: %w", err)
		}
		if docJSON == "" {
			continue
		}

		var doc blocks.Document
		if err := doc.UnmarshalJSON([]byte(docJSON)); err != nil {
			return nil, fmt.Errorf("content document %s/%d/%s/%s cannot be decoded: %w", entityType, entityID, stage, locale, err)
		}
		for _, b := range doc.Blocks {
			if b.Type == blocks.BlockTypeImage && b.Image != nil {
				refs = append(refs, b.Image.Src)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("rows iteration: %w", err)
	}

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
		if imgPath != "" {
			refs = append(refs, imgPath)
		}
		if pubImgPath != "" {
			refs = append(refs, pubImgPath)
		}
	}
	if err := aRows.Err(); err != nil {
		return nil, fmt.Errorf("article rows iteration: %w", err)
	}

	return refs, nil
}
