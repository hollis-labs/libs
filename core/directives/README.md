# core/directives

Parse directives: signature-marked lines that people and agents write into
conversations and documents to give parsers and agents structure and intent.

```text
::topic Rust lifetimes
Borrowing ends at the last use, not at the end of the block.
That is what non-lexical lifetimes changed.
::draft #blog This would make a good blog post
```

The parser finds the two directives, opens a `topic` segment at line 1 and
gives the `draft` the scope lines 1–3. It does not decide what "This"
means; the reading agent does, with [`docs/reading-guide.md`](docs/reading-guide.md)
in its instructions.

Module: `github.com/hollis-labs/libs/core/directives`. Standard library only.
It replaces `ui/ui-go/directives`, which is deprecated.

```go
res := directives.Parse(directives.Text(doc), directives.Options{})
res = directives.Parse(directives.Turns(
	directives.Turn{ID: "m1", Role: "user", Text: "..."},
	directives.Turn{ID: "m2", Role: "assistant", Text: "..."},
), directives.Options{})
```

`Parse` never fails and never panics. Malformed input becomes diagnostics.

## Grammar

A directive is one line. Only lines that match the signature are parsed;
nothing else in the input is read. In particular the parser does not scan
ordinary text for `#`, `+`, `@` or any other token.

```ebnf
directive  = [ indent ] [ container ] "::" command [ ws args ] [ ws prompt ] ;
indent     = { " " | "\t" } ;               (* 4+ columns only when continuing a paragraph *)
container  = list-marker ws | "|" { ws } ;  (* allowed, at a confidence cost *)
list-marker= "-" | "*" | "+" | digit { digit } ( "." | ")" ) ;   (* at most 9 digits *)
command    = lower { lower | digit | "_" | "-" } ;   (* at most 64 bytes *)
args       = arg { ws arg } ;
arg        = key "=" value ;
key        = lower { lower | digit | "_" | "-" } ;
value      = quoted | bare ;
quoted     = '"' { char - '"' - "\" | '\"' | "\\" } '"' ;
bare       = char-but-ws { char-but-ws } ;  (* a trailing "," is dropped *)
prompt     = { char } ;                     (* the rest of the line, trimmed *)
ws         = ( " " | "\t" ) { " " | "\t" } ;
lower      = "a" … "z" ;
digit      = "0" … "9" ;
```

The command must be followed by whitespace or the end of the line, so
`::note: x`, `::note(x)`, `::Note` and `std::vector` are not directives.

A line is never a directive when it is:

- inside a fenced code block (` ``` ` or `~~~`, three or more; it closes on a
  fence of the same character at least as long, and an unclosed fence runs
  to the end of the text or turn);
- indented code (four or more columns after a blank line or more code);
- a blockquote (first non-blank character `>`);
- escaped: its first non-blank characters are `\::`. The line is literal
  text.

**Args.** Args are read only straight after the command:

- A command whose registry entry declares arg keys takes the declared
  `key=value` tokens and stops at the first other token. An undeclared
  `key=value` is prompt text.
- A command with an open schema (`config`) takes every `key=value` token.
- A known command with no arg schema takes no args.
- An unknown command takes args only when the whole rest of the line is
  `key=value` tokens. That is the one unambiguous form.

Values are reported as strings, unquoted.

**Line tags.** `#tag` and `+tag` tokens in the prompt (a sigil at the start
or after whitespace or `(`, then a letter, then letters, digits, `_`, `-`,
`/`) are copied into `tags`. They are deduplicated and keep their sigil.
The prompt stays verbatim. Turn this off with `Options.NoLineTags`. Tags
are only ever read from the directive line.

## Semantics

Commands fall into four categories.

| Category | Commands (default registry) | Effect |
|---|---|---|
| structure | `topic` (alias `new-topic`), `context_start` (`ctx`), `context_end` (`ctx_end`), `zoom` (`z`), `zoom_out` (`zo`) | Split the input into segments. |
| config | `config` | Set `key=value` settings on the enclosing segment. |
| meta | `retry` | Refer to another directive (by id or hash in the prompt). |
| action | `note` (`n`), `todo` (`task`), `idea`, `follow-up` (`followup`), `question` (`q`), `draft`, `wiki`, `remind`, `extract`, `adr` | Say what to do with a scope. |

### Segments

- `::topic <title>` opens a top-level segment. It closes the previous topic,
  which ends on the line before. It also closes any open contexts and zooms,
  each with an `implicitly_closed` warning.
- `::context_start [title]` opens a context inside the innermost open
  segment. `::context_end` closes the innermost open context, and any zoom
  still open inside it (with a warning).
- `::zoom [hint]` opens a zoom inside the innermost open segment.
  `::zoom_out` closes the innermost open zoom, and anything still open
  inside it.
- An end marker with nothing of its kind open is an `unbalanced_end`
  warning. It loses confidence and changes nothing. For example, `zoom_out`
  never closes a context.
- At the end of the input, open contexts and zooms close with an
  `unclosed_segment` warning. Open topics close silently.
- Segments nest at most 32 deep (`MaxDepth`).
- A segment's span runs from its opening line to its closing line. A topic
  ends on the line before the next topic, or on the last line. Spans may
  cross turns.
