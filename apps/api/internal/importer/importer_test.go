package importer

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"unicode/utf8"

	"spectr/apps/api/internal/normalize"
)

const fixtureCD = `<release id="1001" status="Accepted">
<artists><artist><id>501</id><name>Test Artist (2)</name><anv></anv><join></join></artist></artists>
<title>Fixture Album &amp; More</title>
<labels><label name="Fixture Records" catno="FX 001" id="701"/></labels>
<formats><format name="CD" qty="1" text=""><descriptions><description>Album</description><description>Reissue</description></descriptions></format></formats>
<country>Germany</country>
<released>1996-03-00</released>
<master_id is_main_release="true">9001</master_id>
<tracklist>
<track><position>1</position><title>First</title><duration>3:05</duration></track>
<track><position>2</position><title>Second</title><duration>1:02:03</duration></track>
<track><position>2</position><title>Duplicate position</title><duration></duration></track>
<track><position></position><title>Heading</title><duration></duration></track>
</tracklist>
<identifiers>
<identifier type="Barcode" description="" value="4 006381 333931"/>
<identifier type="Barcode" description="" value="4006381333932"/>
<identifier type="Barcode" description="" value="4006381333931"/>
<identifier type="Matrix / Runout" description="Disc, mirror band" value="dadc  a12345-01"/>
<identifier type="Matrix / Runout" description="duplicate" value="DADC A12345-01"/>
<identifier type="Mastering SID Code" description="" value="IFPI L123"/>
<identifier type="Mould SID Code" description="" value="ifpi 94a1"/>
</identifiers>
<companies>
<company><id>1</id><name>Fixture Pressing Plant</name><entity_type>1</entity_type><entity_type_name>Pressed By</entity_type_name></company>
<company><id>2</id><name>Fixture Studio</name><entity_type>2</entity_type><entity_type_name>Recorded At</entity_type_name></company>
</companies>
</release>`

const fixtureVinyl = `<release id="1002" status="Accepted">
<artists><artist><id>502</id><name>Vinyl Artist</name></artist></artists>
<title>Vinyl Only</title>
<formats><format name="Vinyl" qty="1" text=""><descriptions><description>LP</description></descriptions></format></formats>
</release>`

const fixtureBareCD = `<release id="1003" status="Accepted">
<artists><artist><id>501</id><name>Test Artist (2)</name></artist></artists>
<title>Bare CD</title>
<labels><label name="Fixture Records" catno="none" id="701"/></labels>
<formats><format name="CD" qty="1" text=""></format></formats>
<released>2001</released>
</release>`

const fixtureDraft = `<release id="1004" status="Draft">
<title>Draft CD</title>
<formats><format name="CD" qty="1" text=""></format></formats>
</release>`

func wrap(parts ...string) string {
	return "<?xml version=\"1.0\"?>\n<releases>\n" + strings.Join(parts, "\n") + "\n</releases>\n"
}

func TestSplitReleaseAcrossTinyReads(t *testing.T) {
	data := wrap(fixtureCD, fixtureVinyl, fixtureBareCD)
	sc := bufio.NewScanner(iotest.OneByteReader(strings.NewReader(data)))
	sc.Buffer(make([]byte, 16), 1<<20)
	sc.Split(splitRelease)
	var got []string
	for sc.Scan() {
		got = append(got, sc.Text())
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("want 3 records, got %d", len(got))
	}
	for i, want := range []string{fixtureCD, fixtureVinyl, fixtureBareCD} {
		if got[i] != want {
			t.Errorf("record %d differs", i)
		}
	}
}

func TestSplitIgnoresRootAndTruncatedTail(t *testing.T) {
	data := "<releases>\n" + fixtureVinyl + "\n<release id=\"9\" status=\"Accepted\"><title>cut off"
	sc := bufio.NewScanner(strings.NewReader(data))
	sc.Split(splitRelease)
	n := 0
	for sc.Scan() {
		n++
	}
	if n != 1 {
		t.Fatalf("want 1 complete record, got %d", n)
	}
}

func parse(t *testing.T, s string) *xmlRelease {
	t.Helper()
	var x xmlRelease
	if err := xml.Unmarshal([]byte(s), &x); err != nil {
		t.Fatal(err)
	}
	return &x
}

