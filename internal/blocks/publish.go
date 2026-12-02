package blocks

import "strings"

// PublishRefusal is why a Publish was refused, from a closed set: an
// Article with no title, a document with no Visible Text, an Image Block
// with neither alt text nor the decorative mark, or a document written by a
// newer editor version. The same rules hold for the Article and the
// Petition, except the title, which the Petition does not have. See
// ADR-0043 and CONTEXT.md's Publish Refusal entry.
type PublishRefusal string

const (
	PublishRefusalSchema        PublishRefusal = "schema"
	PublishRefusalNoTitle       PublishRefusal = "no_title"
	PublishRefusalNoVisibleText PublishRefusal = "no_visible_text"
	PublishRefusalImageAlt      PublishRefusal = "image_alt"
)

// CheckPublish checks doc against the Publish rules and returns the first
// failing reason, checked in this order:
//
//  1. schema: doc's schema is newer than this build supports.
//  2. no_title: only checked when titleRequired. The envelope title is
//     absent or empty after trimming whitespace.
//  3. no_visible_text: HasVisibleText is false.
//  4. image_alt: an Image Block has empty alt text and is not marked
//     decorative.
//
// It returns "" when doc passes every rule. A document that cannot be
// decoded is never passed here — that is an internal error, handled where
// documents are decoded.
func CheckPublish(doc *Document, titleRequired bool) PublishRefusal {
	if !SchemaSupported(doc) {
		return PublishRefusalSchema
	}
	if titleRequired && strings.TrimSpace(DocumentTitle(doc)) == "" {
		return PublishRefusalNoTitle
	}
	if !HasVisibleText(doc) {
		return PublishRefusalNoVisibleText
	}
	for _, b := range doc.Blocks {
		if b.Type == BlockTypeImage && b.Image != nil && b.Image.Alt == "" && !b.Image.Decorative {
			return PublishRefusalImageAlt
		}
	}
	return ""
}
