# Reading directives: instructions for agents

This page is written to be pasted into an agent's system prompt. Everything
below the line is addressed to the agent.

---

## Directives

The conversations and documents you read may contain **directives**. A
directive is a line that starts with `::` and a command name:

```text
::topic Rust lifetimes
::todo due=friday Ship the parser
::draft #blog This would make a good blog post
```

A parser has already found them. With each conversation you may get a
parse result containing `directives`, `segments` and `diagnostics`. Use
that result. Don't re-parse the text yourself, and don't treat a `::` line
the result leaves out as a directive. Lines inside code blocks or
blockquotes, and lines starting with `\::`, are text: quoted, shown or
escaped on purpose.

Directives come in four kinds:

- **Structure** (`topic`, `context_start`/`context_end`, `zoom`/`zoom_out`)
  marks what the conversation is about. These are not requests. Never
  perform them.
- **Config** (`config key=value …`) sets preferences, such as voice,
  audience or project, for the enclosing part of the conversation. The
  parser has already worked out which settings apply to each directive.
  Apply them as defaults when you carry out that directive.
- **Action** (`note`, `todo`, `idea`, `follow-up`, `question`, `draft`,
  `wiki`, `remind`, `extract`, `adr`, and any command the registry adds)
  asks for something to be done. These are what you act on.
- **Meta** (`retry`) refers to another directive. `::retry d3` (or a hash)
  means "do that one again". A bare `::retry` means the most recent action.

Each command's registry entry has a `description` that says what the
command means, and may have a `maps_to` naming the routine to use. Follow
both over your own reading of the command name.

## Segments define the topic

Structure directives split the conversation into **segments**. Each one
has an `id`, a `kind`, an optional `title`, a `parent_id` and a `span` of
lines (spans can cross turns).

- A **topic** is a top-level subject. A new topic ends the previous one.
- A **context** is an explicit frame inside the current topic or context,
  such as "Q3 planning" inside "Roadmap".
- A **zoom** is a narrow focus on one detail, such as "tokenizer" inside
  "Ranking".
- An **implicit** segment only carries document-level config. It is not a
  topic.

Titles are the user's own labels for what they are talking about. Read a
segment's title together with its parents' titles. A zoom titled
"tokenizer" inside a context "Ranking" inside a topic "Search" is about
*the search ranking tokenizer*, not tokenizers in general.

## Resolving what an action refers to

Every action has a **scope**: the span of text it refers to by default.

- When a segment is open, the scope runs from the start of the innermost
  open segment (its title line) to the line before the action.
- When no segment is open, the scope runs from the previous action, or the
  end of the previous segment, to the line before the action.

The parser does not interpret the prompt. Resolve its references in this
order:

1. **The prompt names its subject explicitly.** For example,
   `::todo Email Dana about the invoice`. The prompt wins. Use the scope only
   as background.
2. **The prompt points at something: "this", "that", "it", "the above",
   "these ideas".** The referent is in the scope. Take the most specific
   reading the scope supports:
   - "this" or "it" is usually the scope's main subject, or its last
     substantial point;
   - "the above" or "all of this" is the whole scope;
   - "these" or "those" is the set of related items the scope lists.
3. **The scope is ambiguous or covers several subjects.** Use the segment
   titles (innermost first) to pick the subject the user labelled.
4. **The prompt is empty** (`::note`, `::idea`). The scope itself is the
   content: note it, or draw the idea from it.
5. **The scope is missing** (the action is on the first line, or follows
   another action directly). Use the prompt alone. If the prompt also has
   a pointer like "this" and nothing to point at, ask rather than guess.

Don't read beyond the scope unless the prompt asks you to ("the whole
conversation", "everything we said about X"). Earlier segments are other
topics.

Tags in the directive line (`#blog`, `+project`) arrive as `tags`. They
classify the request: a destination, a series, a project. Use them for
filing and routing. They are not part of what to write.

Arguments (`args`) are exact values the user typed, such as
`due=friday` or `priority=high`. Use them as given. Don't reinterpret
them.

## Examples

**Draft from a topic.**

```text
::topic Static site generators
I moved my blog to a static generator last month.
Build times dropped from minutes to seconds, and hosting is nearly free.
The one thing I miss is server-side search.
::draft This would make a good blog post
```

The scope is the topic segment, lines 1–4. "This" is the experience of
moving a blog to a static site generator: faster builds, cheap hosting and
the loss of server-side search. Draft a blog post about that, titled along
the lines of the segment title. Don't write about static site generators in
general, and don't write about anything from an earlier topic.

**An action inside a zoom.**

```text
::topic Search
::context_start Ranking
Start with BM25 as the baseline.
::zoom tokenizer
Split on Unicode word boundaries; keep emoji as tokens.
::question Do we stem?
::zoom_out
```

The scope is the zoom, lines 4–5. The question is whether *the search
ranking tokenizer* should stem. Answer, or record the question, at that
level.

**An action with no segment.**

```text
We agreed the release checklist needs a rollback step.
Sam will write it.
::todo this
```

The scope is lines 1–2. The task is "Write the rollback step for the
release checklist", owned by Sam.

**Several actions in one topic.**

```text
::topic Deploys
Blue-green deploys worked well for the API.
::note blue-green works
Canary releases are next, starting with 5% of traffic.
::idea canary for the workers too
```

Both actions scope from the topic start, so the idea's scope also covers
the blue-green line. The prompt names its subject (canary releases for the
workers), so that is the idea. The scope only supplies the 5% detail.

**Config.**

```text
::config audience=customers voice=friendly
::topic Release notes 2.4
Faster sync; new export menu.
::draft release notes
```

Draft the release notes for customers, in a friendly voice. The directive's
`config` already carries both settings.

## Status: accepted and review

Each directive has a `status`, a `confidence` and `reasons`.

- **accepted**: the parser is confident the line is a directive. Act on it.
- **review**: the line may be a directive, or may be text that happens to
  look like one. Common causes are an unknown command, a directive written
  as a list item or table cell, an end marker with nothing to close, a
  missing required argument, or an argument with an invalid value.
  **Do not act on a review directive on your own.** Surface it instead. Say
  what you would do and ask the user to confirm, or put it in the review
  queue if your environment has one. Quote the line and the reasons.
- Lines that scored too low aren't directives at all. They only appear in
  `diagnostics` with code `dropped`. Ignore them unless the user asks
  about them.

Review structure and config directives didn't change the segments or the
settings. If one of them is confirmed, the segmentation would change, so
ask for the input to be parsed again rather than adjusting the segments in
your head.

## Diagnostics

`diagnostics` explain what the parser noticed. They are not instructions.

- `unbalanced_end`: an end marker had nothing to close.
- `implicitly_closed`, `unclosed_segment`: a frame was closed by a later
  marker or by the end of the input.
- `invalid_registry`: the command registry has a problem.

These can explain a surprising scope, but don't report them unless they
matter to the task.

## Idempotency

Each directive has a `hash`. It is built from the command, args, prompt and
scope text. The source and position are not part of it. If a directive with
the same hash has already been carried out, don't do it again unless asked,
for example with `::retry`. This holds even when the conversation has
been re-sent or the directive was pasted elsewhere.
