# Directive test vectors

Each `*.json` file here is one test case for a directives/1 parser. These
files are the reference behaviour. The Go module runs them in
`TestVectors`. Another implementation (a TypeScript port, for example)
should run the same files and get the same results.

## File format

```json
{
  "description": "What the case shows.",
  "input": { "text": "..." },
  "options": { "accept": 0.6 },
  "expected": { "version": "directives/1", "directives": [], "segments": [], "diagnostics": [] }
}
```

- `input` holds either `text` (a string) or `turns`, an array of
  `{ "id"?, "role"?, "text" }`. When `turns` is present, `text` is ignored.
- `options` is optional. Absent fields take their defaults.

  | Field | Default | Meaning |
  |---|---|---|
  | `registry` | the default registry | a full registry that replaces the default |
  | `registry_overrides` | none | an array of registries merged onto the default, in order: a command replaces the one of the same `name`; a new name is appended |
  | `accept` | 0.8 | accept threshold |
  | `review` | 0.5 | review threshold (lowered to `accept` if above it) |
  | `line_tags` | true | extract `#tag`/`+tag` from directive prompts |
  | `allow_list_items` | false | no deduction for list items |
  | `allow_tables` | false | no deduction for table cells |
  | `max_line_length` | 500 | the "overly long" limit, in code points |

  The default registry is `../../default-registry.json`.
- `expected` is the full `Result`. It validates against the directives/1
  JSON Schema (`core/contracts/directive/schemas/directives-1.json`).

## Comparing

Compare JSON values, not text. Object key order does not matter; array
order does. Optional fields are omitted when empty, never `null`:

- on a directive: `maps_to`, `args`, `tags`, `segment_id`, `scope`,
  `config`, `reasons`;
- on a segment: `title`, `parent_id`, `config`;
- on a diagnostic: `command`, `segment_id`, `confidence`, `reasons`;
- on a position: `turn_id`, `col`.

The four top-level arrays are always present. Confidence values are
multiples of 0.01, computed as integer hundredths and then divided by 100.
That makes them exact in binary64 and equal to the parsed JSON numbers.
Messages are part of the expected output. A port must produce the same
wording, or else compare everything except `message`.

Splitting: lines split on `\n`, and a trailing `\r` is dropped. Columns
count Unicode code points; in JavaScript, use `Array.from(s).length`, not
`s.length`. Hashes follow the README ("Idempotency hash") and use UTF-8
bytes.

## Updating

```sh
go test -run TestVectors -update ./...
```

This rewrites `expected` from the Go parser. Review the diff: a vector that
changes is a behaviour change.
