package blocks

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestExtractSlotOrder(t *testing.T) {
	doc := fullDocument()

	want := []SlotPath{
		"$.title",
		"<block-a>.html",
		"<block-b>.text",
		"<block-c>.src",
		"<block-c>.alt",
		"<block-c>.title",
		"<block-c>.caption",
		"<block-d>.text",
		"<block-d>.attribution",
	}

	got := Extract(doc)
	if len(got) != len(want) {
		t.Fatalf("Extract returned %d slots, want %d", len(got), len(want))
	}
	for i, s := range got {
		if s.Path != want[i] {
			t.Errorf("slot %d: path = %q, want %q", i, s.Path, want[i])
		}
	}
}

func TestExtractSlotPolicies(t *testing.T) {
	doc := fullDocument()
	got := Extract(doc)

	checks := []struct {
		idx    int
		policy SlotPolicy
		markup bool
	}{
		{idx: 0, policy: SlotPolicyMachine, markup: false},
		{idx: 1, policy: SlotPolicyMachine, markup: true},
		{idx: 3, policy: SlotPolicyManual, markup: false},
	}

	for _, c := range checks {
		if got[c.idx].Policy != c.policy {
			t.Errorf("slot %d (%q): policy = %v, want %v", c.idx, got[c.idx].Path, got[c.idx].Policy, c.policy)
		}
		if got[c.idx].Markup != c.markup {
			t.Errorf("slot %d (%q): markup = %v, want %v", c.idx, got[c.idx].Path, got[c.idx].Markup, c.markup)
		}
	}
}

func TestExtractSlotOrderPerBlockType(t *testing.T) {
	tests := []struct {
		name     string
		doc      *Document
		want     []SlotPath
		wantText []string
	}{
		{
			name: "rich_text only",
			doc: &Document{
				Blocks: []Block{
					{ID: "b1", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>hello</p>"}},
				},
			},
			want: []SlotPath{"<b1>.html"},
		},
		{
			name: "heading only - text slot emitted, level structural",
			doc: &Document{
				Blocks: []Block{
					{ID: "b1", Type: BlockTypeHeading, Heading: &HeadingFields{Text: "Title", Level: 2}},
				},
			},
			want: []SlotPath{"<b1>.text"},
		},
		{
			name: "image only - src, alt, title, caption emitted, decorative structural",
			doc: &Document{
				Blocks: []Block{
					{ID: "b1", Type: BlockTypeImage, Image: &ImageFields{Src: "/img.jpg", Alt: "a", Title: "t", Caption: "c"}},
				},
			},
			want: []SlotPath{"<b1>.src", "<b1>.alt", "<b1>.title", "<b1>.caption"},
		},
		{
			name: "quote only - text and attribution",
			doc: &Document{
				Blocks: []Block{
					{ID: "b1", Type: BlockTypeQuote, Quote: &QuoteFields{Text: "Q", Attribution: "A"}},
				},
			},
			want: []SlotPath{"<b1>.text", "<b1>.attribution"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Extract(tc.doc)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d slots, want %d", len(got), len(tc.want))
			}
			for i, s := range got {
				if s.Path != tc.want[i] {
					t.Errorf("slot %d: path = %q, want %q", i, s.Path, tc.want[i])
				}
				if tc.wantText != nil && i < len(tc.wantText) && s.Text != tc.wantText[i] {
					t.Errorf("slot %d: text = %q, want %q", i, s.Text, tc.wantText[i])
				}
			}
		})
	}
}

func TestExtract_UnknownBlockType(t *testing.T) {
	doc := &Document{
		Blocks: []Block{
			{ID: "block-a", Type: "unknown_type", Raw: json.RawMessage(`{"id":"block-a","type":"unknown_type","foo":"bar"}`)},
		},
	}

	slots := Extract(doc)
	if len(slots) != 0 {
		t.Errorf("Extract from unknown block type returned %d slots, want 0", len(slots))
	}
}

