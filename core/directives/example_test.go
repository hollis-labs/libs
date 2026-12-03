package directives_test

import (
	"fmt"

	"github.com/hollis-labs/libs/core/directives"
)

func ExampleParse() {
	text := `::topic Rust lifetimes
Borrowing ends at the last use, not at the end of the block.
That is what non-lexical lifetimes changed.
::draft #blog This would make a good blog post`

	res := directives.Parse(directives.Text(text), directives.Options{})
	for _, d := range res.Directives {
		if d.Category != directives.Action {
			continue
		}
		fmt.Println(d.Canonical, d.Status, d.Tags, d.Prompt)
		fmt.Println("segment:", d.SegmentID, "scope: lines", d.Scope.Start.Line, "to", d.Scope.End.Line)
	}
	for _, s := range res.Segments {
		fmt.Println(s.ID, s.Kind, s.Title)
	}
	// Output:
	// draft accepted [#blog] #blog This would make a good blog post
	// segment: s1 scope: lines 1 to 3
	// s1 topic Rust lifetimes
}

func ExampleParse_turns() {
	res := directives.Parse(directives.Turns(
		directives.Turn{ID: "m1", Role: "user", Text: "We should cache the search results."},
		directives.Turn{ID: "m2", Role: "assistant", Text: "A five-minute TTL would cover most repeats."},
		directives.Turn{ID: "m3", Role: "user", Text: "::todo priority=high Add the search cache"},
	), directives.Options{})
	d := res.Directives[0]
	fmt.Println(d.Canonical, d.Args["priority"], d.Prompt)
	fmt.Println("scope:", d.Scope.Start.TurnID, "to", d.Scope.End.TurnID)
	// Output:
	// todo high Add the search cache
	// scope: m1 to m2
}

func ExampleMerge() {
	reg := directives.Merge(directives.DefaultRegistry(), directives.Registry{
		Version: directives.RegistryVersion,
		Commands: []directives.Command{
			{Name: "standup", Category: directives.Action, MapsTo: "recipe.standup", Description: "Daily standup entry."},
		},
	})
	if err := reg.Validate(); err != nil {
		panic(err)
	}
	res := directives.Parse(directives.Text("::standup shipped the parser"), directives.Options{Registry: &reg})
	fmt.Println(res.Directives[0].Status, res.Directives[0].MapsTo)
	// Output:
	// accepted recipe.standup
}
