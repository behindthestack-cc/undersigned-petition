package blocks

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

// ValidatePublish checks a document for publish-readiness:
// every Image Block must have non-empty alt text or be explicitly decorative.
// Returns an error naming the first offending block ID.
func ValidatePublish(doc *Document) error {
	if doc == nil {
		return nil
	}
	for _, b := range doc.Blocks {
		if b.Type == BlockTypeImage && b.Image != nil {
			if b.Image.Alt == "" && !b.Image.Decorative {
				return fmt.Errorf("image block %s has no alt text and is not marked decorative", b.ID)
			}
		}
	}
	return nil
}

// SchemaSupported returns true if the document's schema version is no higher
// than this build's CurrentSchema. Documents with a newer schema cannot be
// safely edited because the envelope structure may have changed.
func SchemaSupported(doc *Document) bool {
	return SchemaSupportedInt(doc.Schema)
}

func SchemaSupportedInt(schema int) bool {
	return schema <= CurrentSchema
}

func NewBlockID() string {
	return uuid.New().String()
}

// PetitionBodyToDocument converts plain petition body text into a Document
// with one Rich Text Block. The body is HTML-escaped, split on blank lines into
// paragraph runs, with single newlines collapsed to a space. No title key.
func PetitionBodyToDocument(body string) *Document {
	h := bodyToHTML(body)
	block := Block{
		ID:       NewBlockID(),
		Type:     BlockTypeRichText,
		RichText: &RichTextFields{HTML: h},
	}
	return &Document{
		Schema: 1,
		Blocks: []Block{block},
	}
}

func bodyToHTML(body string) string {
	body = html.EscapeString(body)
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	paragraphs := strings.Split(body, "\n\n")
	var htmlParts []string
	for _, p := range paragraphs {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		lines := strings.Split(p, "\n")
		var lineParts []string
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line != "" {
				lineParts = append(lineParts, line)
			}
		}
		text := strings.Join(lineParts, " ")
		if text != "" {
			htmlParts = append(htmlParts, "<p>"+text+"</p>")
		}
	}
	return strings.Join(htmlParts, "\n")
}

// ArticleBodyToDocument converts article title + HTML body into a Document.
// The title is placed in the envelope. The body is written verbatim (not
// sanitized — the canonicalizer runs on decode) as a single rich_text block.
// A title is always present from the articles table, so the envelope always
// carries it. Block ids are freshly generated per call.
func ArticleBodyToDocument(title, body string) *Document {
	block := Block{
		ID:       NewBlockID(),
		Type:     BlockTypeRichText,
		RichText: &RichTextFields{HTML: body},
	}
	return &Document{
		Schema: 1,
		Title:  &title,
		Blocks: []Block{block},
	}
}

// DocumentTitle extracts the title from a Document envelope, or returns "".
func DocumentTitle(doc *Document) string {
	if doc != nil && doc.Title != nil {
		return *doc.Title
	}
	return ""
}

// PlainText strips HTML tags from s and decodes HTML entities.
func PlainText(s string) string {
	var buf strings.Builder
	inTag := false
	for _, r := range s {
		if r == '<' {
			inTag = true
			continue
		}
		if r == '>' {
			inTag = false
			continue
		}
		if !inTag {
			buf.WriteRune(r)
		}
	}
	return html.UnescapeString(buf.String())
}

// DocumentHTML extracts the rendered HTML from a petition-style document
// (single rich_text block). Returns empty string for empty documents.
func DocumentHTML(doc *Document) string {
	if doc == nil {
		return ""
	}
	for _, b := range doc.Blocks {
		if b.Type == BlockTypeRichText && b.RichText != nil {
			return b.RichText.HTML
		}
	}
	return ""
}

type SlotPath string

type SlotPolicy int

const (
	SlotPolicyMachine SlotPolicy = iota
	SlotPolicyManual
)

