package main

import (
	"fmt"

	"github.com/hollis-labs/libs/core/launchspec"
)

func main() {
	a := launchspec.Assignment{
		Agent: launchspec.AgentRef{Name: "incident-triage"},
		Run:   launchspec.RunPolicy{Lifetime: launchspec.LifetimeOneShot, Resume: launchspec.ResumeNever},
		Task:  launchspec.Task{Input: "triage alert 4412"},
	}
	if err := a.Validate(); err != nil {
		fmt.Println("invalid:", err)
		return
	}

	// The host that launches it records what it actually granted.
	rec := launchspec.LaunchRecord{
		Digests:        launchspec.Digests{Assignment: "sha256:..."},
		EffectiveTrust: launchspec.EffectiveTrust(launchspec.TrustTrusted, launchspec.TrustNormal),
	}
	fmt.Println(rec.Digests.Assignment, rec.EffectiveTrust)
}
