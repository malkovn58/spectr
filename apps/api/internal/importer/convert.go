package importer

import (
	"regexp"
	"strconv"
	"strings"

	"spectr/apps/api/internal/normalize"
)

type xmlRelease struct {
	ID       int64  `xml:"id,attr"`
	Status   string `xml:"status,attr"`
	Title    string `xml:"title"`
	Country  string `xml:"country"`
	Released string `xml:"released"`
	MasterID int64  `xml:"master_id"`
	Artists  []struct {
		ID   int64  `xml:"id"`
		Name string `xml:"name"`
	} `xml:"artists>artist"`
	Labels []struct {
		ID    int64  `xml:"id,attr"`
		Name  string `xml:"name,attr"`
		CatNo string `xml:"catno,attr"`
	} `xml:"labels>label"`
	Formats []struct {
		Name         string   `xml:"name,attr"`
		Descriptions []string `xml:"descriptions>description"`
	} `xml:"formats>format"`
	Tracks []struct {
		Position string `xml:"position"`
		Title    string `xml:"title"`
		Duration string `xml:"duration"`
	} `xml:"tracklist>track"`
	Identifiers []struct {
		Type        string `xml:"type,attr"`
		Description string `xml:"description,attr"`
		Value       string `xml:"value,attr"`
	} `xml:"identifiers>identifier"`
	Companies []struct {
		Name string `xml:"name"`
		Role string `xml:"entity_type_name"`
	} `xml:"companies>company"`
}

type NamedID struct {
	ID   int64
	Name string
}

type Barcode struct {
	Value string
	Valid bool
}

type Matrix struct {
	Raw        string
	Normalized string
	Pattern    string
	Variant    string
}

type Track struct {
	Position string
	Title    string
	Duration int
}

type PlantHint struct {
	Role string
	Name string
}

type Record struct {
	ID        int64
	MasterID  int64
	Title     string
	Country   string
	Year      int
	Kind      string
	CatNo     string
	Artists   []NamedID
	Labels    []NamedID
	Barcodes  []Barcode
	Matrices  []Matrix
	Tracks    []Track
	SIDMaster string
	SIDMould  string
	Plants    []PlantHint
}

var (
	artistSuffix = regexp.MustCompile(`\s*\(\d+\)$`)
	plantRoles   = map[string]bool{"pressed by": true, "manufactured by": true, "glass mastered at": true, "made by": true}
)

const (
	maxMatrixLen  = 300
	maxVariantLen = 200
	maxBarcodeLen = 32

	maxDurationSeconds = 100 * 3600
)

func clean(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.ReplaceAll(s, "\x00", "")
	return strings.TrimSpace(s)
}

func parseYear(s string) int {
	s = strings.TrimSpace(s)
	if len(s) < 4 {
		return 0
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil || y < 1860 || y > 2100 {
		return 0
	}
	return y
}

func parseDuration(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	parts := strings.Split(s, ":")
	if len(parts) > 3 {
		return 0
	}
	total := 0
	for _, p := range parts {
		n, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || n < 0 {
			return 0
		}
		total = total*60 + n
		if total > maxDurationSeconds {
			return 0
		}
	}
	return total
}

func sidText(v string) string {
	p := normalize.ParseSID(v)
	if p.Kind != normalize.SIDUnknown {
		return "IFPI " + p.Code
	}
	return truncate(strings.ToUpper(v), 20)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func isCD(x *xmlRelease) bool {
	for _, f := range x.Formats {
		if f.Name == "CD" {
			return true
		}
	}
	return false
}

func Convert(x *xmlRelease) (Record, bool) {
	if x.Status != "" && x.Status != "Accepted" {
		return Record{}, false
	}
	if !isCD(x) {
		return Record{}, false
	}

	rec := Record{
		ID:       x.ID,
		MasterID: x.MasterID,
		Title:    clean(x.Title),
		Country:  clean(x.Country),
		Year:     parseYear(x.Released),
	}

	seenKind := map[string]bool{}
	var kinds []string
	for _, f := range x.Formats {
		if f.Name != "CD" {
			continue
		}
		for _, d := range f.Descriptions {
			d = clean(d)
			if d != "" && !seenKind[d] {
				seenKind[d] = true
				kinds = append(kinds, d)
			}
		}
	}
	rec.Kind = strings.Join(kinds, ",")

	for _, a := range x.Artists {
		name := clean(artistSuffix.ReplaceAllString(clean(a.Name), ""))
		if a.ID > 0 && name != "" {
			rec.Artists = append(rec.Artists, NamedID{ID: a.ID, Name: name})
		}
	}
	for _, l := range x.Labels {
		name := clean(artistSuffix.ReplaceAllString(clean(l.Name), ""))
		if l.ID > 0 && name != "" {
			rec.Labels = append(rec.Labels, NamedID{ID: l.ID, Name: name})
		}
	}
	if len(x.Labels) > 0 {
		c := clean(x.Labels[0].CatNo)
		if !strings.EqualFold(c, "none") {
			rec.CatNo = c
		}
	}

	seenBarcode := map[string]bool{}
	seenMatrix := map[string]bool{}
	for _, id := range x.Identifiers {
		t := strings.ToLower(clean(id.Type))
		v := clean(id.Value)
		if v == "" {
			continue
		}
		switch {
		case t == "barcode":
			code := normalize.EAN(v)
			if code == "" || len(code) > maxBarcodeLen || !strings.ContainsAny(code, "0123456789") || seenBarcode[code] {
				continue
			}
			seenBarcode[code] = true
			rec.Barcodes = append(rec.Barcodes, Barcode{Value: code, Valid: normalize.EANChecksumValid(code)})
		case strings.HasPrefix(t, "matrix"):
			raw := truncate(v, maxMatrixLen)
			norm := normalize.Matrix(raw)
			if norm == "" || seenMatrix[norm] {
				continue
			}
			seenMatrix[norm] = true
			rec.Matrices = append(rec.Matrices, Matrix{
				Raw:        raw,
				Normalized: norm,
				Pattern:    normalize.CompareKey(raw),
				Variant:    truncate(clean(id.Description), maxVariantLen),
			})
		case strings.Contains(t, "mastering sid"):
			if rec.SIDMaster == "" {
				rec.SIDMaster = sidText(v)
			}
		case strings.Contains(t, "mould sid"):
			if rec.SIDMould == "" {
				rec.SIDMould = sidText(v)
			}
		}
	}

	seenPos := map[string]bool{}
	for i, tr := range x.Tracks {
		pos := clean(tr.Position)
		if pos == "" || seenPos[pos] {
			pos = pos + "~" + strconv.Itoa(i)
		}
		seenPos[pos] = true
		rec.Tracks = append(rec.Tracks, Track{Position: pos, Title: clean(tr.Title), Duration: parseDuration(tr.Duration)})
	}

	for _, c := range x.Companies {
		role := strings.ToLower(clean(c.Role))
		name := clean(c.Name)
		if plantRoles[role] && name != "" {
			rec.Plants = append(rec.Plants, PlantHint{Role: clean(c.Role), Name: name})
		}
	}

	return rec, true
}

func (r Record) HasPressing() bool {
	return len(r.Matrices) > 0 || r.SIDMaster != "" || r.SIDMould != ""
}
