package importer

import (
	"bufio"
	"encoding/csv"
	"os"
	"path/filepath"
	"strconv"
)

const null = `\N`

type table struct {
	f  *os.File
	bw *bufio.Writer
	w  *csv.Writer
}

func newTable(dir, name string) (*table, error) {
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return nil, err
	}
	bw := bufio.NewWriterSize(f, 1<<20)
	return &table{f: f, bw: bw, w: csv.NewWriter(bw)}, nil
}

func (t *table) row(fields ...string) error {
	return t.w.Write(fields)
}

func (t *table) close() error {
	t.w.Flush()
	if err := t.w.Error(); err != nil {
		t.f.Close()
		return err
	}
	if err := t.bw.Flush(); err != nil {
		t.f.Close()
		return err
	}
	return t.f.Close()
}

func nstr(s string) string {
	if s == "" {
		return null
	}
	return s
}

func nint(n int64) string {
	if n == 0 {
		return null
	}
	return strconv.FormatInt(n, 10)
}

func itoa(n int64) string {
	return strconv.FormatInt(n, 10)
}

func boolStr(b bool) string {
	if b {
		return "t"
	}
	return "f"
}

type sink struct {
	artists, labels, releases, barcodes, pressings, matrices, tracks, plants *table
	seenArtist                                                               map[int64]struct{}
	seenLabel                                                                map[int64]struct{}
	nextPressing                                                             int64
}

var tableFiles = []string{
	"artists.csv", "labels.csv", "releases.csv", "barcodes.csv",
	"pressings.csv", "matrix_templates.csv", "tracks.csv", "plant_hints.csv",
}

func openSink(dir string) (*sink, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &sink{
		seenArtist: make(map[int64]struct{}),
		seenLabel:  make(map[int64]struct{}),
	}
	targets := []**table{&s.artists, &s.labels, &s.releases, &s.barcodes, &s.pressings, &s.matrices, &s.tracks, &s.plants}
	for i, name := range tableFiles {
		t, err := newTable(dir, name)
		if err != nil {
			s.closeAll()
			return nil, err
		}
		*targets[i] = t
	}
	return s, nil
}

func (s *sink) all() []*table {
	return []*table{s.artists, s.labels, s.releases, s.barcodes, s.pressings, s.matrices, s.tracks, s.plants}
}

func (s *sink) closeAll() error {
	var first error
	for _, t := range s.all() {
		if t == nil {
			continue
		}
		if err := t.close(); err != nil && first == nil {
			first = err
		}
	}
	return first
}

type counts struct {
	Releases, Artists, Labels, Barcodes, InvalidBarcodes, Pressings, Matrices, Tracks, WithMatrix, WithSID, WithBarcode int64
}

func (s *sink) write(r Record, c *counts) error {
	var artistID, labelID int64
	for i, a := range r.Artists {
		if i == 0 {
			artistID = a.ID
		}
		if _, ok := s.seenArtist[a.ID]; !ok {
			s.seenArtist[a.ID] = struct{}{}
			if err := s.artists.row(itoa(a.ID), a.Name); err != nil {
				return err
			}
			c.Artists++
		}
	}
	for i, l := range r.Labels {
		if i == 0 {
			labelID = l.ID
		}
		if _, ok := s.seenLabel[l.ID]; !ok {
			s.seenLabel[l.ID] = struct{}{}
			if err := s.labels.row(itoa(l.ID), l.Name); err != nil {
				return err
			}
			c.Labels++
		}
	}

	if err := s.releases.row(
		itoa(r.ID), itoa(r.ID), nint(r.MasterID), r.Title,
		nint(artistID), nint(labelID), nstr(r.CatNo), nstr(r.Country),
		nint(int64(r.Year)), nstr(r.Kind),
	); err != nil {
		return err
	}
	c.Releases++

	for _, b := range r.Barcodes {
		if err := s.barcodes.row(itoa(r.ID), b.Value, boolStr(b.Valid)); err != nil {
			return err
		}
		c.Barcodes++
		if !b.Valid {
			c.InvalidBarcodes++
		}
	}
	if len(r.Barcodes) > 0 {
		c.WithBarcode++
	}

	for _, t := range r.Tracks {
		dur := null
		if t.Duration > 0 {
			dur = strconv.Itoa(t.Duration)
		}
		if err := s.tracks.row(itoa(r.ID), t.Position, t.Title, dur); err != nil {
			return err
		}
		c.Tracks++
	}

	for _, p := range r.Plants {
		if err := s.plants.row(itoa(r.ID), p.Role, p.Name); err != nil {
			return err
		}
	}

	if r.HasPressing() {
		s.nextPressing++
		pid := s.nextPressing
		if err := s.pressings.row(itoa(pid), itoa(r.ID), null, nstr(r.SIDMaster), nstr(r.SIDMould), null, null); err != nil {
			return err
		}
		c.Pressings++
		for _, m := range r.Matrices {
			if err := s.matrices.row(itoa(pid), m.Raw, m.Normalized, nstr(m.Pattern), nstr(m.Variant)); err != nil {
				return err
			}
			c.Matrices++
		}
		if len(r.Matrices) > 0 {
			c.WithMatrix++
		}
		if r.SIDMaster != "" || r.SIDMould != "" {
			c.WithSID++
		}
	}
	return nil
}

const loadSQL = `\set ON_ERROR_STOP on
BEGIN;
\copy artists (id, name) FROM 'artists.csv' WITH (FORMAT csv, NULL '\N')
\copy labels (id, name) FROM 'labels.csv' WITH (FORMAT csv, NULL '\N')
\copy releases (id, discogs_id, master_id, title, artist_id, label_id, catno, country_market, year, kind) FROM 'releases.csv' WITH (FORMAT csv, NULL '\N')
\copy barcodes (release_id, barcode, valid_checksum) FROM 'barcodes.csv' WITH (FORMAT csv, NULL '\N')
\copy pressings (id, release_id, plant_id, sid_master, sid_mould, year_from, year_to) FROM 'pressings.csv' WITH (FORMAT csv, NULL '\N')
\copy matrix_templates (pressing_id, raw, normalized, pattern, variant) FROM 'matrix_templates.csv' WITH (FORMAT csv, NULL '\N')
\copy tracks (release_id, position, title, duration) FROM 'tracks.csv' WITH (FORMAT csv, NULL '\N')
SELECT setval(pg_get_serial_sequence('artists', 'id'), GREATEST((SELECT COALESCE(MAX(id), 1) FROM artists), 1));
SELECT setval(pg_get_serial_sequence('labels', 'id'), GREATEST((SELECT COALESCE(MAX(id), 1) FROM labels), 1));
SELECT setval(pg_get_serial_sequence('releases', 'id'), GREATEST((SELECT COALESCE(MAX(id), 1) FROM releases), 1));
SELECT setval(pg_get_serial_sequence('pressings', 'id'), GREATEST((SELECT COALESCE(MAX(id), 1) FROM pressings), 1));
COMMIT;
ANALYZE;
`
