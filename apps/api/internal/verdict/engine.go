package verdict

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"spectr/apps/api/internal/normalize"
	"spectr/packages/rules"
)

const (
	VerdictOriginal  = "Фирма"
	VerdictLicense   = "Лицензия"
	VerdictSuspicion = "Подозрение"
	VerdictUnclear   = "Неясно"
)

type Evidence struct {
	RuleID string
	Impact rules.Impact
	Weight int
	Hard   bool
	Text   string
}

type Result struct {
	Verdict        string
	Confidence     int
	CandidateScore int
	IsCandidate    bool
	Evidence       []Evidence
	Suppressed     []string
	RulesVersion   string
}

type Engine struct {
	set rules.Set
}

func New(set rules.Set) (*Engine, error) {
	if err := set.Validate(); err != nil {
		return nil, err
	}
	for _, r := range set.Rules {
		if _, ok := predicates[r.Condition]; !ok {
			return nil, fmt.Errorf("verdict: rule %s uses unknown condition %q", r.ID, r.Condition)
		}
	}
	for _, x := range set.Exceptions {
		if _, ok := predicates[x.Condition]; !ok {
			return nil, fmt.Errorf("verdict: exception %s uses unknown condition %q", x.ID, x.Condition)
		}
	}
	return &Engine{set: set}, nil
}

func (e *Engine) Evaluate(f Facts) Result {
	t := e.set.Thresholds
	fired := make(map[string]rules.Rule)
	var order []string
	for _, r := range e.set.Rules {
		if predicates[r.Condition](f, t) {
			fired[r.ID] = r
			order = append(order, r.ID)
		}
	}

	var suppressed []string
	for _, x := range e.set.Exceptions {
		if !predicates[x.Condition](f, t) {
			continue
		}
		r, ok := fired[x.Target]
		if !ok {
			continue
		}
		switch x.Action {
		case "suppress":
			delete(fired, x.Target)
			suppressed = append(suppressed, x.Target)
		case "downgrade":
			r.Impact = rules.ImpactWarning
			r.Hard = false
			r.Weight = int(math.Round(float64(r.Weight) * x.WeightFactor))
			fired[x.Target] = r
		}
	}

	repl := strings.NewReplacer(
		"{matrix}", f.Matrix,
		"{plant}", f.Plant,
		"{plantCountry}", f.PlantCountry,
		"{market}", f.MarketCountry,
		"{year}", strconv.Itoa(f.Year),
	)

	var evidence []Evidence
	penalty := 0
	hard := false
	cloneClass := false
	for _, id := range order {
		r, ok := fired[id]
		if !ok {
			continue
		}
		evidence = append(evidence, Evidence{RuleID: r.ID, Impact: r.Impact, Weight: r.Weight, Hard: r.Hard, Text: repl.Replace(r.Evidence)})
		if r.Weight < 0 {
			penalty += -r.Weight
		}
		if r.Hard {
			hard = true
		}
		switch r.Impact {
		case rules.ImpactClone, rules.ImpactCloneSignal, rules.ImpactCDR:
			cloneClass = true
		}
	}

	score := e.candidateScore(f)
	isCandidate := score >= t.CandidateMin
	base := score
	if base > t.ConfidenceCap {
		base = t.ConfidenceCap
	}
	confidence := base - penalty
	if confidence < t.ConfidenceFloor {
		confidence = t.ConfidenceFloor
	}

	_, hasLicense := fired["L-02"]
	_, hasExact := fired["M-01"]

	verdict := VerdictUnclear
	switch {
	case hard:
		verdict = VerdictSuspicion
	case !isCandidate:
		verdict = VerdictUnclear
	case hasLicense && !cloneClass:
		verdict = VerdictLicense
	case hasExact && !cloneClass:
		verdict = VerdictOriginal
	}

	return Result{
		Verdict:        verdict,
		Confidence:     confidence,
		CandidateScore: score,
		IsCandidate:    isCandidate,
		Evidence:       evidence,
		Suppressed:     suppressed,
		RulesVersion:   e.set.Version,
	}
}

func (e *Engine) candidateScore(f Facts) int {
	w := e.set.CandidateWeights
	score := 0
	switch f.MatrixMatch {
	case normalize.MatchExact:
		score += w.MatrixExact
	case normalize.MatchPartial:
		score += w.MatrixPartial
	}
	if f.EANMatched {
		score += w.EAN
	}
	if f.CatNoMatched {
		score += w.CatNo
	}
	score += f.SIDMatches * w.SID
	return score
}

func (e *Engine) CandidateScore(f Facts) int {
	return e.candidateScore(f)
}

func (e *Engine) IsCandidate(score int) bool {
	return score >= e.set.Thresholds.CandidateMin
}

func (e *Engine) MatrixPartialMinLen() int {
	return e.set.Thresholds.MatrixPartialMinLen
}

func (e *Engine) MatrixPartialMaxShared() int {
	return e.set.Thresholds.MatrixPartialMaxShared
}