type Slot struct {
	Path    SlotPath
	Text    string
	Policy  SlotPolicy
	Markup  bool
	Visible bool
}

type BlockType string

const (
	BlockTypeRichText BlockType = "rich_text"
	BlockTypeHeading  BlockType = "heading"
	BlockTypeImage    BlockType = "image"
	BlockTypeQuote    BlockType = "quote"
)

type RichTextFields struct {
	HTML string `json:"html"`
}

type HeadingFields struct {
	Text  string `json:"text"`
	Level int    `json:"level"`
}

type ImageFields struct {
	Src        string `json:"src"`
	Alt        string `json:"alt"`
	Title      string `json:"title"`
	Caption    string `json:"caption"`
	Decorative bool   `json:"decorative"`
}

type QuoteFields struct {
	Text        string `json:"text"`
	Attribution string `json:"attribution"`
}

type Block struct {
	ID   string    `json:"id"`
	Type BlockType `json:"type"`

	RichText *RichTextFields `json:"-"`
	Heading  *HeadingFields  `json:"-"`
	Image    *ImageFields    `json:"-"`
	Quote    *QuoteFields    `json:"-"`

	Raw   json.RawMessage            `json:"-"`
	Extra map[string]json.RawMessage `json:"-"`
}

var _ json.Marshaler = (*Block)(nil)

func (b Block) MarshalJSON() ([]byte, error) {
	return marshalBlock(b)
}

type TranslationEntry struct {
	SourceHash string `json:"source_hash"`
	Provenance string `json:"provenance"`
}

type TranslationSidecar map[SlotPath]TranslationEntry

type Document struct {
	Schema      int                        `json:"schema"`
	Title       *string                    `json:"title,omitempty"`
	Blocks      []Block                    `json:"blocks"`
	Translation TranslationSidecar         `json:"translation,omitempty"`
	Unknown     map[string]json.RawMessage `json:"-"`
}

var _ json.Marshaler = (*Document)(nil)
var _ json.Unmarshaler = (*Document)(nil)

func (d *Document) MarshalJSON() ([]byte, error) {
	if d == nil {
		return json.Marshal(nil)
	}
	out := make(map[string]json.RawMessage)

	schemaRaw, _ := json.Marshal(d.Schema)
	out["schema"] = schemaRaw

	if d.Title != nil {
		titleRaw, _ := json.Marshal(*d.Title)
		out["title"] = titleRaw
	}

	for i := range d.Blocks {
		if d.Blocks[i].Type == BlockTypeRichText && d.Blocks[i].RichText != nil {
			d.Blocks[i].RichText.HTML = CanonicalizeHTML(d.Blocks[i].RichText.HTML)
		}
	}

	blocksRaw, err := marshalBlocks(d.Blocks)
	if err != nil {
		return nil, fmt.Errorf("marshal blocks: %w", err)
	}
	out["blocks"] = blocksRaw

	if d.Translation != nil {
		transRaw, err := json.Marshal(d.Translation)
		if err != nil {
			return nil, fmt.Errorf("marshal translation: %w", err)
		}
		out["translation"] = transRaw
	}

	for k, v := range d.Unknown {
		if _, exists := out[k]; exists {
			continue
		}
		out[k] = v
	}

	return json.Marshal(out)
}

