package catalog

import (
	"fmt"
	"slices"
	"strings"

	"github.com/lewlazarus/asyncapi-playground/internal/diag"
)

// LookupTarget resolves "<service>.<operationId>" or a bare operation ID that
// exactly one loaded service has. The returned diagnostic is diag.AmbiguousRef
// for an ID several services have and diag.UnknownRef for an unknown one.
func (c *Catalog) LookupTarget(ref string) (*Operation, *diag.Diagnostic) {
	if svcName, id, ok := strings.Cut(ref, "."); ok {
		if s := c.Service(svcName); s != nil && s.Loaded {
			if op := s.Operation(id); op != nil {
				if !op.IsTarget() {
					d := diag.New(diag.UnknownRef, "operation %q has no address and cannot be sent to", ref)
					d.Target = ref
					return nil, &d
				}
				return op, nil
			}
		}
		return nil, c.unknown(ref)
	}
	var found []*Operation
	for _, op := range c.Targets() {
		if op.ID == ref {
			found = append(found, op)
		}
	}
	switch len(found) {
	case 0:
		return nil, c.unknown(ref)
	case 1:
		return found[0], nil
	}
	refs := make([]string, len(found))
	for i, op := range found {
		refs[i] = op.Ref()
	}
	d := diag.New(diag.AmbiguousRef, "operation %q exists in several services", ref)
	d.Target = ref
	d.Hint = "use one of: " + strings.Join(refs, ", ")
	return nil, &d
}

func (c *Catalog) unknown(ref string) *diag.Diagnostic {
	d := diag.New(diag.UnknownRef, "unknown operation %q", ref)
	d.Target = ref
	var candidates []string
	for _, op := range c.Targets() {
		candidates = append(candidates, op.Ref(), op.ID)
	}
	if s := suggest(ref, candidates); s != "" {
		d.Hint = fmt.Sprintf("did you mean %q?", s)
	}
	return &d
}

func suggest(word string, candidates []string) string {
	best, bestDist := "", -1
	limit := max(2, len(word)/3)
	lw := strings.ToLower(word)
	for _, c := range candidates {
		d := levenshtein(lw, strings.ToLower(c))
		if d <= limit && (bestDist < 0 || d < bestDist) {
			best, bestDist = c, d
		}
	}
	return best
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = slices.Min([]int{prev[j] + 1, cur[j-1] + 1, prev[j-1] + cost})
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}