func TestExtract_NilTitle(t *testing.T) {
	doc := &Document{
		Blocks: []Block{
			{ID: "block-a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>hello</p>"}},
		},
	}

	slots := Extract(doc)
	if len(slots) != 1 {
		t.Fatalf("Extract returned %d slots, want 1", len(slots))
	}
	if slots[0].Path != "<block-a>.html" {
		t.Errorf("slot path = %q, want %q", slots[0].Path, "<block-a>.html")
	}
}

func TestExtract_EmptyTitle(t *testing.T) {
	title := ""
	doc := &Document{
		Title:  &title,
		Blocks: []Block{},
	}

	slots := Extract(doc)
	if len(slots) != 1 {
		t.Fatalf("Extract returned %d slots, want 1", len(slots))
	}
	if slots[0].Path != "$.title" {
		t.Errorf("slot path = %q, want %q", slots[0].Path, "$.title")
	}
	if slots[0].Text != "" {
		t.Errorf("slot text = %q, want empty", slots[0].Text)
	}
}

func TestFill_RoundTrip(t *testing.T) {
	doc := fullDocument()
	slots := Extract(doc)
	unplaced := Fill(doc, slots)

	if len(unplaced) != 0 {
		t.Errorf("Fill returned unplaced paths: %v", unplaced)
	}

	got := Extract(doc)
	if len(got) != len(slots) {
		t.Fatalf("after Fill, Extract returned %d slots, want %d", len(got), len(slots))
	}
	for i, s := range got {
		if s.Text != slots[i].Text {
			t.Errorf("slot %d: text = %q, want %q", i, s.Text, slots[i].Text)
		}
	}
}

func TestFill_MarkerSubstitute(t *testing.T) {
	doc := fullDocument()
	originalSlots := Extract(doc)

	markers := make([]Slot, len(originalSlots))
	for i, s := range originalSlots {
		markers[i] = Slot{Path: s.Path, Text: string("MARKER_" + s.Path), Policy: s.Policy, Markup: s.Markup}
	}

	unplaced := Fill(doc, markers)
	if len(unplaced) != 0 {
		t.Errorf("Fill returned unplaced paths: %v", unplaced)
	}

	reExtract := Extract(doc)
	if len(reExtract) != len(markers) {
		t.Fatalf("re-Extract returned %d slots, want %d", len(reExtract), len(markers))
	}
	for i, s := range reExtract {
		if s.Path != markers[i].Path {
			t.Errorf("slot %d: path = %q, want %q", i, s.Path, markers[i].Path)
		}
		if s.Policy != markers[i].Policy {
			t.Errorf("slot %d: policy = %v, want %v", i, s.Policy, markers[i].Policy)
		}
		if s.Markup != markers[i].Markup {
			t.Errorf("slot %d: markup = %v, want %v", i, s.Markup, markers[i].Markup)
		}
		if s.Text != markers[i].Text {
			t.Errorf("slot %d: text = %q, want %q", i, s.Text, markers[i].Text)
		}
	}
}

func TestFill_UnknownPath(t *testing.T) {
	doc := fullDocument()
	unplaced := Fill(doc, []Slot{
		{Path: "$.title", Text: "new title"},
		{Path: "<nonexistent>.text", Text: "orphan"},
	})

	if len(unplaced) != 1 {
		t.Fatalf("Fill returned %d unplaced paths, want 1", len(unplaced))
	}
	if unplaced[0] != "<nonexistent>.text" {
		t.Errorf("unplaced path = %q, want %q", unplaced[0], "<nonexistent>.text")
	}

	slots := Extract(doc)
	if slots[0].Text != "new title" {
		t.Errorf("title text = %q, want 'new title'", slots[0].Text)
	}
}

func TestFill_DuplicateInputPath(t *testing.T) {
	doc := fullDocument()
	slots := Extract(doc)
	if slots[0].Path != "$.title" {
		t.Fatalf("first slot path = %q, want $.title", slots[0].Path)
	}

	unplaced := Fill(doc, []Slot{
		{Path: "$.title", Text: "first"},
		{Path: "$.title", Text: "last-wins"},
	})
	if len(unplaced) != 0 {
		t.Errorf("Fill returned unplaced paths: %v", unplaced)
	}

	reSlots := Extract(doc)
	if reSlots[0].Text != "last-wins" {
		t.Errorf("title text = %q, want 'last-wins'", reSlots[0].Text)
	}
}