func (d *Document) UnmarshalJSON(data []byte) error {
	raw := make(map[string]json.RawMessage)
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("unmarshal document: %w", err)
	}

	if schemaRaw, ok := raw["schema"]; ok {
		if err := json.Unmarshal(schemaRaw, &d.Schema); err != nil {
			return fmt.Errorf("unmarshal schema: %w", err)
		}
		delete(raw, "schema")
	}

	if titleRaw, ok := raw["title"]; ok {
		var title string
		if err := json.Unmarshal(titleRaw, &title); err != nil {
			return fmt.Errorf("unmarshal title: %w", err)
		}
		d.Title = &title
		delete(raw, "title")
	}

	if blocksRaw, ok := raw["blocks"]; ok {
		var blockRaws []json.RawMessage
		if err := json.Unmarshal(blocksRaw, &blockRaws); err != nil {
			return fmt.Errorf("unmarshal blocks: %w", err)
		}
		blocks, err := unmarshalBlocks(blockRaws)
		if err != nil {
			return fmt.Errorf("unmarshal blocks: %w", err)
		}
		d.Blocks = blocks
		delete(raw, "blocks")
	}

	for i := range d.Blocks {
		if d.Blocks[i].Type == BlockTypeRichText && d.Blocks[i].RichText != nil {
			d.Blocks[i].RichText.HTML = CanonicalizeHTML(d.Blocks[i].RichText.HTML)
		}
	}

	if transRaw, ok := raw["translation"]; ok {
		var sidecar TranslationSidecar
		if err := json.Unmarshal(transRaw, &sidecar); err != nil {
			return fmt.Errorf("unmarshal translation: %w", err)
		}
		d.Translation = sidecar
		delete(raw, "translation")
	}

	for k, v := range raw {
		if d.Unknown == nil {
			d.Unknown = make(map[string]json.RawMessage)
		}
		d.Unknown[k] = v
	}

	return nil
}

func marshalBlocks(blocks []Block) (json.RawMessage, error) {
	raws := make([]json.RawMessage, len(blocks))
	for i, b := range blocks {
		r, err := marshalBlock(b)
		if err != nil {
			return nil, err
		}
		raws[i] = r
	}
	return json.Marshal(raws)
}

func marshalBlock(b Block) (json.RawMessage, error) {
	// Unknown type with Raw: pass through verbatim
	if b.Raw != nil && !isRegisteredType(b.Type) {
		return b.Raw, nil
	}

	// Reconstruct from typed fields, merging Extra
	raws := make(map[string]json.RawMessage)
	idRaw, _ := json.Marshal(b.ID)
	raws["id"] = idRaw
	typeRaw, _ := json.Marshal(string(b.Type))
	raws["type"] = typeRaw
	fields, err := marshalTypedFields(b)
	if err != nil {
		return nil, err
	}
	for k, v := range fields {
		raws[k] = v
	}
	for k, v := range b.Extra {
		if _, exists := raws[k]; !exists {
			raws[k] = v
		}
	}
	return json.Marshal(raws)
}

func marshalTypedFields(b Block) (map[string]json.RawMessage, error) {
	fields := make(map[string]json.RawMessage)
	switch b.Type {
	case BlockTypeRichText:
		if b.RichText != nil {
			return structToMap(*b.RichText)
		}
	case BlockTypeHeading:
		if b.Heading != nil {
			return structToMap(*b.Heading)
		}
	case BlockTypeImage:
		if b.Image != nil {
			return structToMap(*b.Image)
		}
	case BlockTypeQuote:
		if b.Quote != nil {
			return structToMap(*b.Quote)
		}
	}
	return fields, nil
}

