package blocks

type FieldDef struct {
	Name       string
	SlotPolicy SlotPolicy
	Markup     bool
	Structural bool
	Visible    bool
}

type TypeDef struct {
	Type   BlockType
	Fields []FieldDef
}

var registry = []TypeDef{
	{
		Type: BlockTypeRichText,
		Fields: []FieldDef{
			{Name: "html", SlotPolicy: SlotPolicyMachine, Markup: true, Visible: true},
		},
	},
	{
		Type: BlockTypeHeading,
		Fields: []FieldDef{
			{Name: "text", SlotPolicy: SlotPolicyMachine, Visible: true},
			{Name: "level", Structural: true},
		},
	},
	{
		Type: BlockTypeImage,
		Fields: []FieldDef{
			{Name: "src", SlotPolicy: SlotPolicyManual},
			{Name: "alt", SlotPolicy: SlotPolicyMachine},
			{Name: "title", SlotPolicy: SlotPolicyMachine},
			{Name: "caption", SlotPolicy: SlotPolicyMachine, Visible: true},
			{Name: "decorative", Structural: true},
		},
	},
	{
		Type: BlockTypeQuote,
		Fields: []FieldDef{
			{Name: "text", SlotPolicy: SlotPolicyMachine, Visible: true},
			{Name: "attribution", SlotPolicy: SlotPolicyMachine, Visible: true},
		},
	},
}

var registryIndex map[BlockType]TypeDef

func init() {
	registryIndex = make(map[BlockType]TypeDef, len(registry))
	for _, td := range registry {
		registryIndex[td.Type] = td
	}
}

func lookupTypeDef(t BlockType) (TypeDef, bool) {
	td, ok := registryIndex[t]
	return td, ok
}

func knownFieldsForType(t BlockType) map[string]bool {
	td, ok := lookupTypeDef(t)
	if !ok {
		return nil
	}
	fields := make(map[string]bool)
	for _, f := range td.Fields {
		fields[f.Name] = true
	}
	return fields
}

const (
	envelopeTitleField = "title"

	// CurrentSchema is the schema version this build understands.
	// Raisable on a schema change; old documents with lower schema still
	// open, documents with higher schema are refused for writes.
	CurrentSchema = 1
)