func TestConvertCD(t *testing.T) {
	rec, ok := Convert(parse(t, fixtureCD))
	if !ok {
		t.Fatal("CD release must be accepted")
	}
	if rec.ID != 1001 || rec.MasterID != 9001 || rec.Title != "Fixture Album & More" || rec.Year != 1996 || rec.Country != "Germany" {
		t.Fatalf("basic fields: %+v", rec)
	}
	if rec.Kind != "Album,Reissue" || rec.CatNo != "FX 001" {
		t.Fatalf("kind/catno: %q %q", rec.Kind, rec.CatNo)
	}
	if len(rec.Artists) != 1 || rec.Artists[0].Name != "Test Artist" || rec.Artists[0].ID != 501 {
		t.Fatalf("artist suffix must be stripped: %+v", rec.Artists)
	}
	if len(rec.Barcodes) != 2 {
		t.Fatalf("barcodes must be deduplicated by digits: %+v", rec.Barcodes)
	}
	if rec.Barcodes[0].Value != "4006381333931" || !rec.Barcodes[0].Valid || rec.Barcodes[1].Valid {
		t.Fatalf("barcode checksum flags: %+v", rec.Barcodes)
	}
	if len(rec.Matrices) != 1 {
		t.Fatalf("matrices must be deduplicated after normalisation: %+v", rec.Matrices)
	}
	m := rec.Matrices[0]
	if m.Normalized != "DADC A12345-01" || m.Raw != "dadc  a12345-01" || m.Variant != "Disc, mirror band" {
		t.Fatalf("matrix: %+v", m)
	}
	if rec.SIDMaster != "IFPI L123" || rec.SIDMould != "IFPI 94A1" {
		t.Fatalf("sid: %q %q", rec.SIDMaster, rec.SIDMould)
	}
	wantTracks := []Track{{"1", "First", 185}, {"2", "Second", 3723}, {"2~2", "Duplicate position", 0}, {"~3", "Heading", 0}}
	if len(rec.Tracks) != len(wantTracks) {
		t.Fatalf("tracks: %+v", rec.Tracks)
	}
	for i, w := range wantTracks {
		if rec.Tracks[i] != w {
			t.Errorf("track %d: got %+v want %+v", i, rec.Tracks[i], w)
		}
	}
	if len(rec.Plants) != 1 || rec.Plants[0].Name != "Fixture Pressing Plant" {
		t.Fatalf("only pressing roles are plant hints: %+v", rec.Plants)
	}
	if !rec.HasPressing() {
		t.Fatal("release with matrix and SID needs a pressing")
	}
}

func TestConvertSkips(t *testing.T) {
	if _, ok := Convert(parse(t, fixtureVinyl)); ok {
		t.Error("vinyl must be skipped")
	}
	if _, ok := Convert(parse(t, fixtureDraft)); ok {
		t.Error("non-accepted release must be skipped")
	}
	rec, ok := Convert(parse(t, fixtureBareCD))
	if !ok || rec.CatNo != "" || rec.Year != 2001 || rec.HasPressing() {
		t.Errorf("bare CD: %+v ok=%v", rec, ok)
	}
}

func writeGz(t *testing.T, path, content string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write([]byte(content))
	zw.Close()
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return hex.EncodeToString(sum[:])
}

func readCSV(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestRunEndToEnd(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "discogs_20261101_releases.xml.gz")
	sum := writeGz(t, in, wrap(fixtureCD, fixtureVinyl, fixtureBareCD, fixtureDraft))
	checksum := filepath.Join(dir, "discogs_20261101_CHECKSUM.txt")
	os.WriteFile(checksum, []byte(sum+"  discogs_20261101_releases.xml.gz\n"), 0o644)
	out := filepath.Join(dir, "out")

	st, err := Run(importerConfig(in, out, checksum, 2))
	if err != nil {
		t.Fatal(err)
	}
	if st.Scanned != 4 || st.Releases != 2 || st.Checksum != "ok" || st.ParseErrors != 0 {
		t.Fatalf("stats: %+v", st)
	}
	if st.Pressings != 1 || st.Matrices != 1 || st.Barcodes != 2 || st.InvalidBarcodes != 1 || st.Tracks != 4 {
		t.Fatalf("counts: %+v", st)
	}
	if st.Artists != 1 || st.Labels != 1 {
		t.Fatalf("shared artist and label must be written once: %+v", st)
	}

	releases := readCSV(t, filepath.Join(out, "releases.csv"))
	if len(releases) != 2 {
		t.Fatalf("releases rows: %v", releases)
	}
	byID := map[string][]string{}
	for _, r := range releases {
		byID[r[0]] = r
	}
	r := byID["1001"]
	want := []string{"1001", "1001", "9001", "Fixture Album & More", "501", "701", "FX 001", "Germany", "1996", "Album,Reissue"}
	for i := range want {
		if r[i] != want[i] {
			t.Errorf("releases.csv col %d: got %q want %q", i, r[i], want[i])
		}
	}
	bare := byID["1003"]
	if bare[2] != `\N` || bare[6] != `\N` || bare[7] != `\N` || bare[9] != `\N` {
		t.Errorf("missing values must be \\N: %v", bare)
	}

	pressings := readCSV(t, filepath.Join(out, "pressings.csv"))
	if len(pressings) != 1 || pressings[0][1] != "1001" || pressings[0][3] != "IFPI L123" || pressings[0][4] != "IFPI 94A1" {
		t.Fatalf("pressings: %v", pressings)
	}
	matrices := readCSV(t, filepath.Join(out, "matrix_templates.csv"))
	if len(matrices) != 1 || matrices[0][0] != pressings[0][0] || matrices[0][2] != "DADC A12345-01" {
		t.Fatalf("matrices: %v", matrices)
	}
	for _, name := range []string{"load.sql", "stats.json", "artists.csv", "labels.csv", "barcodes.csv", "tracks.csv", "plant_hints.csv"} {
		if _, err := os.Stat(filepath.Join(out, name)); err != nil {
			t.Errorf("missing %s", name)
		}
	}
}