func TestFill_SlotAbsentFromInput(t *testing.T) {
	doc := fullDocument()
	original := Extract(doc)
	titleText := original[0].Text

	unplaced := Fill(doc, []Slot{})
	if len(unplaced) != 0 {
		t.Errorf("Fill with empty input returned unplaced paths: %v", unplaced)
	}

	after := Extract(doc)
	if after[0].Text != titleText {
		t.Errorf("title changed from %q to %q", titleText, after[0].Text)
	}
}

func TestFill_PolicyIgnored(t *testing.T) {
	doc := fullDocument()
	doc.Title = strPtr("original")

	unplaced := Fill(doc, []Slot{
		{Path: "$.title", Text: "new", Policy: SlotPolicyManual, Markup: true},
	})
	if len(unplaced) != 0 {
		t.Errorf("Fill returned unplaced paths: %v", unplaced)
	}

	if *doc.Title != "new" {
		t.Errorf("title = %q, want 'new'", *doc.Title)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	doc := fullDocument()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var decoded Document
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	reData, err := json.Marshal(&decoded)
	if err != nil {
		t.Fatalf("re-Marshal: %v", err)
	}

	var parsed1, parsed2 map[string]json.RawMessage
	if err := json.Unmarshal(data, &parsed1); err != nil {
		t.Fatalf("Unmarshal original: %v", err)
	}
	if err := json.Unmarshal(reData, &parsed2); err != nil {
		t.Fatalf("Unmarshal round: %v", err)
	}

	for k, v := range parsed1 {
		v2, ok := parsed2[k]
		if !ok {
			t.Errorf("key %q missing from round-tripped document", k)
			continue
		}
		if len(v) != len(v2) {
			t.Errorf("key %q: length %d vs %d", k, len(v), len(v2))
		}
	}
	for k := range parsed2 {
		if _, ok := parsed1[k]; !ok {
			t.Errorf("key %q appeared in round-tripped but not original", k)
		}
	}
}

func TestJSONRoundTrip_UnknownTopLevelKey(t *testing.T) {
	doc := fullDocument()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	raw := make(map[string]json.RawMessage)
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	raw["unknown_key"] = json.RawMessage(`"some_value"`)

	modified, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("Marshal modified: %v", err)
	}

	var decoded Document
	if err := json.Unmarshal(modified, &decoded); err != nil {
		t.Fatalf("Unmarshal with unknown key: %v", err)
	}

	if decoded.Unknown == nil {
		t.Fatal("Unknown map is nil after round-trip")
	}
	val, ok := decoded.Unknown["unknown_key"]
	if !ok {
		t.Fatal("unknown_key missing from Unknown map")
	}
	var s string
	if err := json.Unmarshal(val, &s); err != nil {
		t.Fatalf("Unmarshal unknown_key value: %v", err)
	}
	if s != "some_value" {
		t.Errorf("unknown_key = %q, want 'some_value'", s)
	}

	reData, err := json.Marshal(&decoded)
	if err != nil {
		t.Fatalf("re-Marshal: %v", err)
	}

	var reRaw map[string]json.RawMessage
	if err := json.Unmarshal(reData, &reRaw); err != nil {
		t.Fatalf("Unmarshal re-marshaled: %v", err)
	}
	uk, ok := reRaw["unknown_key"]
	if !ok {
		t.Fatal("unknown_key missing from re-marshaled JSON")
	}
	var s2 string
	if err := json.Unmarshal(uk, &s2); err != nil {
		t.Fatalf("Unmarshal unknown_key value: %v", err)
	}
	if s2 != "some_value" {
		t.Errorf("unknown_key = %q, want 'some_value'", s2)
	}
}