- `::config k=v ...` sets settings on the innermost open segment. With no
  segment open it sets them on the **implicit** segment, which is created at
  the first such line and runs to the end. It is never a parent and never a
  scope. A directive's `config` is the cascade at that line: implicit, then
  each open segment outermost first, inner keys winning.

Only **accepted** structure and config directives change segments and
settings. A review one is reported (`structure_not_applied`,
`config_not_applied`) and changes nothing.

### Scope

Each action directive, including an unknown command, gets a default
**scope**:

1. If a segment is open, the scope is the innermost open segment, from its
   opening line (which carries its title) to the line before the action.
2. Otherwise, it is everything after the previous **boundary** up to the
   line before the action. A boundary is the start of the input, an
   accepted action, or the closing line of a segment.

Blank lines at either end are left out. An empty scope is omitted. Scopes
cross turns. Review actions are not boundaries. The parser records only
the span. Resolving "this", "that" or "the above" is the reading agent's
job (see the reading guide).

### Idempotency hash

```text
hash = hex(sha256( canonical 0x1F args 0x1F prompt 0x1F hex(sha256(scope)) ))
```

`args` is `key=value` pairs sorted by key (byte order) and joined with
0x1E. `scope` is the scope's lines joined with `\n`, or empty. The source
and the position are not included, so the same directive over the same text
always hashes the same (`Hash` computes it).

## Confidence

Every candidate line starts at 1.0 and loses points for each signal below.
The reasons list names every deduction. A clean directive has no reasons.

| Reason | Deduction | When |
|---|---|---|
| `unknown_command` | 0.30 | the command (or alias) is not in the registry |
| `in_list_item` | 0.25 | written as a list item (`- ::todo …`); off with `AllowListItems` |
| `in_table` | 0.35 | in a table cell (`\| ::note … \|`); off with `AllowTables` |
| `indented` | 0.15 | indented 4+ columns, continuing a paragraph |
| `long_line` | 0.20 | the line is longer than `MaxLineLength` (500 code points) |
| `missing_arg:<k>`, `invalid_arg:<k>` | 0.15 each, 0.30 at most | a required arg is missing; a value fails its type or enum |
| `unbalanced_end` | 0.30 | `context_end`/`zoom_out` with nothing of its kind open |
| `empty_config` | 0.30 | `::config` without any `key=value` |
| `missing_title` | 0.10 | `::topic` without a title |
| `too_deep` | 0.30 | a segment would nest deeper than `MaxDepth` |

The result is put in a bucket:

- at or above `Accept` (0.8): `accepted`;
- at or above `Review` (0.5): `review`, for a person to confirm;
- below that: dropped. The line is not a directive. It is reported as an
  `info` diagnostic `dropped` with its confidence and reasons.

So an unknown command lands in review (0.7), and an unknown command in a
list item is dropped (0.45).

## Registry

The registry defines commands. Fields:

- `name`
- `aliases`
- `category` (`structure`, `action`, `config` or `meta`)
- `structure`: a role (`topic`, `context_start`, `context_end`, `zoom`,
  `zoom_out`). Required on structure commands only.
- `args`: `keys`, each with `name`, `type` (`string`, `int`, `number`,
  `bool`), `required`, `enum` and `description`; plus `open`.
- `description`: for agent instructions and autocomplete.
- `maps_to`: opaque to the parser and copied to each directive. Use it for
  a recipe name, for example.
- `disabled`

```go
reg := directives.Merge(directives.DefaultRegistry(), overrides) // replace by name, append new
if err := reg.Validate(); err != nil { ... }
res := directives.Parse(in, directives.Options{Registry: &reg})
```

`ParseRegistryJSON` reads JSON strictly (unknown fields are errors).
`ParseRegistryYAML` reads a YAML subset: block mappings and sequences, flow
sequences of scalars, quoted and plain scalars, and comments. Anchors,
tags, block scalars and multi-line plain scalars are rejected; convert such
files to JSON first. The default registry is
[`default-registry.json`](default-registry.json). If you pass an invalid
registry to `Parse`, you get an `invalid_registry` warning. Its usable
entries still apply, and the first claim of a name wins.

## Output

A `Result` contains `version` (`directives/1`), `directives`, `segments` and
`diagnostics`. Its JSON form is the directives/1 contract. That contract is
published as JSON Schema in `core/contracts/directive` (module
`core/contracts`). This module keeps its own Go types with the same JSON
shape and field names; see the CHANGELOG.

Positions are `{unit, turn_id?, line, col?}`. `unit` is `line` for text and
`turn` for turns. `line` is 1-based within the text or the turn. `col` (a
directive's own position only) is the 1-based code-point column of `::`.
A turn with no `id` is named `#n`.

## Test vectors

[`testdata/vectors`](testdata/vectors) holds the shared test vectors. Each
one pairs an input and options with the expected `Result`, and
`TestVectors` runs every one. The format is documented in
[`testdata/vectors/README.md`](testdata/vectors/README.md) so that other
implementations can run the same files.

```sh
go test ./...                              # includes the vectors
go test -run TestVectors -update ./...     # rewrite expected results (review the diff)
go test -fuzz FuzzParse -fuzztime 60s .    # Parse never panics, invariants hold
```
