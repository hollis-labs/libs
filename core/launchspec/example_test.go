package launchspec_test

import (
	"fmt"

	"github.com/hollis-labs/libs/core/launchspec"
)

func ExampleAssignment_Validate() {
	a := launchspec.Assignment{
		Agent: launchspec.AgentRef{Name: "incident-triage"},
		Run: launchspec.RunPolicy{
			Lifetime: launchspec.LifetimeOneShot,
			Resume:   launchspec.ResumeNever,
		},
		Task: launchspec.Task{Input: "triage alert 4412"},
	}
	fmt.Println(a.Validate())

	a.Task.Input = ""
	fmt.Println(a.Validate())
	// Output:
	// <nil>
	// task.input is required
}

func ExampleEffectiveTrust() {
	fmt.Println(launchspec.EffectiveTrust(launchspec.TrustTrusted, launchspec.TrustNormal))
	// Output: normal
}