func TestJSONRoundTrip_UnknownBlockType(t *testing.T) {
	original := `{"schema":1,"blocks":[{"id":"block-a","type":"unknown_type","foo":"bar","nested":{"a":1}}]}`

	var doc Document
	if err := json.Unmarshal([]byte(original), &doc); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if len(doc.Blocks) != 1 {
		t.Fatalf("got %d blocks, want 1", len(doc.Blocks))
	}
	if doc.Blocks[0].Type != "unknown_type" {
		t.Errorf("type = %q, want 'unknown_type'", doc.Blocks[0].Type)
	}
	if doc.Blocks[0].Raw == nil {
		t.Fatal("Raw is nil for unknown block type")
	}

	blockOut, err := json.Marshal(doc.Blocks[0])
	if err != nil {
		t.Fatalf("Marshal block: %v", err)
	}

	if string(blockOut) != `{"id":"block-a","type":"unknown_type","foo":"bar","nested":{"a":1}}` {
		t.Errorf("block bytes differ:\nwant: %s\ngot:  %s", `{"id":"block-a","type":"unknown_type","foo":"bar","nested":{"a":1}}`, string(blockOut))
	}
}

func TestJSONRoundTrip_UnknownBlockType_ExtraFieldsOnRegistered(t *testing.T) {
	raw := `{"schema":1,"blocks":[{"id":"b1","type":"rich_text","html":"<p>hello</p>","custom_field":"value"}]}`
	var doc Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if doc.Blocks[0].Extra == nil {
		t.Fatal("Extra map is nil for registered block with extra field")
	}
	customRaw, ok := doc.Blocks[0].Extra["custom_field"]
	if !ok {
		t.Fatal("custom_field missing from Extra map")
	}
	var val string
	if err := json.Unmarshal(customRaw, &val); err != nil {
		t.Fatalf("Unmarshal custom_field: %v", err)
	}
	if val != "value" {
		t.Errorf("custom_field = %q, want 'value'", val)
	}

	out, err := json.Marshal(&doc)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var outDoc Document
	if err := json.Unmarshal(out, &outDoc); err != nil {
		t.Fatalf("Unmarshal out: %v", err)
	}
	if outDoc.Blocks[0].Extra == nil {
		t.Fatal("Extra map nil after round-trip")
	}
	customRaw2, ok := outDoc.Blocks[0].Extra["custom_field"]
	if !ok {
		t.Fatal("custom_field missing from Extra map after round-trip")
	}
	var val2 string
	if err := json.Unmarshal(customRaw2, &val2); err != nil {
		t.Fatalf("Unmarshal custom_field: %v", err)
	}
	if val2 != "value" {
		t.Errorf("custom_field = %q, want 'value' after round-trip", val2)
	}
}

func TestJSONRoundTrip_SchemaPreserved(t *testing.T) {
	raw := `{"schema":42,"blocks":[]}`
	var doc Document
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if doc.Schema != 42 {
		t.Errorf("schema = %d, want 42", doc.Schema)
	}

	out, err := json.Marshal(&doc)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var re map[string]json.RawMessage
	if err := json.Unmarshal(out, &re); err != nil {
		t.Fatalf("Unmarshal out: %v", err)
	}
	var schema int
	if err := json.Unmarshal(re["schema"], &schema); err != nil {
		t.Fatalf("Unmarshal schema: %v", err)
	}
	if schema != 42 {
		t.Errorf("schema = %d, want 42", schema)
	}
}

func TestJSON_BlocksAlwaysEmitted(t *testing.T) {
	doc := &Document{
		Schema: 1,
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var parsed map[string]json.RawMessage
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	_, ok := parsed["blocks"]
	if !ok {
		t.Error("blocks key missing from marshaled JSON")
	}
}

func TestJSON_TitleDistinction(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		doc := &Document{}
		data, err := json.Marshal(doc)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var parsed map[string]json.RawMessage
		if err := json.Unmarshal(data, &parsed); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		if _, ok := parsed["title"]; ok {
			t.Error("title key present for absent title")
		}
	})

	t.Run("present-and-empty", func(t *testing.T) {
		empty := ""
		doc := &Document{Title: &empty}
		data, err := json.Marshal(doc)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var parsed map[string]json.RawMessage
		if err := json.Unmarshal(data, &parsed); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		titleRaw, ok := parsed["title"]
		if !ok {
			t.Fatal("title key missing for empty title")
		}
		var title string
		if err := json.Unmarshal(titleRaw, &title); err != nil {
			t.Fatalf("Unmarshal title: %v", err)
		}
		if title != "" {
			t.Errorf("title = %q, want empty", title)
		}
	})

	t.Run("non-empty", func(t *testing.T) {
		title := "Hello"
		doc := &Document{Title: &title}
		data, err := json.Marshal(doc)
		if err != nil {
			t.Fatalf("Marshal: %v", err)
		}
		var parsed map[string]json.RawMessage
		if err := json.Unmarshal(data, &parsed); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		titleRaw, ok := parsed["title"]
		if !ok {
			t.Fatal("title key missing")
		}
		var got string
		if err := json.Unmarshal(titleRaw, &got); err != nil {
			t.Fatalf("Unmarshal title: %v", err)
		}
		if got != "Hello" {
			t.Errorf("title = %q, want 'Hello'", got)
		}
	})
}

