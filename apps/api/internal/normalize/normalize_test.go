package normalize

import "testing"

func TestMatrixNormalizesCaseSpacesDashes(t *testing.T) {
	got := Matrix("  dadc  a1234—5   01 ")
	if got != "DADC A1234-5 01" {
		t.Fatalf("got %q", got)
	}
}

func TestCompareKeyFoldsLookalikes(t *testing.T) {
	cases := []struct{ a, b string }{
		{"DADC A1O23", "DADC A1023"},
		{"DADC A1l23", "DADC A1123"},
		{"MFG BY SONY 5B", "MFG BY SONY 58"},
		{"ZG 12", "26 12"},
	}
	for _, c := range cases {
		if CompareKey(c.a) != CompareKey(c.b) {
			t.Errorf("%q and %q should share a key: %q vs %q", c.a, c.b, CompareKey(c.a), CompareKey(c.b))
		}
	}
	if CompareKey("A-B") == CompareKey("AB1") {
		t.Error("key must not collapse different strings")
	}
}

func TestMatchMatrix(t *testing.T) {
	ref := "DADC A12345-01"
	cases := []struct {
		name string
		obs  string
		want MatchKind
	}{
		{"exact", "dadc a12345-01", MatchExact},
		{"exact with ocr noise", "DADC A1234S-O1", MatchExact},
		{"partial", "XX DADC A12345-01 YY", MatchPartial},
		{"none", "SONY DADC B99999", MatchNone},
		{"empty", "", MatchNotCompared},
	}
	for _, c := range cases {
		if got := MatchMatrix(c.obs, ref, 6); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestMatchMatrixShortReferenceNeverPartial(t *testing.T) {
	if got := MatchMatrix("ABCDE FGH", "ABCDE", 6); got != MatchNone {
		t.Fatalf("short reference must not give partial, got %v", got)
	}
	if got := MatchMatrix("ABCDEF1", "ABCDEF", 6); got != MatchPartial {
		t.Fatalf("6-char reference may give partial, got %v", got)
	}
	if got := MatchMatrix("", "", 6); got != MatchNotCompared {
		t.Fatalf("empty vs empty, got %v", got)
	}
}

func TestEANChecksum(t *testing.T) {
	valid := []string{"4006381333931", "5901234123457", "036000291452", "96385074", "4006381 333931", "4006381-333931"}
	for _, v := range valid {
		if !EANChecksumValid(v) {
			t.Errorf("%q should be valid", v)
		}
	}
	invalid := []string{"4006381333932", "5901234123458", "9638507", "abcdefghijklm", "", "123"}
	for _, v := range invalid {
		if EANChecksumValid(v) {
			t.Errorf("%q should be invalid", v)
		}
	}
}

func TestParseSID(t *testing.T) {
	cases := []struct {
		in   string
		kind SIDKind
		code string
	}{
		{"IFPI L123", SIDMastering, "L123"},
		{"ifpi l 1a2b", SIDMastering, "L1A2B"},
		{"IFPI 94A1", SIDMould, "94A1"},
		{"IFPI0112", SIDMould, "0112"},
		{"IFPI", SIDUnknown, ""},
		{"IFPI 12", SIDUnknown, ""},
		{"IFPI 94A1-", SIDUnknown, ""},
		{"SOMETHING 94A1", SIDUnknown, ""},
	}
	for _, c := range cases {
		got := ParseSID(c.in)
		if got.Kind != c.kind || got.Code != c.code {
			t.Errorf("%q: got %+v", c.in, got)
		}
	}
}

func TestCatNo(t *testing.T) {
	cases := map[string]string{
		"FX 001":    "FX001",
		"fx-001":    "FX001",
		"  Fx.001 ": "FX001",
		"CD 123/4":  "CD1234",
		"":          "",
		"---":       "",
	}
	for in, want := range cases {
		if got := CatNo(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestCompareKeyDropsBracketedAnnotations(t *testing.T) {
	plain := CompareKey("X9694 1 47555-2 RE-1 01 *M2 S1")
	withLogo := CompareKey("[wea mfg. OLYPHANT logo] X9694 1 47555-2 RE-1 01 *M2 S1")
	if plain == "" || plain != withLogo {
		t.Fatalf("annotation must not change the key: %q vs %q", plain, withLogo)
	}
	if got := CompareKey("AC[logo]DE[x]FH"); got != "ACDEFH" {
		t.Fatalf("several spans: %q", got)
	}
	if got := CompareKey("AC[DE"); got != "ACDE" {
		t.Fatalf("unclosed bracket keeps the text: %q", got)
	}
	if got := CompareKey("[only annotation]"); got != "" {
		t.Fatalf("annotation only: %q", got)
	}
}

func TestMatchMatrixPartialMinimumIsConfigurable(t *testing.T) {
	observed := "X9694 1 47555-2 RE-1"
	if got := MatchMatrix(observed, "47555/2", 6); got != MatchPartial {
		t.Fatalf("with min 6 a short reference matches: %v", got)
	}
	if got := MatchMatrix(observed, "47555/2", 10); got != MatchNone {
		t.Fatalf("with min 10 a short reference must not match: %v", got)
	}
	if got := MatchMatrix("47555/2", "47555-2", 10); got != MatchExact {
		t.Fatalf("exact match has no minimum: %v", got)
	}
}
