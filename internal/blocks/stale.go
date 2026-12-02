package blocks

import "sort"

// StaleSlots returns the Slot Paths among translated's translation record
// entries that are Stale against source, per ADR-0040. An entry is stale
// when its Slot Path is absent from Extract(source), or SourceHash of the
// source slot's text and markup differs from the stored hash. Every entry
// is checked regardless of Provenance.
//
// Order is source reading order first, then paths absent from the source,
// sorted. A nil or empty record yields nil.
func StaleSlots(translated, source *Document) []SlotPath {
	if translated == nil || len(translated.Translation) == 0 {
		return nil
	}

	sourceOrder := make(map[SlotPath]int)
	sourceSlots := make(map[SlotPath]Slot)
	for i, s := range Extract(source) {
		sourceOrder[s.Path] = i
		sourceSlots[s.Path] = s
	}

	var present, absent []SlotPath
	for path, entry := range translated.Translation {
		srcSlot, ok := sourceSlots[path]
		if !ok {
			absent = append(absent, path)
			continue
		}
		if SourceHash(srcSlot.Text, srcSlot.Markup) != entry.SourceHash {
			present = append(present, path)
		}
	}

	sort.Slice(present, func(i, j int) bool {
		return sourceOrder[present[i]] < sourceOrder[present[j]]
	})
	sort.Slice(absent, func(i, j int) bool {
		return absent[i] < absent[j]
	})

	return append(present, absent...)
}
