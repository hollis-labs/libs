package pipeline

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/hollis-labs/libs/agent/desk"
)

// ResolveScope chooses session, then seat, then default, skipping expired
// overrides. The caller must first Validate the bundle. The returned value is a
// view of immutable bundle data and must not be modified by the consumer.
func ResolveScope(b PolicyBundle, seat, session string, now time.Time) ScopedSnapshot {
	var result ScopedSnapshot
	rank := -1
	for _, s := range b.Scopes {
		if s.ValidUntil != nil && !now.Before(*s.ValidUntil) {
			continue
		}
		n := -1
		switch {
		case s.Scope.Kind == "default":
			n = 0
		case s.Scope.Kind == "seat" && s.Scope.ID == seat:
			n = 1
		case s.Scope.Kind == "session" && s.Scope.ID == session:
			n = 2
		}
		if n > rank {
			result = s
			rank = n
		}
	}
	return result
}

// Tighter is precisely the confirmed tightening rule: restricted vs unrestricted
// or a strict subset when both are restricted. Floors are ignored. Incomparable
// lists do not satisfy this rule. Inputs are treated as sets, including duplicates.
func Tighter(saved, applied ContextSnapshot) bool {
	if !saved.ToolsRestricted {
		return false
	}
	if !applied.ToolsRestricted {
		return true
	}
	a := map[string]bool{}
	s := map[string]bool{}
	for _, n := range applied.ToolsOnly {
		a[n] = true
	}
	for _, n := range saved.ToolsOnly {
		s[n] = true
		if !a[n] {
			return false
		}
	}
	return len(s) < len(a)
}

// AllowsTool applies the explicit restriction and unions the shared mandatory
// floor with hostFloor. An empty restricted list therefore allows only floors.
func (s ContextSnapshot) AllowsTool(name string, hostFloor []string) bool {
	return !s.ToolsRestricted || slices.Contains(SafetyFloor(), name) || slices.Contains(hostFloor, name) || slices.Contains(s.ToolsOnly, name)
}

// CheckReplacement validates an atomic policy replacement without mutating it.
// The host persists the accepted bundle before publishing/swapping it. A true
// result means the same revision and digest were already applied (no event).
func CheckReplacement(current *PolicyBundle, next PolicyBundle, adoptWriter bool) (replayed bool, err error) {
	if err = next.Validate(); err != nil {
		return false, err
	}
	if current == nil {
		return false, nil
	}
	if current.Writer != next.Writer && !adoptWriter {
		return false, problem("writer_mismatch", "policy belongs to a different writer", map[string]any{"writer": current.Writer})
	}
	if next.Revision < current.Revision {
		return false, problem("stale_revision", "policy revision is older than applied", map[string]any{"applied_revision": current.Revision})
	}
	if next.Revision == current.Revision {
		if next.Digest != current.Digest {
			return false, problem("digest_mismatch", "same revision has a different digest", map[string]any{"applied_revision": current.Revision})
		}
		return true, nil
	}
	return false, nil
}

func validateOps(ops []PatchOp) error {
	if len(ops) == 0 || len(ops) > 256 {
		return invalid("patch requires 1..256 operations")
	}
	for _, op := range ops {
		if err := op.Validate(); err != nil {
			return err
		}
	}
	return nil
}

