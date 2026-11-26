package rules

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

//go:embed rules.json
var embedded []byte

type Impact string

const (
	ImpactPositive     Impact = "positive"
	ImpactWeakPositive Impact = "weak_positive"
	ImpactNegative     Impact = "negative"
	ImpactCloneSignal  Impact = "clone_signal"
	ImpactWarning      Impact = "warning"
	ImpactInvalid      Impact = "invalid"
	ImpactClone        Impact = "clone"
	ImpactCDR          Impact = "cdr"
	ImpactValueKiller  Impact = "value_killer"
	ImpactConflict     Impact = "conflict"
	ImpactLicense      Impact = "license"
)

type Rule struct {
	ID        string `json:"id"`
	Condition string `json:"condition"`
	Impact    Impact `json:"impact"`
	Weight    int    `json:"weight"`
	Hard      bool   `json:"hard"`
	Evidence  string `json:"evidence"`
}

type Exception struct {
	ID           string  `json:"id"`
	Condition    string  `json:"condition"`
	Target       string  `json:"target"`
	Action       string  `json:"action"`
	WeightFactor float64 `json:"weightFactor"`
}

type Thresholds struct {
	CandidateMin           int     `json:"candidateMin"`
	ConfidenceCap          int     `json:"confidenceCap"`
	ConfidenceFloor        int     `json:"confidenceFloor"`
	DyeSaturation          float64 `json:"dyeSaturation"`
	SIDEraYear             int     `json:"sidEraYear"`
	MatrixPartialMinLen    int     `json:"matrixPartialMinLen"`
	MatrixPartialMaxShared int     `json:"matrixPartialMaxShared"`
}

type CandidateWeights struct {
	MatrixExact   int `json:"matrixExact"`
	MatrixPartial int `json:"matrixPartial"`
	EAN           int `json:"ean"`
	CatNo         int `json:"catno"`
	SID           int `json:"sid"`
}

type Set struct {
	Version          string           `json:"version"`
	Thresholds       Thresholds       `json:"thresholds"`
	CandidateWeights CandidateWeights `json:"candidateWeights"`
	Rules            []Rule           `json:"rules"`
	Exceptions       []Exception      `json:"exceptions"`
}

func Load() (Set, error) {
	return Parse(embedded)
}

func Parse(data []byte) (Set, error) {
	var s Set
	if err := json.Unmarshal(data, &s); err != nil {
		return Set{}, fmt.Errorf("rules: parse: %w", err)
	}
	if err := s.Validate(); err != nil {
		return Set{}, err
	}
	return s, nil
}

func (s Set) Validate() error {
	if s.Version == "" {
		return fmt.Errorf("rules: empty version")
	}
	ids := make(map[string]bool, len(s.Rules))
	for _, r := range s.Rules {
		if r.ID == "" || r.Condition == "" || r.Evidence == "" || r.Impact == "" {
			return fmt.Errorf("rules: incomplete rule %q", r.ID)
		}
		if ids[r.ID] {
			return fmt.Errorf("rules: duplicate rule id %q", r.ID)
		}
		ids[r.ID] = true
	}
	exIDs := make(map[string]bool, len(s.Exceptions))
	for _, x := range s.Exceptions {
		if x.ID == "" || x.Condition == "" {
			return fmt.Errorf("rules: incomplete exception %q", x.ID)
		}
		if exIDs[x.ID] {
			return fmt.Errorf("rules: duplicate exception id %q", x.ID)
		}
		exIDs[x.ID] = true
		if !ids[x.Target] {
			return fmt.Errorf("rules: exception %s targets unknown rule %q", x.ID, x.Target)
		}
		switch x.Action {
		case "suppress":
		case "downgrade":
			if x.WeightFactor <= 0 || x.WeightFactor > 1 {
				return fmt.Errorf("rules: exception %s needs weightFactor in (0,1]", x.ID)
			}
		default:
			return fmt.Errorf("rules: exception %s has unknown action %q", x.ID, x.Action)
		}
	}
	t := s.Thresholds
	if t.ConfidenceFloor <= 0 || t.ConfidenceCap <= t.ConfidenceFloor || t.CandidateMin <= 0 || t.SIDEraYear <= 0 || t.MatrixPartialMinLen <= 0 || t.MatrixPartialMaxShared <= 0 {
		return fmt.Errorf("rules: invalid thresholds")
	}
	return nil
}
