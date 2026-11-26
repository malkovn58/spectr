package registry

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"spectr/apps/api/internal/normalize"
	"spectr/apps/api/internal/verdict"
	"spectr/packages/rules"
)

func TestMatrixSubstrings(t *testing.T) {
	if got := matrixSubstrings("", 6); got != nil {
		t.Fatalf("empty key: %v", got)
	}
	got := matrixSubstrings("ABCDEFG", 6)
	want := map[string]bool{"ABCDEFG": true, "ABCDEF": true, "BCDEFG": true}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for _, s := range got {
		if !want[s] {
			t.Errorf("unexpected %q", s)
		}
	}
	if got := matrixSubstrings("AB12", 6); len(got) != 1 || got[0] != "AB12" {
		t.Fatalf("short key keeps itself for exact lookup: %v", got)
	}
	long := matrixSubstrings("ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ", 6)
	for _, s := range long {
		if len([]rune(s)) > maxMatrixKeyLen {
			t.Fatalf("substring longer than cap: %q", s)
		}
	}
}

func TestEANVariants(t *testing.T) {
	cases := map[string][]string{
		"4006381333931": {"4006381333931"},
		"036000291452":  {"036000291452", "0036000291452"},
		"0036000291452": {"0036000291452", "036000291452"},
		"96385074":      {"96385074"},
	}
	for in, want := range cases {
		got := eanVariants(in)
		if len(got) != len(want) {
			t.Errorf("%s: %v", in, got)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%s: %v", in, got)
			}
		}
	}
}

func testDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("SPECTR_TEST_DSN")
	if dsn == "" {
		t.Skip("SPECTR_TEST_DSN is not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	schema := fmt.Sprintf("t_%d", time.Now().UnixNano())
	if _, err := db.Exec(`CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec(`DROP SCHEMA ` + schema + ` CASCADE`)
		db.Close()
	})
	if _, err := db.Exec(`SET search_path = ` + schema + `, public`); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"0001_init.up.sql", "0002_registry_search.up.sql"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "infra", "migrations", f))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(b)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	return db
}

func fixtures(t *testing.T, db *sql.DB) {
	t.Helper()
	stmts := []string{
		`INSERT INTO artists (id, name) VALUES (1, 'Test Artist'), (2, 'Other Artist')`,
		`INSERT INTO labels (id, name) VALUES (1, 'Fixture Records')`,
		`INSERT INTO releases (id, discogs_id, title, artist_id, label_id, catno, country_market, year, kind) VALUES
			(10, 10, 'Fixture Album', 1, 1, 'FX 001', 'Germany', 1996, 'Album'),
			(11, 11, 'Fixture Album Reissue', 1, 1, 'FX-001', 'Germany', 2004, 'Album,Reissue'),
			(12, 12, 'Unrelated Record', 2, 1, 'ZZ 999', 'Russia', 2001, 'Album')`,
		`INSERT INTO barcodes (release_id, barcode, valid_checksum) VALUES
			(10, '4006381333931', true), (12, '036000291452', true), (12, '4006381333932', false)`,
		`INSERT INTO pressings (id, release_id, sid_master, sid_mould) VALUES
			(100, 10, 'IFPI L123', 'IFPI 94A1'), (120, 12, NULL, 'IFPI 0112')`,
		`INSERT INTO matrix_templates (pressing_id, raw, normalized, pattern, variant) VALUES
			(100, 'DADC A12345-01', 'DADC A12345-01', 'DADCA1234501', 'mirror band'),
			(120, 'MFG BY ZZ 5555', 'MFG BY ZZ 5555', 'MFGBYZZ5555', '')`,
		`INSERT INTO tracks (release_id, position, title, duration) VALUES
			(10, '2', 'Second', 200), (10, '10', 'Tenth', NULL), (10, '1', 'First', 185)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%v\n%s", err, s)
		}
	}
}

func newStore(t *testing.T) *Store {
	t.Helper()
	db := testDB(t)
	fixtures(t, db)
	set, err := rules.Load()
	if err != nil {
		t.Fatal(err)
	}
	e, err := verdict.New(set)
	if err != nil {
		t.Fatal(err)
	}
	return NewStore(db, e)
}

func ids(r Result) []int64 {
	var out []int64
	for _, c := range r.Candidates {
		out = append(out, c.ReleaseID)
	}
	return out
}

