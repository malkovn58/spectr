package verdict

import (
	"strings"
	"testing"

	"spectr/apps/api/internal/normalize"
	"spectr/packages/rules"
)

func newEngine(t *testing.T) *Engine {
	t.Helper()
	set, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(set)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func ids(r Result) []string {
	var out []string
	for _, ev := range r.Evidence {
		out = append(out, ev.RuleID)
	}
	return out
}

func has(r Result, id string) bool {
	for _, ev := range r.Evidence {
		if ev.RuleID == id {
			return true
		}
	}
	return false
}

func TestEveryRuleFiresOnItsCondition(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		id string
		f  Facts
	}{
		{"M-01", Facts{MatrixMatch: normalize.MatchExact}},
		{"M-02", Facts{MatrixMatch: normalize.MatchPartial}},
		{"M-03", Facts{MatrixAbsent: true}},
		{"M-04", Facts{MatrixPrinted: true}},
		{"B-01", Facts{EANMatched: true, MatrixMatch: normalize.MatchNone}},
		{"B-02", Facts{EANInCloneList: true}},
		{"B-03", Facts{EANProvided: true, EANChecksumInvalid: true}},
		{"S-01", Facts{MouldBlacklisted: true}},
		{"S-02", Facts{PlantCountry: "DE", MarketCountry: "RU"}},
		{"S-03", Facts{SIDPresent: true, Year: 1990}},
		{"S-04", Facts{Year: 1999}},
		{"S-05", Facts{MasteringMouldIncompat: true}},
		{"D-01", Facts{DyeSaturation: 0.5}},
		{"D-02", Facts{BronzeOrRot: true}},
		{"L-01", Facts{LicenseMultiLabel: true}},
		{"L-02", Facts{LicenseConfirmed: true}},
		{"E-01", Facts{YearOutsidePlantPeriod: true}},
	}
	for _, c := range cases {
		if !has(e.Evaluate(c.f), c.id) {
			t.Errorf("%s did not fire", c.id)
		}
	}
}

func TestRulesDoNotFireOnNeutralFacts(t *testing.T) {
	e := newEngine(t)
	r := e.Evaluate(Facts{Year: 1990})
	if len(r.Evidence) != 0 {
		t.Fatalf("unexpected evidence: %v", ids(r))
	}
	if r.Verdict != VerdictUnclear || r.Confidence != 30 {
		t.Fatalf("got %s/%d", r.Verdict, r.Confidence)
	}
}

func TestEANMatchWithoutComparedMatrixIsNotClone(t *testing.T) {
	e := newEngine(t)
	r := e.Evaluate(Facts{EANMatched: true})
	if has(r, "B-01") {
		t.Fatal("B-01 must need a compared and mismatching matrix")
	}
}

func TestExceptions(t *testing.T) {
	e := newEngine(t)

	r := e.Evaluate(Facts{DyeSaturation: 0.9, LegalPromoCDR: true})
	if has(r, "D-01") || r.Verdict == VerdictSuspicion {
		t.Fatalf("X-02 must neutralise D-01, got %v / %s", ids(r), r.Verdict)
	}
	if len(r.Suppressed) != 1 || r.Suppressed[0] != "D-01" {
		t.Fatalf("suppressed: %v", r.Suppressed)
	}

	r = e.Evaluate(Facts{DyeSaturation: 0.9, AudiophileGold: true})
	if has(r, "D-01") {
		t.Fatal("X-03 must neutralise D-01")
	}

	r = e.Evaluate(Facts{DyeSaturation: 0.9})
	if r.Verdict != VerdictSuspicion {
		t.Fatalf("D-01 without exception must give suspicion, got %s", r.Verdict)
	}

	r = e.Evaluate(Facts{MasteringMouldIncompat: true})
	full := r.Evidence[0].Weight
	r = e.Evaluate(Facts{MasteringMouldIncompat: true, PlantOwnerChanged: true})
	if r.Evidence[0].Weight != -10 || full != -20 {
		t.Fatalf("X-04 must halve S-05, got %d vs %d", r.Evidence[0].Weight, full)
	}
	if r.Evidence[0].Impact != rules.ImpactWarning {
		t.Fatal("X-04 keeps warning impact")
	}
}

func TestPre1994WithoutSIDHasNoWarning(t *testing.T) {
	e := newEngine(t)
	r := e.Evaluate(Facts{Year: 1989})
	if has(r, "S-04") {
		t.Fatal("S-04 must not apply before 1994")
	}
	r = e.Evaluate(Facts{Year: 1994})
	if !has(r, "S-04") {
		t.Fatal("S-04 applies from 1994")
	}
}

