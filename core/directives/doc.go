// Package directives parses directives: signature-marked lines that people
// and agents put in conversations and documents to give parsers and agents
// structure and intent for processing, enrichment and classification.
//
// A directive is a line whose trimmed text starts with "::" and a lowercase
// command name, outside fenced code, indented code and blockquotes:
//
//	::topic Rust lifetimes
//	... discussion ...
//	::draft #blog This would make a good blog post
//
// Nothing else in the text is parsed. A line starting with `\::` is literal
// text.
//
// Structure directives (topic, context_start/context_end, zoom/zoom_out)
// split the input into nested [Segment] values; config directives set
// cascading settings on the enclosing segment; action directives (note,
// todo, draft, ...) say what to do and get a resolved scope: the text from
// the start of the innermost open segment up to the action, or, outside any
// segment, the text since the previous action or segment boundary. The
// parser records the scope span; it does not interpret words such as "this".
// That is the reading agent's job (see docs/reading-guide.md).
//
// Every candidate line gets a confidence in [0,1] with reasons. Lines at or
// above [Options.Accept] are accepted, lines at or above [Options.Review]
// are kept with status review, and the rest are reported as diagnostics
// only. [Parse] never fails and never panics: malformed input becomes
// warnings.
//
// Commands come from a [Registry]; [DefaultRegistry] ships the standard set
// and [Merge] layers overrides on it. Registries load from JSON
// ([ParseRegistryJSON]) or a YAML subset ([ParseRegistryYAML]).
//
// The JSON form of [Result] and [Registry] is the directives/1 contract,
// also published as JSON Schema in the core/contracts module (package
// directive). The package depends only on the standard library.
package directives