func TestSearchMatrix(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	r, err := s.Search(ctx, Query{Matrix: "dadc a12345-01"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Candidates) != 1 || r.Candidates[0].ReleaseID != 10 || r.Candidates[0].Signals.Matrix != "exact" || r.Candidates[0].Score != 95 {
		t.Fatalf("exact: %+v", r.Candidates)
	}
	if r.Candidates[0].Artist != "Test Artist" || r.Candidates[0].Label != "Fixture Records" || r.Candidates[0].Year != 1996 {
		t.Fatalf("release fields: %+v", r.Candidates[0])
	}
	if r.Candidates[0].Facts.Year != 1996 || r.Candidates[0].Facts.MarketCountry != "Germany" {
		t.Fatalf("facts must carry release year and market: %+v", r.Candidates[0].Facts)
	}

	r, _ = s.Search(ctx, Query{Matrix: "DADC A1234S-O1"})
	if len(r.Candidates) != 1 || r.Candidates[0].Signals.Matrix != "exact" {
		t.Fatalf("lookalike folding: %+v", r.Candidates)
	}

	r, _ = s.Search(ctx, Query{Matrix: "XX DADC A12345-01 YY"})
	if len(r.Candidates) != 1 || r.Candidates[0].Signals.Matrix != "partial" || r.Candidates[0].Score != 62 {
		t.Fatalf("partial: %+v", r.Candidates)
	}

	r, _ = s.Search(ctx, Query{Matrix: "TOTALLY DIFFERENT 777"})
	if len(r.Candidates) != 0 {
		t.Fatalf("no match expected: %+v", r.Candidates)
	}
}

func TestSearchEAN(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	r, _ := s.Search(ctx, Query{EAN: "4 006381 333931"})
	if len(r.Candidates) != 1 || r.Candidates[0].ReleaseID != 10 || !r.Candidates[0].Signals.EAN || r.Candidates[0].Score != 70 {
		t.Fatalf("ean: %+v", r.Candidates)
	}

	r, _ = s.Search(ctx, Query{EAN: "0036000291452"})
	if len(r.Candidates) != 1 || r.Candidates[0].ReleaseID != 12 {
		t.Fatalf("UPC stored as 12 digits must be found by its EAN-13 form: %+v", r.Candidates)
	}

	r, _ = s.Search(ctx, Query{EAN: "4006381333932"})
	if !r.EANInvalid || len(r.Candidates) != 0 {
		t.Fatalf("bad checksum must be flagged and not searched: %+v", r)
	}
}

func TestSearchCatNoAndCombination(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	r, _ := s.Search(ctx, Query{CatNo: "fx001"})
	got := ids(r)
	if len(got) != 2 || got[0] != 10 || got[1] != 11 || r.Candidates[0].Score != 72 {
		t.Fatalf("catno: %v %+v", got, r.Candidates)
	}

	r, _ = s.Search(ctx, Query{CatNo: "FX 001", Matrix: "DADC A12345-01", EAN: "4006381333931", SIDs: []string{"ifpi l123", "IFPI 94A1", "IFPI 9999"}})
	if len(r.Candidates) == 0 || r.Candidates[0].ReleaseID != 10 {
		t.Fatalf("combined: %+v", r.Candidates)
	}
	c := r.Candidates[0]
	if c.Score != 95+70+72+2*16 || c.Signals.SIDMatches != 2 {
		t.Fatalf("score must follow spec 24.3: %+v", c)
	}
}

func TestSIDAloneNeverCreatesCandidate(t *testing.T) {
	s := newStore(t)
	_, err := s.Search(context.Background(), Query{SIDs: []string{"IFPI L123"}})
	if err != ErrNoKeys {
		t.Fatalf("SID without other keys has no search mode: %v", err)
	}
	r, _ := s.Search(context.Background(), Query{CatNo: "ZZ999", SIDs: []string{"IFPI 0112"}})
	if len(r.Candidates) != 1 || r.Candidates[0].Signals.SIDMatches != 1 || r.Candidates[0].Score != 88 {
		t.Fatalf("%+v", r.Candidates)
	}
}

func TestSearchTextAndErrors(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	r, err := s.Search(ctx, Query{Artist: "test artist", Album: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if r.Mode != "text" || len(r.Candidates) != 2 || r.Candidates[0].ReleaseID != 10 {
		t.Fatalf("text: %+v", r)
	}
	if _, err := s.Search(ctx, Query{}); err != ErrNoKeys {
		t.Fatalf("empty query: %v", err)
	}
}

func TestReleaseAndExpectedMatrices(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()

	d, err := s.Release(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if d.Title != "Fixture Album" || len(d.Barcodes) != 1 || len(d.Pressings) != 1 {
		t.Fatalf("detail: %+v", d)
	}
	if d.Pressings[0].SIDMaster != "IFPI L123" || len(d.Pressings[0].Matrices) != 1 || d.Pressings[0].Matrices[0].Variant != "mirror band" {
		t.Fatalf("pressing: %+v", d.Pressings[0])
	}
	if len(d.Tracks) != 3 || d.Tracks[0].Position != "1" || d.Tracks[1].Position != "2" || d.Tracks[2].Position != "10" || d.Tracks[2].Duration != 0 {
		t.Fatalf("tracks must be in natural order: %+v", d.Tracks)
	}
	if _, err := s.Release(ctx, 999); err != ErrNotFound {
		t.Fatalf("missing release: %v", err)
	}
	tpl, err := s.ExpectedMatrices(ctx, 10)
	if err != nil || len(tpl) != 1 || tpl[0].Pattern != "DADCA1234501" {
		t.Fatalf("templates: %v %+v", err, tpl)
	}
}

func TestHTTP(t *testing.T) {
	s := newStore(t)
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	get := func(path string, v any) int {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if v != nil {
			json.NewDecoder(resp.Body).Decode(v)
		}
		return resp.StatusCode
	}

	var res Result
	if code := get("/api/v1/registry/search?matrix=DADC+A12345-01&sid=IFPI+L123", &res); code != 200 || len(res.Candidates) != 1 {
		t.Fatalf("search: %d %+v", code, res)
	}
	if res.Candidates[0].Score != 95+16 {
		t.Fatalf("score: %+v", res.Candidates[0])
	}

	var empty Result
	if code := get("/api/v1/registry/search?matrix=NOTHING+HERE+12345", &empty); code != 200 || empty.Candidates == nil {
		t.Fatalf("empty result must be [] not null: %d %+v", code, empty)
	}

	var e errorBody
	if code := get("/api/v1/registry/search", &e); code != 400 || e.Error.Code != "MISSING_KEYS" {
		t.Fatalf("missing keys: %d %+v", code, e)
	}
	if code := get("/api/v1/registry/search?ean=1&limit=abc", &e); code != 400 || e.Error.Code != "INVALID_REQUEST" {
		t.Fatalf("bad limit: %d %+v", code, e)
	}

	var d ReleaseDetail
	if code := get("/api/v1/registry/releases/10", &d); code != 200 || d.ReleaseID != 10 {
		t.Fatalf("release: %d", code)
	}
	if code := get("/api/v1/registry/releases/999", &e); code != 404 || e.Error.Code != "RELEASE_NOT_FOUND" {
		t.Fatalf("404: %d %+v", code, e)
	}
	if code := get("/api/v1/registry/releases/abc", &e); code != 400 {
		t.Fatalf("bad id: %d", code)
	}
	var ex struct {
		Templates []Template `json:"templates"`
	}
	if code := get("/api/v1/registry/expected-matrices?release_id=10", &ex); code != 200 || len(ex.Templates) != 1 {
		t.Fatalf("expected: %d %+v", code, ex)
	}
}

func TestMatrixSubstringsRespectMinimum(t *testing.T) {
	for _, s := range matrixSubstrings("ABCDEFGHIJKLMNOP", 10) {
		if len(s) < 10 && s != "ABCDEFGHIJKLMNOP" {
			t.Fatalf("substring shorter than the minimum: %q", s)
		}
	}
}

func TestBracketedMatrixAndShortReference(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	bracketed := "[wea mfg. OLYPHANT logo] X9694 1 47555-2 RE-1 01 *M2 S1"
	short := "47555/2"
	for i, raw := range []string{bracketed, short} {
		pid := 500 + i
		rid := 50 + i
		if _, err := s.db.Exec(`INSERT INTO releases (id, discogs_id, title) VALUES ($1, $1, 'Annotated')`, rid); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO pressings (id, release_id) VALUES ($1, $2)`, pid, rid); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO matrix_templates (pressing_id, raw, normalized, pattern) VALUES ($1, $2, $3, $4)`,
			pid, raw, normalize.Matrix(raw), normalize.CompareKey(raw)); err != nil {
			t.Fatal(err)
		}
	}

	for _, q := range []string{"X9694 1 47555-2 RE-1 01 *M2 S1", bracketed} {
		r, err := s.Search(ctx, Query{Matrix: q})
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Candidates) != 1 || r.Candidates[0].ReleaseID != 50 || r.Candidates[0].Signals.Matrix != "exact" || r.Candidates[0].Score != 95 {
			t.Fatalf("query %q: %+v", q, r.Candidates)
		}
	}
}

func TestMigration0003RebuildsBracketedPatterns(t *testing.T) {
	db := testDB(t)
	raws := []string{
		"[wea mfg. OLYPHANT logo] X9694 1 47555-2 RE-1 01 *M2 S1",
		"[Sony DADC logo] DADC A12345-01 [IFPI]",
		"a[x]lOSBZG 9[y]",
		"CDM01 [unclosed",
	}
	if _, err := db.Exec(`INSERT INTO releases (id, discogs_id, title) VALUES (1, 1, 'r')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO pressings (id, release_id) VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}
	for _, raw := range raws {
		if _, err := db.Exec(`INSERT INTO matrix_templates (pressing_id, raw, normalized, pattern) VALUES (1, $1, $1, 'STALE')`, raw); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO matrix_templates (pressing_id, raw, normalized, pattern) VALUES (1, 'PLAIN 123', 'PLAIN 123', 'UNTOUCHED')`); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "infra", "migrations", "0003_matrix_pattern_brackets.up.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(string(b)); err != nil {
		t.Fatal(err)
	}
	for _, raw := range raws {
		var got string
		if err := db.QueryRow(`SELECT pattern FROM matrix_templates WHERE raw = $1`, raw).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if want := normalize.CompareKey(raw); got != want {
			t.Errorf("%q: SQL gave %q, Go gives %q", raw, got, want)
		}
	}
	var plain string
	db.QueryRow(`SELECT pattern FROM matrix_templates WHERE raw = 'PLAIN 123'`).Scan(&plain)
	if plain != "UNTOUCHED" {
		t.Fatalf("rows without brackets must stay as they are: %q", plain)
	}
}

func TestGenericReferenceDoesNotCreatePartialCandidates(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	generic := "CD PLANT MFG"
	for i := 0; i < 25; i++ {
		rid := 600 + i
		if _, err := s.db.Exec(`INSERT INTO releases (id, discogs_id, title) VALUES ($1, $1, 'Generic')`, rid); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO pressings (id, release_id) VALUES ($1, $1)`, rid); err != nil {
			t.Fatal(err)
		}
		if _, err := s.db.Exec(`INSERT INTO matrix_templates (pressing_id, raw, normalized, pattern) VALUES ($1, $2, $3, $4)`,
			rid, generic, normalize.Matrix(generic), normalize.CompareKey(generic)); err != nil {
			t.Fatal(err)
		}
	}
	full := "CD PLANT MFG RI 026 CDM01"
	if _, err := s.db.Exec(`INSERT INTO releases (id, discogs_id, title) VALUES (700, 700, 'Specific')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO pressings (id, release_id) VALUES (700, 700)`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO matrix_templates (pressing_id, raw, normalized, pattern) VALUES (700, $1, $2, $3)`,
		full, normalize.Matrix(full), normalize.CompareKey(full)); err != nil {
		t.Fatal(err)
	}

	r, err := s.Search(ctx, Query{Matrix: full})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Candidates) != 1 || r.Candidates[0].ReleaseID != 700 || r.Candidates[0].Signals.Matrix != "exact" {
		t.Fatalf("a reference shared by 25 releases must not make partial candidates: %v", ids(r))
	}

	r, err = s.Search(ctx, Query{Matrix: generic, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Candidates) != 25 {
		t.Fatalf("exact matches are kept even when shared: %d", len(r.Candidates))
	}
	if r.Candidates[0].Signals.MatrixRefReleases != 25 {
		t.Fatalf("shared count must be reported: %+v", r.Candidates[0].Signals)
	}
}