func TestEvidenceTemplates(t *testing.T) {
	e := newEngine(t)
	r := e.Evaluate(Facts{
		Matrix: "DADC A12345-01", MatrixMatch: normalize.MatchExact,
		PlantCountry: "DE", MarketCountry: "RU",
		SIDPresent: true, Year: 1990,
	})
	var texts []string
	for _, ev := range r.Evidence {
		texts = append(texts, ev.Text)
	}
	joined := strings.Join(texts, "|")
	for _, want := range []string{"Матрица совпала с эталоном: DADC A12345-01", "Обложка RU, прессовал завод DE", "Издание 1990, а SID появились в 1994"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in %q", want, joined)
		}
	}
	if strings.Contains(joined, "{") {
		t.Errorf("unresolved placeholder: %s", joined)
	}
}

func TestCandidateScoring(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name  string
		f     Facts
		score int
		cand  bool
	}{
		{"exact", Facts{MatrixMatch: normalize.MatchExact}, 95, true},
		{"partial", Facts{MatrixMatch: normalize.MatchPartial}, 62, true},
		{"ean", Facts{EANMatched: true}, 70, true},
		{"catno", Facts{CatNoMatched: true}, 72, true},
		{"two sids", Facts{SIDMatches: 2}, 32, false},
		{"three sids", Facts{SIDMatches: 3}, 48, true},
		{"ean + sid", Facts{EANMatched: true, SIDMatches: 1}, 86, true},
	}
	for _, c := range cases {
		r := e.Evaluate(c.f)
		if r.CandidateScore != c.score || r.IsCandidate != c.cand {
			t.Errorf("%s: got %d/%v want %d/%v", c.name, r.CandidateScore, r.IsCandidate, c.score, c.cand)
		}
	}
}

func TestConfidence(t *testing.T) {
	e := newEngine(t)

	r := e.Evaluate(Facts{MatrixMatch: normalize.MatchExact, EANMatched: true, CatNoMatched: true})
	if r.Confidence != 97 {
		t.Fatalf("cap at 97, got %d", r.Confidence)
	}

	r = e.Evaluate(Facts{MatrixMatch: normalize.MatchExact, SIDPresent: true, Year: 1990})
	if r.Confidence != 70 {
		t.Fatalf("95 - 25 = 70, got %d", r.Confidence)
	}

	r = e.Evaluate(Facts{MatrixMatch: normalize.MatchPartial, MatrixAbsent: true, BronzeOrRot: true, MasteringMouldIncompat: true})
	if r.Confidence != 30 {
		t.Fatalf("floor at 30, got %d", r.Confidence)
	}
}

func TestVerdicts(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name string
		f    Facts
		want string
	}{
		{"firm", Facts{MatrixMatch: normalize.MatchExact, SIDPresent: true, Year: 2000}, VerdictOriginal},
		{"license", Facts{MatrixMatch: normalize.MatchExact, LicenseConfirmed: true}, VerdictLicense},
		{"license blocked by clone signal", Facts{MatrixMatch: normalize.MatchExact, LicenseConfirmed: true, PlantCountry: "DE", MarketCountry: "RU"}, VerdictUnclear},
		{"hard clone beats exact matrix", Facts{MatrixMatch: normalize.MatchExact, EANMatched: true, MouldBlacklisted: true}, VerdictSuspicion},
		{"hard clone B-01 without candidate", Facts{EANMatched: true, MatrixMatch: normalize.MatchNone}, VerdictSuspicion},
		{"cd-r beats license", Facts{MatrixMatch: normalize.MatchExact, LicenseConfirmed: true, DyeSaturation: 0.8}, VerdictSuspicion},
		{"no candidate", Facts{SIDMatches: 1}, VerdictUnclear},
		{"partial only is unclear", Facts{MatrixMatch: normalize.MatchPartial}, VerdictUnclear},
	}
	for _, c := range cases {
		if got := e.Evaluate(c.f).Verdict; got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

func TestRulesVersionIsReported(t *testing.T) {
	e := newEngine(t)
	if e.Evaluate(Facts{}).RulesVersion == "" {
		t.Fatal("result must carry rules version")
	}
}

func TestNewRejectsUnknownCondition(t *testing.T) {
	set, _ := rules.Load()
	set.Rules[0].Condition = "no_such_condition"
	if _, err := New(set); err == nil {
		t.Fatal("expected error")
	}
}
