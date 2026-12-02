package blocks

type walkerStep struct {
	path      SlotPath
	text      *string
	block     *Block
	fieldName string
	policy    SlotPolicy
	markup    bool
	visible   bool
}

type walker struct {
	steps []walkerStep
}

func newWalker(doc *Document) *walker {
	w := &walker{}
	if doc.Title != nil {
		w.steps = append(w.steps, walkerStep{
			path:      "$.title",
			text:      doc.Title,
			fieldName: envelopeTitleField,
			policy:    SlotPolicyMachine,
		})
	}
	for i := range doc.Blocks {
		b := &doc.Blocks[i]
		td, ok := lookupTypeDef(b.Type)
		if !ok {
			continue
		}
		for _, f := range td.Fields {
			if f.Structural {
				continue
			}
			resolvedPath := blockSlotPath(b.ID, f.Name)
			text := resolveFieldText(b, f.Name)
			w.steps = append(w.steps, walkerStep{
				path:      resolvedPath,
				text:      text,
				block:     b,
				fieldName: f.Name,
				policy:    f.SlotPolicy,
				markup:    f.Markup,
				visible:   f.Visible,
			})
		}
	}
	return w
}

func blockSlotPath(blockID, fieldName string) SlotPath {
	return SlotPath("<" + blockID + ">." + fieldName)
}

func resolveFieldText(b *Block, fieldName string) *string {
	switch b.Type {
	case BlockTypeRichText:
		if b.RichText != nil && fieldName == "html" {
			return &b.RichText.HTML
		}
	case BlockTypeHeading:
		if b.Heading != nil && fieldName == "text" {
			return &b.Heading.Text
		}
	case BlockTypeImage:
		if b.Image != nil {
			switch fieldName {
			case "src":
				return &b.Image.Src
			case "alt":
				return &b.Image.Alt
			case "title":
				return &b.Image.Title
			case "caption":
				return &b.Image.Caption
			}
		}
	case BlockTypeQuote:
		if b.Quote != nil {
			switch fieldName {
			case "text":
				return &b.Quote.Text
			case "attribution":
				return &b.Quote.Attribution
			}
		}
	}
	return nil
}

func Extract(doc *Document) []Slot {
	w := newWalker(doc)
	slots := make([]Slot, len(w.steps))
	for i, s := range w.steps {
		text := ""
		if s.text != nil {
			text = *s.text
		}
		slots[i] = Slot{
			Path:    s.path,
			Text:    text,
			Policy:  s.policy,
			Markup:  s.markup,
			Visible: s.visible,
		}
	}
	return slots
}

func Fill(doc *Document, slots []Slot) (unplaced []SlotPath) {
	slotMap := make(map[SlotPath]string)
	for _, s := range slots {
		slotMap[s.Path] = s.Text
	}

	w := newWalker(doc)
	for _, s := range w.steps {
		if text, ok := slotMap[s.path]; ok {
			if s.text != nil {
				*s.text = text
			}
			delete(slotMap, s.path)
		}
	}

	for path := range slotMap {
		unplaced = append(unplaced, path)
	}
	return unplaced
}