func TestRunDetectsChecksumMismatch(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "discogs_20261101_releases.xml.gz")
	writeGz(t, in, wrap(fixtureCD))
	checksum := filepath.Join(dir, "sums.txt")
	os.WriteFile(checksum, []byte(strings.Repeat("0", 64)+"  discogs_20261101_releases.xml.gz\n"), 0o644)
	st, err := Run(importerConfig(in, filepath.Join(dir, "out"), checksum, 1))
	if err == nil || st.Checksum != "MISMATCH" {
		t.Fatalf("expected mismatch, got err=%v checksum=%s", err, st.Checksum)
	}
}

func TestRunLimit(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "r.xml.gz")
	writeGz(t, in, wrap(fixtureVinyl, fixtureCD, fixtureBareCD))
	cfg := importerConfig(in, filepath.Join(dir, "out"), "", 1)
	cfg.Limit = 1
	st, err := Run(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if st.Releases != 1 || !st.Limited {
		t.Fatalf("stats: %+v", st)
	}
}

func TestRunPlainXMLAndBadRecord(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "r.xml")
	broken := `<release id="2000" status="Accepted"><title>Broken<formats><format name="CD"></release>`
	os.WriteFile(in, []byte(wrap(broken, fixtureBareCD, "<release id=\"2001\" status=\"Accepted\"><title>Ctl\x01Char</title><formats><format name=\"CD\" qty=\"1\"></format></formats></release>")), 0o644)
	st, err := Run(importerConfig(in, filepath.Join(dir, "out"), "", 2))
	if err != nil {
		t.Fatal(err)
	}
	if st.ParseErrors != 1 || st.Releases != 2 {
		t.Fatalf("a broken record must be counted, not abort the run: %+v", st)
	}
}

func importerConfig(in, out, checksum string, workers int) Config {
	return Config{Input: in, OutDir: out, ChecksumFile: checksum, Workers: workers}
}

func TestSIDTextTruncationKeepsValidUTF8(t *testing.T) {
	v := "no sid here, just a long note with accents: ééééééééé̀ééé"
	got := sidText(v)
	if !utf8.ValidString(got) {
		t.Fatalf("truncated SID must stay valid UTF-8: %q", got)
	}
	if len([]rune(got)) > 20 {
		t.Fatalf("too long: %q", got)
	}
	cut := strings.Repeat("a", 19) + "\u0300tail"
	if !utf8.ValidString(sidText(cut)) {
		t.Fatal("cut inside a combining character must stay valid")
	}
}

func TestParseDuration(t *testing.T) {
	cases := map[string]int{
		"3:05":         185,
		"1:02:03":      3723,
		"":             0,
		"abc":          0,
		"825646003709": 0,
		"99999:00:00":  0,
		"1:2:3:4":      0,
		"-1:00":        0,
	}
	for in, want := range cases {
		if got := parseDuration(in); got != want {
			t.Errorf("%q: got %d want %d", in, got, want)
		}
	}
}

func TestConvertMatrixPatternIgnoresAnnotation(t *testing.T) {
	x := parse(t, `<release id="3001" status="Accepted"><title>t</title><formats><format name="CD" qty="1"></format></formats>
<identifiers><identifier type="Matrix / Runout" description="" value="[wea mfg. OLYPHANT logo] X9694 1 47555-2 RE-1"/></identifiers></release>`)
	rec, ok := Convert(x)
	if !ok || len(rec.Matrices) != 1 {
		t.Fatalf("%+v", rec)
	}
	if rec.Matrices[0].Pattern != normalize.CompareKey("X9694 1 47555-2 RE-1") {
		t.Fatalf("pattern must not contain the annotation: %q", rec.Matrices[0].Pattern)
	}
	if !strings.Contains(rec.Matrices[0].Raw, "OLYPHANT") {
		t.Fatalf("raw keeps the annotation: %q", rec.Matrices[0].Raw)
	}
}