func TestJSON_DuplicateBlockIDs(t *testing.T) {
	raw := `{"schema":1,"blocks":[{"id":"same","type":"rich_text","html":"first"},{"id":"same","type":"rich_text","html":"second"}]}`
	var doc Document
	err := json.Unmarshal([]byte(raw), &doc)
	if err == nil {
		t.Fatal("expected error for duplicate block ids, got nil")
	}
}

func TestJSON_PetitionVersion(t *testing.T) {
	doc := &Document{
		Blocks: []Block{
			{ID: "block-a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>The petition body.</p>"}},
		},
	}

	_, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	slots := Extract(doc)
	if len(slots) != 1 {
		t.Fatalf("Extract returned %d slots, want 1", len(slots))
	}
	if slots[0].Text != "<p>The petition body.</p>" {
		t.Errorf("text = %q, want %q", slots[0].Text, "<p>The petition body.</p>")
	}
}

func TestJSON_TranslationSidecar(t *testing.T) {
	sidecar := TranslationSidecar{
		"$.title": TranslationEntry{SourceHash: "abc", Provenance: "machine"},
	}
	title := "Hello"
	doc := &Document{
		Title:       &title,
		Translation: sidecar,
	}

	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	var decoded Document
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	if decoded.Translation == nil {
		t.Fatal("Translation is nil after round-trip")
	}
	entry, ok := decoded.Translation["$.title"]
	if !ok {
		t.Fatal("$.title missing from Translation after round-trip")
	}
	if entry.SourceHash != "abc" {
		t.Errorf("SourceHash = %q, want 'abc'", entry.SourceHash)
	}
	if entry.Provenance != "machine" {
		t.Errorf("Provenance = %q, want 'machine'", entry.Provenance)
	}
}

func TestFill_UnknownBlockType_PassThrough(t *testing.T) {
	rawDoc := `{"schema":1,"blocks":[{"id":"block-a","type":"unknown_type","foo":"bar"}]}`
	var doc Document
	if err := json.Unmarshal([]byte(rawDoc), &doc); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	unplaced := Fill(&doc, []Slot{{Path: "<block-a>.text", Text: "should be unplaced"}})
	if len(unplaced) != 1 {
		t.Fatalf("Fill returned %d unplaced paths, want 1", len(unplaced))
	}
	if unplaced[0] != "<block-a>.text" {
		t.Errorf("unplaced path = %q, want %q", unplaced[0], "<block-a>.text")
	}

	if doc.Blocks[0].Raw == nil {
		t.Fatal("unknown block Raw is nil after Fill")
	}
	if string(doc.Blocks[0].Raw) != `{"id":"block-a","type":"unknown_type","foo":"bar"}` {
		t.Errorf("block bytes changed after Fill:\nwant: %s\ngot:  %s", `{"id":"block-a","type":"unknown_type","foo":"bar"}`, string(doc.Blocks[0].Raw))
	}
}

func TestSchemaSupported_Current(t *testing.T) {
	if !SchemaSupportedInt(1) {
		t.Error("Schema 1 should be supported")
	}
	doc := &Document{Schema: 1}
	if !SchemaSupported(doc) {
		t.Error("Schema 1 document should be supported")
	}
}

func TestSchemaSupported_Zero(t *testing.T) {
	if !SchemaSupportedInt(0) {
		t.Error("Schema 0 should be supported (old default)")
	}
}

