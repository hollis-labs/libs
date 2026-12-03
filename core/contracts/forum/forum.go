// Package forum holds three kinds: forum and thread at version 1, post at
// version 2. A forum has threads and a thread has posts, both through a "has"
// edge; a thread reads its forum through the inverse "forum", and a post
// reads its thread through the inverse "thread". A post may reply to another
// post through its "reply_to" edge, read from the parent as "replies".
//
// Schemas are embedded as schemas/forum-1.json, schemas/thread-1.json and
// schemas/post-1.json.
//
//   - forum: mutable, kept, filtered by slug, searched by name and
//     description. Its has edge to threads is unordered: threads are listed
//     by activity or by their pinned flag, not by a hand-kept position.
//   - thread: mutable, kept, filtered by status and pinned, searched by
//     title. Its has edge to posts is ordered: posts are read in position
//     order.
//   - post: revisioned, kept, searched by body, its body embedded for
//     vector search. The author is the object's meta.created_by. Version 2
//     differs from version 1 only in that index.embed; both share the data
//     schema and lifecycle, so a post moves between them freely.
//
// A thread belongs to one forum and a post to one thread by convention. An
// edge spec bounds the edges a source has, not those a target has, so the
// store does not refuse a second parent; producers link each child once.
package forum

import (
	_ "embed"
	"slices"

	"github.com/hollis-labs/libs/core/contracts/objects"
)

// Kind names and versions.
const (
	ForumName     = "forum"
	ForumVersion  = 1
	ThreadName    = "thread"
	ThreadVersion = 1
	PostName      = "post"
	// PostVersion is the current post version: version 1 with the body
	// marked for embedding (index.embed). The data schema is the same.
	PostVersion = 2
	// PostVersionV1 is the first post version, still registered for the
	// posts written with it.
	PostVersionV1 = 1
)

// Edge names.
const (
	// EdgeHas is the edge from a forum to a thread and from a thread to a
	// post.
	EdgeHas = "has"
	// EdgeForum is the inverse of a forum's [EdgeHas], read from a thread.
	EdgeForum = "forum"
	// EdgeThread is the inverse of a thread's [EdgeHas], read from a post.
	EdgeThread = "thread"
	// EdgeReplyTo is the edge from a post to the post it answers.
	EdgeReplyTo = "reply_to"
	// EdgeReplies is the inverse of [EdgeReplyTo], read from the parent post.
	EdgeReplies = "replies"
)

var (
	//go:embed schemas/forum-1.json
	forumSchema []byte
	//go:embed schemas/thread-1.json
	threadSchema []byte
	//go:embed schemas/post-1.json
	postSchema []byte
)

// Forum is the data of a forum object.
type Forum struct {
	Name string `json:"name"`
	// Slug is lowercase letters and digits in hyphen-separated words.
	Slug        string `json:"slug,omitempty"`
	Description string `json:"description,omitempty"`
}

// ThreadStatus is the state of a thread.
type ThreadStatus string

const (
	// Open is the status when none is set: posts may be added.
	Open ThreadStatus = "open"
	// Locked threads take no new posts.
	Locked ThreadStatus = "locked"
	// Archived threads are kept for reading only.
	Archived ThreadStatus = "archived"
)

// Thread is the data of a thread object.
type Thread struct {
	Title string `json:"title"`
	// Status is empty for [Open].
	Status ThreadStatus `json:"status,omitempty"`
	Pinned bool         `json:"pinned,omitempty"`
}

// Format is the markup of a post body.
type Format string

const (
	// Markdown is the format when none is set.
	Markdown  Format = "markdown"
	PlainText Format = "plain_text"
)

// Post is the data of a post object.
type Post struct {
	Body string `json:"body"`
	// Format is empty for [Markdown].
	Format Format `json:"format,omitempty"`
}

// ForumSchema returns a copy of the JSON Schema of a forum's data.
func ForumSchema() []byte { return slices.Clone(forumSchema) }

// ThreadSchema returns a copy of the JSON Schema of a thread's data.
func ThreadSchema() []byte { return slices.Clone(threadSchema) }

// PostSchema returns a copy of the JSON Schema of a post's data.
func PostSchema() []byte { return slices.Clone(postSchema) }

