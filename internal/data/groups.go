package data

// PublicReadPorts is held by read-api. Reviews and Snapshots (published
// counts) join the group in M2.
type PublicReadPorts struct {
	BillText   BillText
	PublicDocs PublicDocs
	// Comparisons may be nil where an adapter stores none; readers then
	// answer not found.
	Comparisons ComparisonReader
	// Citations and Law may be nil likewise.
	Citations CitationReader
	Law       LawReader
	// Feed and Exports may be nil likewise.
	Feed    FeedReader
	Exports ExportReader
	// Generated may be nil likewise: summaries answer not found.
	Generated GeneratedReader
	// Reviews and Snapshots may be nil likewise: threads, suggestions, and
	// counts answer not found.
	Reviews   ReviewReader
	Snapshots Snapshots
}

// PlatformPorts are held by ingest, generation, exports, and admin-api;
// never by read-api or write-api.
type PlatformPorts struct {
	PublicReadPorts

	PlatformDocs    PlatformDocs
	Moderation      Moderation
	Publisher       Publisher
	ComparisonStore ComparisonWriter
	CitationStore   CitationWriter
	LawStore        LawWriter
	FeedStore       FeedWriter
	ExportStore     ExportWriter
	GeneratedStore  GeneratedWriter
}

// GenerationPorts are held by the summarize job and nothing else. Generation
// reads official text, its citations and comparisons, and the generated
// outputs, and writes generated outputs and the generation log. It has no
// review or snapshot port, so no review item can reach a prompt (M2-13).
type GenerationPorts struct {
	BillText    BillText
	Comparisons ComparisonReader
	Citations   CitationReader
	Law         LawReader
	Generated   GeneratedReader

	PlatformDocs   PlatformDocs
	GeneratedStore GeneratedWriter
}

// Generation narrows the platform group to what generation uses.
func (p PlatformPorts) Generation() GenerationPorts {
	return GenerationPorts{
		BillText: p.BillText, Comparisons: p.Comparisons, Citations: p.Citations, Law: p.Law,
		Generated: p.Generated, PlatformDocs: p.PlatformDocs, GeneratedStore: p.GeneratedStore,
	}
}