func TestSchemaSupported_Older(t *testing.T) {
	doc := &Document{Schema: 0}
	if !SchemaSupported(doc) {
		t.Error("Schema 0 document should be supported")
	}
}

func TestSchemaSupported_Newer(t *testing.T) {
	if SchemaSupportedInt(2) {
		t.Error("Schema 2 should NOT be supported")
	}
	if SchemaSupportedInt(99) {
		t.Error("Schema 99 should NOT be supported")
	}
	doc := &Document{Schema: 2}
	if SchemaSupported(doc) {
		t.Error("Schema 2 document should NOT be supported")
	}
}

func strPtr(s string) *string { return &s }

func fullDocument() *Document {
	return &Document{
		Title: strPtr("Test Article"),
		Blocks: []Block{
			{ID: "block-a", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>First paragraph.</p>"}},
			{ID: "block-b", Type: BlockTypeHeading, Heading: &HeadingFields{Text: "Section", Level: 2}},
			{ID: "block-c", Type: BlockTypeImage, Image: &ImageFields{Src: "/img.jpg", Alt: "alt", Title: "img title", Caption: "caption", Decorative: false}},
			{ID: "block-d", Type: BlockTypeQuote, Quote: &QuoteFields{Text: "Quote text", Attribution: "Author"}},
		},
	}
}

func TestValidatePublish_nilDocument(t *testing.T) {
	if err := ValidatePublish(nil); err != nil {
		t.Errorf("ValidatePublish(nil) = %v, want nil", err)
	}
}

func TestValidatePublish_noImageBlocks(t *testing.T) {
	doc := &Document{
		Blocks: []Block{
			{ID: "b1", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>text</p>"}},
			{ID: "b2", Type: BlockTypeHeading, Heading: &HeadingFields{Text: "H", Level: 2}},
		},
	}
	if err := ValidatePublish(doc); err != nil {
		t.Errorf("ValidatePublish(no images) = %v, want nil", err)
	}
}

func TestValidatePublish_imageWithAlt(t *testing.T) {
	doc := &Document{
		Blocks: []Block{
			{ID: "b1", Type: BlockTypeImage, Image: &ImageFields{Src: "/img.jpg", Alt: "description", Decorative: false}},
		},
	}
	if err := ValidatePublish(doc); err != nil {
		t.Errorf("ValidatePublish(with alt) = %v, want nil", err)
	}
}

func TestValidatePublish_imageDecorative(t *testing.T) {
	doc := &Document{
		Blocks: []Block{
			{ID: "b1", Type: BlockTypeImage, Image: &ImageFields{Src: "/img.jpg", Alt: "", Decorative: true}},
		},
	}
	if err := ValidatePublish(doc); err != nil {
		t.Errorf("ValidatePublish(decorative) = %v, want nil", err)
	}
}

func TestValidatePublish_imageNoAltNotDecorative(t *testing.T) {
	doc := &Document{
		Blocks: []Block{
			{ID: "img1", Type: BlockTypeImage, Image: &ImageFields{Src: "/img.jpg", Alt: "", Decorative: false}},
		},
	}
	err := ValidatePublish(doc)
	if err == nil {
		t.Fatal("ValidatePublish(no alt, not decorative) = nil, want error")
	}
	if !strings.Contains(err.Error(), "img1") {
		t.Errorf("error should name block ID, got: %v", err)
	}
}

func TestValidatePublish_mixedBlocksOnlyBadImageFails(t *testing.T) {
	doc := &Document{
		Blocks: []Block{
			{ID: "b1", Type: BlockTypeRichText, RichText: &RichTextFields{HTML: "<p>ok</p>"}},
			{ID: "img1", Type: BlockTypeImage, Image: &ImageFields{Src: "/img.jpg", Alt: "", Decorative: false}},
			{ID: "b2", Type: BlockTypeHeading, Heading: &HeadingFields{Text: "ok", Level: 2}},
		},
	}
	err := ValidatePublish(doc)
	if err == nil {
		t.Fatal("ValidatePublish(mixed with bad image) = nil, want error")
	}
	if !strings.Contains(err.Error(), "img1") {
		t.Errorf("error should name block ID img1, got: %v", err)
	}
}