// ForumDefinition returns the forum kind definition.
func ForumDefinition() objects.KindDef {
	return objects.KindDef{
		Name:    ForumName,
		Version: ForumVersion,
		Schema:  ForumSchema(),
		Lifecycle: objects.Lifecycle{
			Mutability: objects.Mutable,
			Retention:  objects.RetentionKeep,
		},
		Index: objects.Index{
			Filter: []string{"slug"},
			Fulltext: []objects.FulltextField{
				{Field: "name", Weight: 1},
				{Field: "description", Weight: 0.5},
			},
		},
		Edges: []objects.EdgeSpec{{
			Name:        EdgeHas,
			Targets:     []string{ThreadName},
			Cardinality: objects.Many,
			Inverse:     EdgeForum,
		}},
		Correlation: objects.CorrelationRule{
			Allowed: objects.CorrelationFields(),
		},
	}
}

// ThreadDefinition returns the thread kind definition.
func ThreadDefinition() objects.KindDef {
	return objects.KindDef{
		Name:    ThreadName,
		Version: ThreadVersion,
		Schema:  ThreadSchema(),
		Lifecycle: objects.Lifecycle{
			Mutability: objects.Mutable,
			Retention:  objects.RetentionKeep,
		},
		Index: objects.Index{
			Filter:   []string{"status", "pinned"},
			Fulltext: []objects.FulltextField{{Field: "title", Weight: 1}},
		},
		Edges: []objects.EdgeSpec{{
			Name:        EdgeHas,
			Targets:     []string{PostName},
			Cardinality: objects.Many,
			Inverse:     EdgeThread,
			Ordered:     true,
		}},
		Correlation: objects.CorrelationRule{
			Allowed: objects.CorrelationFields(),
		},
	}
}

// PostDefinition returns the current post kind definition ([PostVersion]):
// [PostDefinitionV1] with the body in index.embed.
func PostDefinition() objects.KindDef {
	d := PostDefinitionV1()
	d.Version = PostVersion
	d.Index.Embed = []string{"body"}
	return d
}

// PostDefinitionV1 returns the post kind definition, version 1.
func PostDefinitionV1() objects.KindDef {
	return objects.KindDef{
		Name:    PostName,
		Version: PostVersionV1,
		Schema:  PostSchema(),
		Lifecycle: objects.Lifecycle{
			Mutability: objects.Revisioned,
			Retention:  objects.RetentionKeep,
		},
		Index: objects.Index{
			Fulltext: []objects.FulltextField{{Field: "body", Weight: 1}},
		},
		Edges: []objects.EdgeSpec{{
			Name:        EdgeReplyTo,
			Targets:     []string{PostName},
			Cardinality: objects.One,
			Inverse:     EdgeReplies,
		}},
		Correlation: objects.CorrelationRule{
			Allowed: objects.CorrelationFields(),
		},
	}
}

// Kinds tying each Go type to its definition.
var (
	ForumKind  = objects.MustKind[Forum](ForumDefinition())
	ThreadKind = objects.MustKind[Thread](ThreadDefinition())
	PostKind   = objects.MustKind[Post](PostDefinition())
	// PostKindV1 ties [Post] to post version 1. Its data reads as version 2
	// data.
	PostKindV1 = objects.MustKind[Post](PostDefinitionV1())
)

// Definitions returns the current forum, thread and post definitions, in that
// order. [PostDefinitionV1] is not among them.
func Definitions() []objects.KindDef {
	return []objects.KindDef{ForumDefinition(), ThreadDefinition(), PostDefinition()}
}

// ParseForum validates and decodes a forum's JSON data strictly.
func ParseForum(data []byte) (Forum, error) { return ForumKind.Parse(data) }

// ParseThread validates and decodes a thread's JSON data strictly.
func ParseThread(data []byte) (Thread, error) { return ThreadKind.Parse(data) }

// ParsePost validates and decodes a post's JSON data strictly.
func ParsePost(data []byte) (Post, error) { return PostKind.Parse(data) }

// Validate checks the forum against its schema.
func (f Forum) Validate() error { return ForumKind.Validate(f) }

// Validate checks the thread against its schema.
func (t Thread) Validate() error { return ThreadKind.Validate(t) }

// Validate checks the post against its schema.
func (p Post) Validate() error { return PostKind.Validate(p) }
