package rules

import "testing"

func TestLoadEmbedded(t *testing.T) {
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Rules) != 17 {
		t.Fatalf("want 17 rules from spec 24.1, got %d", len(s.Rules))
	}
	if len(s.Exceptions) != 4 {
		t.Fatalf("want 4 exceptions from spec 24.2, got %d", len(s.Exceptions))
	}
}

func TestValidateRejectsBadSets(t *testing.T) {
	cases := map[string]string{
		"duplicate id":   `{"version":"1","thresholds":{"candidateMin":40,"confidenceCap":97,"confidenceFloor":30,"sidEraYear":1994,"matrixPartialMinLen":10,"matrixPartialMaxShared":20},"rules":[{"id":"A","condition":"c","impact":"positive","evidence":"e"},{"id":"A","condition":"c","impact":"positive","evidence":"e"}]}`,
		"unknown target": `{"version":"1","thresholds":{"candidateMin":40,"confidenceCap":97,"confidenceFloor":30,"sidEraYear":1994,"matrixPartialMinLen":10,"matrixPartialMaxShared":20},"rules":[{"id":"A","condition":"c","impact":"positive","evidence":"e"}],"exceptions":[{"id":"X","condition":"c","target":"Z","action":"suppress"}]}`,
		"bad action":     `{"version":"1","thresholds":{"candidateMin":40,"confidenceCap":97,"confidenceFloor":30,"sidEraYear":1994,"matrixPartialMinLen":10,"matrixPartialMaxShared":20},"rules":[{"id":"A","condition":"c","impact":"positive","evidence":"e"}],"exceptions":[{"id":"X","condition":"c","target":"A","action":"boom"}]}`,
		"no version":     `{"thresholds":{"candidateMin":40,"confidenceCap":97,"confidenceFloor":30,"sidEraYear":1994,"matrixPartialMinLen":10,"matrixPartialMaxShared":20},"rules":[]}`,
	}
	for name, js := range cases {
		if _, err := Parse([]byte(js)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}