func structToMap(v interface{}) (map[string]json.RawMessage, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func unmarshalBlocks(raws []json.RawMessage) ([]Block, error) {
	seenIDs := make(map[string]bool)
	blocks := make([]Block, len(raws))
	for i, raw := range raws {
		b, err := unmarshalBlock(raw)
		if err != nil {
			return nil, fmt.Errorf("block %d: %w", i, err)
		}
		if seenIDs[b.ID] {
			return nil, fmt.Errorf("duplicate block id: %s", b.ID)
		}
		seenIDs[b.ID] = true
		blocks[i] = b
	}
	return blocks, nil
}

func unmarshalBlock(raw json.RawMessage) (Block, error) {
	var base struct {
		ID   string    `json:"id"`
		Type BlockType `json:"type"`
	}
	if err := json.Unmarshal(raw, &base); err != nil {
		return Block{}, fmt.Errorf("unmarshal block base: %w", err)
	}
	if base.ID == "" {
		return Block{}, fmt.Errorf("block missing id")
	}
	if base.Type == "" {
		return Block{}, fmt.Errorf("block missing type")
	}

	b := Block{ID: base.ID, Type: base.Type}

	allFields := make(map[string]json.RawMessage)
	if err := json.Unmarshal(raw, &allFields); err != nil {
		return Block{}, fmt.Errorf("unmarshal block fields: %w", err)
	}
	delete(allFields, "id")
	delete(allFields, "type")

	if isRegisteredType(base.Type) {
		switch base.Type {
		case BlockTypeRichText:
			var f RichTextFields
			if err := json.Unmarshal(raw, &f); err != nil {
				return Block{}, fmt.Errorf("unmarshal rich_text: %w", err)
			}
			b.RichText = &f
		case BlockTypeHeading:
			var f HeadingFields
			if err := json.Unmarshal(raw, &f); err != nil {
				return Block{}, fmt.Errorf("unmarshal heading: %w", err)
			}
			b.Heading = &f
		case BlockTypeImage:
			var f ImageFields
			if err := json.Unmarshal(raw, &f); err != nil {
				return Block{}, fmt.Errorf("unmarshal image: %w", err)
			}
			b.Image = &f
		case BlockTypeQuote:
			var f QuoteFields
			if err := json.Unmarshal(raw, &f); err != nil {
				return Block{}, fmt.Errorf("unmarshal quote: %w", err)
			}
			b.Quote = &f
		}

		knownFields := knownFieldsForType(base.Type)
		for k, v := range allFields {
			if !knownFields[k] {
				if b.Extra == nil {
					b.Extra = make(map[string]json.RawMessage)
				}
				b.Extra[k] = v
			}
		}
	} else {
		b.Raw = raw
	}

	return b, nil
}

func isRegisteredType(t BlockType) bool {
	_, ok := lookupTypeDef(t)
	return ok
}

// tokenizeHash splits s into lowercase alphanumeric tokens and returns the
// SHA-256 hex digest of their space-joined form. Used for staleness comparison.
func tokenizeHash(s string) string {
	tokens := wordTokens(s)
	digest := sha256.Sum256([]byte(strings.Join(tokens, " ")))
	return fmt.Sprintf("%x", digest)
}

var wordSplitRE = regexp.MustCompile(`[^a-z0-9]+`)

func wordTokens(s string) []string {
	s = strings.ToLower(s)
	parts := wordSplitRE.Split(s, -1)
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ExtractSlotText extracts the text content for a given slot path from a
// Document. Slot paths follow the convention "<blockID>.<field>" e.g.
// "<block-a>.html", "<block-b>.text", "$.title" for the envelope title.
// Returns "" if the path cannot be resolved.
func ExtractSlotText(doc *Document, path SlotPath) string {
	if doc == nil {
		return ""
	}
	s := string(path)
	if s == "$.title" {
		if doc.Title != nil {
			return *doc.Title
		}
		return ""
	}
	if !strings.HasPrefix(s, "<") {
		return ""
	}
	closeBracket := strings.Index(s, ">")
	if closeBracket < 0 {
		return ""
	}
	blockID := s[1:closeBracket]
	remainder := s[closeBracket+1:]
	if !strings.HasPrefix(remainder, ".") {
		return ""
	}
	fieldName := remainder[1:]
	for i := range doc.Blocks {
		if doc.Blocks[i].ID == blockID {
			textPtr := resolveFieldText(&doc.Blocks[i], fieldName)
			if textPtr != nil {
				return *textPtr
			}
			return ""
		}
	}
	return ""
}

// SourceHashForSlot computes the tokenize-hash of the text in the given slot
// of doc. Returns "" if the slot cannot be resolved.
func SourceHashForSlot(doc *Document, path SlotPath) string {
	text := ExtractSlotText(doc, path)
	if text == "" {
		return ""
	}
	return tokenizeHash(text)
}
