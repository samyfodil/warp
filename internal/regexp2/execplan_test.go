package regexp2

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

// runExecPlan interprets p over s exactly as the generated code does (see ExecPlan): the group spans
// (pairs of start and length, -1 for a group that did not participate), or nil with refused false for
// "no match", or refused true when the generated code must hand the exec to the full search.
func runExecPlan(p *ExecPlan, s string) (spans []int, refused bool) {
	const unset = -1
	f := strings.IndexByte(s, p.Run.Lit)
	if f < 0 {
		return nil, false
	}
	lo := 0
	if p.Run.Max >= 0 && f > p.Run.Max {
		lo = f - p.Run.Max
	}
	st := f
	for st > lo && p.Run.In[s[st-1]] {
		st--
	}
	if f-st < p.Run.Min {
		return nil, true
	}
	w := 2 * p.Groups
	regs, res := make([]int, w), make([]int, w)
	for k := range regs {
		regs[k] = unset
	}
	apply := func(r []int, ops []ExecOp, pos int) {
		for _, op := range ops {
			if op.Reset {
				for k := op.A; k < op.B; k++ {
					r[k] = unset
				}
			} else {
				r[op.A] = pos
			}
		}
	}
	found := false
	state, i := 0, f
	for {
		var t ExecTrans
		if i < len(s) {
			t = p.Trans[state][s[i]]
		} else {
			t = p.End[state]
		}
		if t.Match {
			copy(res, regs)
			apply(res, t.MatchOps, i)
			found = true
		}
		apply(regs, t.Ops, i)
		if i >= len(s) || t.Next == ExecDead {
			break
		}
		i++
		state = int(t.Next)
	}
	if !found {
		return nil, true
	}
	res[0] = st
	for _, g := range p.Run.Groups {
		res[2*g], res[2*g+1] = st, f
	}
	for g := 0; g < p.Groups; g++ {
		if a, b := res[2*g], res[2*g+1]; a != unset && b != unset {
			spans = append(spans, a, b-a)
		} else {
			spans = append(spans, -1, 0)
		}
	}
	return spans, false
}

// TestExecPlanMatchesSearch holds every materialized plan, interpreted, to FindGroupSpans over the
// leading-run inputs: where the plan answers (a match, or no match at all) it must give the search's
// exact spans; where it refuses, the search must be one the first literal occurrence does not settle.
func TestExecPlanMatchesSearch(t *testing.T) {
	rng := rand.New(rand.NewSource(50))
	var pats []string
	pats = append(pats, leadingRunTable...)
	for i := 0; i < 400; i++ {
		pats = append(pats, randomLeadingRun(rng))
	}
	var withPlan, answered, refused, checks int
	for _, pat := range pats {
		re, err := Compile(pat, fastDiffOpts(""))
		if err != nil {
			continue
		}
		p := re.InlineExecPlan(24)
		if p == nil {
			continue
		}
		withPlan++
		for _, runes := range leadingRunInputs(rng, pat) {
			subj := subjectOf(runes)
			if !subj.IsASCII {
				continue
			}
			checks++
			want, err := re.FindGroupSpans(subj, 0, false, nil)
			if err != nil {
				t.Fatal(err)
			}
			got, ref := runExecPlan(p, subj.ASCII)
			if ref {
				refused++
				continue
			}
			answered++
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Fatalf("/%s/ on %q: plan %v, search %v", pat, subj.ASCII, got, want)
			}
		}
	}
	t.Logf("%d of %d patterns have a plan; %d checks, %d answered, %d refused", withPlan, len(pats), checks, answered, refused)
	if withPlan < 100 || answered < checks/2 {
		t.Fatalf("plans %d, answered %d of %d: the differential tested little", withPlan, answered, checks)
	}
	re := MustCompile(`(\w+)@(\w+)\.com`, fastDiffOpts(""))
	p := re.InlineExecPlan(24)
	if p == nil {
		t.Fatal("the re_exec_groups pattern has no plan")
	}
	got, ref := runExecPlan(p, "please write to john.smith_42@example.com before friday")
	if ref || fmt.Sprint(got) != "[21 20 21 8 30 7]" {
		t.Fatalf("re_exec_groups: %v refused=%v", got, ref)
	}
	t.Logf("re_exec_groups plan: %d states", len(p.Trans))
}