// Validate checks the closed operation payload, including fields forbidden for
// its tag. No operation can name a context, tool list, floor or activation mode.
func (o PatchOp) Validate() error {
	if err := shape(o); err != nil {
		return err
	}
	hasIndex := o.Index != nil
	if hasIndex && *o.Index < 0 {
		return invalid("patch index must not be negative")
	}
	switch o.Op {
	case "add_owner_rule":
		if !hasIndex || o.Rule == nil || o.RuleID != "" || o.Facet != "" || o.Policy != nil || o.DeliveryRule != nil || o.Name != "" {
			return invalid("add_owner_rule requires only index and rule")
		}
		return o.Rule.Validate()
	case "update_owner_rule":
		if hasIndex || o.Rule == nil || o.RuleID == "" || o.Facet != "" || o.Policy != nil || o.DeliveryRule != nil || o.Name != "" {
			return invalid("update_owner_rule requires only rule_id and rule")
		}
		if o.Rule.ID != o.RuleID {
			return invalid("update cannot change a rule id")
		}
		return o.Rule.Validate()
	case "remove_owner_rule":
		if hasIndex || o.Rule != nil || o.RuleID == "" || o.Facet != "" || o.Policy != nil || o.DeliveryRule != nil || o.Name != "" {
			return invalid("remove_owner_rule requires only rule_id")
		}
	case "set_facet":
		if hasIndex || o.Rule != nil || o.RuleID != "" || o.Facet == "" || o.Policy == nil || o.DeliveryRule != nil || o.Name != "" {
			return invalid("set_facet requires only facet and policy")
		}
		return o.Policy.Validate()
	case "add_delivery_rule":
		if !hasIndex || o.Rule != nil || o.RuleID != "" || o.Facet != "" || o.Policy != nil || o.DeliveryRule == nil || o.Name != "" {
			return invalid("add_delivery_rule requires only index and delivery_rule")
		}
		if o.DeliveryRule.Name == "" {
			return invalid("delivery rule requires name")
		}
		if err := (desk.Policy{Rules: []desk.Rule{*o.DeliveryRule}}).Validate(); err != nil {
			return invalid("delivery rule: %v", err)
		}
	case "remove_delivery_rule":
		if hasIndex || o.Rule != nil || o.RuleID != "" || o.Facet != "" || o.Policy != nil || o.DeliveryRule != nil || o.Name == "" {
			return invalid("remove_delivery_rule requires only name")
		}
	}
	return nil
}

// ApplyPatch applies ordered operations to a deep copy, then validates the whole
// result. It changes only owner rules, owner delivery rules and facet policies.
// Revision and CreatedAt remain the base's: replay compares this content digest;
// the applying host increments the revision and re-digests in its transaction.
func ApplyPatch(base PolicyBundle, ops []PatchOp) (PolicyBundle, error) {
	if err := base.Validate(); err != nil {
		return PolicyBundle{}, err
	}
	if err := validateOps(ops); err != nil {
		return PolicyBundle{}, err
	}
	raw, err := json.Marshal(base)
	if err != nil {
		return PolicyBundle{}, err
	}
	var next PolicyBundle
	if err = json.Unmarshal(raw, &next); err != nil {
		return PolicyBundle{}, err
	}
	opRaw, err := json.Marshal(ops)
	if err != nil {
		return PolicyBundle{}, err
	}
	var copiedOps []PatchOp
	if err = json.Unmarshal(opRaw, &copiedOps); err != nil {
		return PolicyBundle{}, err
	}
	for _, o := range copiedOps {
		switch o.Op {
		case "add_owner_rule":
			if *o.Index > len(next.OwnerRules) {
				return PolicyBundle{}, invalid("owner rule index out of bounds")
			}
			if slices.ContainsFunc(next.OwnerRules, func(r ClassRule) bool { return r.ID == o.Rule.ID }) {
				return PolicyBundle{}, invalid("owner rule id already exists")
			}
			next.OwnerRules = slices.Insert(next.OwnerRules, *o.Index, *o.Rule)
		case "update_owner_rule", "remove_owner_rule":
			i := slices.IndexFunc(next.OwnerRules, func(r ClassRule) bool { return r.ID == o.RuleID })
			if i < 0 {
				return PolicyBundle{}, invalid("owner rule not found")
			}
			if o.Op == "update_owner_rule" {
				next.OwnerRules[i] = *o.Rule
			} else {
				next.OwnerRules = slices.Delete(next.OwnerRules, i, i+1)
			}
		case "set_facet":
			next.Facets[o.Facet] = *o.Policy
		case "add_delivery_rule":
			if *o.Index > len(next.Delivery.Owner.Rules) {
				return PolicyBundle{}, invalid("delivery rule index out of bounds")
			}
			for _, r := range next.Delivery.Owner.Rules {
				if r.Name == o.DeliveryRule.Name {
					return PolicyBundle{}, invalid("owner delivery rule name already exists")
				}
			}
			next.Delivery.Owner.Rules = slices.Insert(next.Delivery.Owner.Rules, *o.Index, *o.DeliveryRule)
		case "remove_delivery_rule":
			i := -1
			for j, r := range next.Delivery.Owner.Rules {
				if r.Name == o.Name {
					i = j
					break
				}
			}
			if i < 0 {
				return PolicyBundle{}, invalid("owner delivery rule not found")
			}
			next.Delivery.Owner.Rules = slices.Delete(next.Delivery.Owner.Rules, i, i+1)
		}
	}
	next.Digest, err = Digest(next)
	if err != nil {
		return PolicyBundle{}, err
	}
	if err = next.Validate(); err != nil {
		return PolicyBundle{}, err
	}
	return next, nil
}
