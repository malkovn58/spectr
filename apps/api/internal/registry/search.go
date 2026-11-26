package registry

import (
	"context"
	"database/sql"
	"sort"
	"strconv"
	"strings"

	"github.com/lib/pq"

	"spectr/apps/api/internal/normalize"
	"spectr/apps/api/internal/verdict"
)

const (
	maxMatrixKeyLen = 48
	matrixRowLimit  = 1000
	catNoRowLimit   = 500
	barcodeRowLimit = 500
	textRowLimit    = 50
)

type Store struct {
	db     *sql.DB
	engine *verdict.Engine
}

func NewStore(db *sql.DB, engine *verdict.Engine) *Store {
	return &Store{db: db, engine: engine}
}

type acc struct {
	matrix      normalize.MatchKind
	matrixRef   string
	refReleases int
	ean         bool
	catno       bool
	sids        map[string]struct{}
}

func matrixSubstrings(key string, minLen int) []string {
	r := []rune(key)
	if len(r) == 0 {
		return nil
	}
	if len(r) > maxMatrixKeyLen {
		r = r[:maxMatrixKeyLen]
	}
	seen := map[string]struct{}{string(r): {}}
	for i := 0; i < len(r); i++ {
		for j := i + minLen; j <= len(r); j++ {
			seen[string(r[i:j])] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func eanVariants(code string) []string {
	out := []string{code}
	switch {
	case len(code) == 12:
		out = append(out, "0"+code)
	case len(code) == 13 && code[0] == '0':
		out = append(out, code[1:])
	}
	return out
}

func clampLimit(n int) int {
	switch {
	case n <= 0:
		return defaultLimit
	case n > maxLimit:
		return maxLimit
	}
	return n
}

func (s *Store) Search(ctx context.Context, q Query) (Result, error) {
	q.Limit = clampLimit(q.Limit)
	hasKeys := strings.TrimSpace(q.Matrix) != "" || strings.TrimSpace(q.EAN) != "" || strings.TrimSpace(q.CatNo) != ""
	hasText := strings.TrimSpace(q.Artist) != "" || strings.TrimSpace(q.Album) != ""
	switch {
	case hasKeys:
		return s.searchKeys(ctx, q)
	case hasText:
		return s.searchText(ctx, q)
	}
	return Result{}, ErrNoKeys
}

func (s *Store) searchKeys(ctx context.Context, q Query) (Result, error) {
	res := Result{Mode: "keys"}
	found := map[int64]*acc{}
	get := func(id int64) *acc {
		a, ok := found[id]
		if !ok {
			a = &acc{sids: map[string]struct{}{}}
			found[id] = a
		}
		return a
	}

	minPartial := s.engine.MatrixPartialMinLen()
	if key := normalize.CompareKey(q.Matrix); key != "" {
		rows, err := s.db.QueryContext(ctx, `
			SELECT p.release_id, m.raw, m.pattern
			FROM matrix_templates m
			JOIN pressings p ON p.id = m.pressing_id
			WHERE m.pattern = ANY($1)
			ORDER BY (m.pattern = $2) DESC, length(m.pattern) DESC
			LIMIT $3`, pq.Array(matrixSubstrings(key, minPartial)), key, matrixRowLimit)
		if err != nil {
			return res, err
		}
		type hit struct {
			id      int64
			raw     string
			pattern string
		}
		var hits []hit
		for rows.Next() {
			var h hit
			if err := rows.Scan(&h.id, &h.raw, &h.pattern); err != nil {
				rows.Close()
				return res, err
			}
			hits = append(hits, h)
		}
		shared := map[string]map[int64]struct{}{}
		for _, h := range hits {
			m := shared[h.pattern]
			if m == nil {
				m = map[int64]struct{}{}
				shared[h.pattern] = m
			}
			m[h.id] = struct{}{}
		}
		maxShared := s.engine.MatrixPartialMaxShared()
		for _, h := range hits {
			kind := normalize.MatchMatrix(q.Matrix, h.raw, minPartial)
			if kind != normalize.MatchExact && kind != normalize.MatchPartial {
				continue
			}
			n := len(shared[h.pattern])
			if kind == normalize.MatchPartial && n > maxShared {
				continue
			}
			a := get(h.id)
			if kind > a.matrix {
				a.matrix = kind
				a.matrixRef = h.raw
				a.refReleases = n
			}
		}
		if err := rows.Close(); err != nil {
			return res, err
		}
	}

	if strings.TrimSpace(q.EAN) != "" {
		code := normalize.EAN(q.EAN)
		if !normalize.EANChecksumValid(code) {
			res.EANInvalid = true
		} else {
			rows, err := s.db.QueryContext(ctx,
				`SELECT DISTINCT release_id FROM barcodes WHERE barcode = ANY($1) LIMIT $2`,
				pq.Array(eanVariants(code)), barcodeRowLimit)
			if err != nil {
				return res, err
			}
			for rows.Next() {
				var id int64
				if err := rows.Scan(&id); err != nil {
					rows.Close()
					return res, err
				}
				get(id).ean = true
			}
			if err := rows.Close(); err != nil {
				return res, err
			}
		}
	}

	if key := normalize.CatNo(q.CatNo); key != "" {
		rows, err := s.db.QueryContext(ctx, `
			SELECT id FROM releases
			WHERE upper(regexp_replace(catno, '[^A-Za-z0-9]', '', 'g')) = $1
			LIMIT $2`, key, catNoRowLimit)
		if err != nil {
			return res, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return res, err
			}
			get(id).catno = true
		}
		if err := rows.Close(); err != nil {
			return res, err
		}
	}

	if err := s.attachSIDs(ctx, q.SIDs, found); err != nil {
		return res, err
	}

	type scored struct {
		id    int64
		score int
		facts verdict.Facts
		sig   Signals
	}
	var list []scored
	for id, a := range found {
		f := verdict.Facts{
			MatrixMatch:  a.matrix,
			EANMatched:   a.ean,
			CatNoMatched: a.catno,
			SIDMatches:   len(a.sids),
		}
		score := s.engine.CandidateScore(f)
		if !s.engine.IsCandidate(score) {
			continue
		}
		list = append(list, scored{id: id, score: score, facts: f, sig: signalsOf(a)})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		return list[i].id < list[j].id
	})
	if len(list) > q.Limit {
		list = list[:q.Limit]
	}

	ids := make([]int64, len(list))
	for i, c := range list {
		ids[i] = c.id
	}
	info, err := s.releaseRows(ctx, ids)
	if err != nil {
		return res, err
	}
	res.Candidates = make([]Candidate, 0, len(list))
	for _, c := range list {
		cand := info[c.id]
		cand.Score = c.score
		cand.Signals = c.sig
		cand.Facts = c.facts
		cand.Facts.Year = cand.Year
		cand.Facts.MarketCountry = cand.Country
		res.Candidates = append(res.Candidates, cand)
	}
	return res, nil
}

func signalsOf(a *acc) Signals {
	m := "none"
	switch a.matrix {
	case normalize.MatchExact:
		m = "exact"
	case normalize.MatchPartial:
		m = "partial"
	}
	return Signals{Matrix: m, MatrixRef: a.matrixRef, MatrixRefReleases: a.refReleases, EAN: a.ean, CatNo: a.catno, SIDMatches: len(a.sids)}
}

func (s *Store) attachSIDs(ctx context.Context, raw []string, found map[int64]*acc) error {
	if len(found) == 0 || len(raw) == 0 {
		return nil
	}
	var sids []string
	for _, r := range raw {
		p := normalize.ParseSID(r)
		if p.Kind != normalize.SIDUnknown {
			sids = append(sids, "IFPI "+p.Code)
		}
	}
	if len(sids) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(found))
	for id := range found {
		ids = append(ids, id)
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT release_id, COALESCE(sid_master, ''), COALESCE(sid_mould, '')
		FROM pressings
		WHERE release_id = ANY($1) AND (sid_master = ANY($2) OR sid_mould = ANY($2))`,
		pq.Array(ids), pq.Array(sids))
	if err != nil {
		return err
	}
	defer rows.Close()
	want := map[string]struct{}{}
	for _, v := range sids {
		want[v] = struct{}{}
	}
	for rows.Next() {
		var id int64
		var master, mould string
		if err := rows.Scan(&id, &master, &mould); err != nil {
			return err
		}
		a := found[id]
		if _, ok := want[master]; ok {
			a.sids[master] = struct{}{}
		}
		if _, ok := want[mould]; ok {
			a.sids[mould] = struct{}{}
		}
	}
	return rows.Err()
}

func (s *Store) searchText(ctx context.Context, q Query) (Result, error) {
	res := Result{Mode: "text"}
	var where []string
	var args []any
	if a := strings.TrimSpace(q.Artist); a != "" {
		args = append(args, a)
		where = append(where, "lower(a.name) = lower($"+strconv.Itoa(len(args))+")")
	}
	if al := strings.TrimSpace(q.Album); al != "" {
		args = append(args, al)
		where = append(where, "r.search_vector @@ plainto_tsquery('simple', $"+strconv.Itoa(len(args))+")")
	}
	limit := q.Limit
	if limit > textRowLimit {
		limit = textRowLimit
	}
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id FROM releases r
		LEFT JOIN artists a ON a.id = r.artist_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY r.year NULLS LAST, r.id
		LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return res, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return res, err
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return res, err
	}
	info, err := s.releaseRows(ctx, ids)
	if err != nil {
		return res, err
	}
	res.Candidates = make([]Candidate, 0, len(ids))
	for _, id := range ids {
		c := info[id]
		c.Signals.Matrix = "none"
		res.Candidates = append(res.Candidates, c)
	}
	return res, nil
}

func (s *Store) releaseRows(ctx context.Context, ids []int64) (map[int64]Candidate, error) {
	out := make(map[int64]Candidate, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id, r.title, COALESCE(a.name, ''), COALESCE(l.name, ''), COALESCE(r.catno, ''),
		       COALESCE(r.country_market, ''), COALESCE(r.year, 0), COALESCE(r.kind, '')
		FROM releases r
		LEFT JOIN artists a ON a.id = r.artist_id
		LEFT JOIN labels l ON l.id = r.label_id
		WHERE r.id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c Candidate
		if err := rows.Scan(&c.ReleaseID, &c.Title, &c.Artist, &c.Label, &c.CatNo, &c.Country, &c.Year, &c.Kind); err != nil {
			return nil, err
		}
		out[c.ReleaseID] = c
	}
	return out, rows.Err()
}

func (s *Store) Release(ctx context.Context, id int64) (ReleaseDetail, error) {
	var d ReleaseDetail
	err := s.db.QueryRowContext(ctx, `
		SELECT r.id, r.discogs_id, r.title, COALESCE(a.name, ''), COALESCE(l.name, ''), COALESCE(r.catno, ''),
		       COALESCE(r.country_market, ''), COALESCE(r.year, 0), COALESCE(r.kind, '')
		FROM releases r
		LEFT JOIN artists a ON a.id = r.artist_id
		LEFT JOIN labels l ON l.id = r.label_id
		WHERE r.id = $1`, id).Scan(&d.ReleaseID, &d.DiscogsID, &d.Title, &d.Artist, &d.Label, &d.CatNo, &d.Country, &d.Year, &d.Kind)
	if err == sql.ErrNoRows {
		return d, ErrNotFound
	}
	if err != nil {
		return d, err
	}

	d.Barcodes = []Barcode{}
	brows, err := s.db.QueryContext(ctx, `SELECT barcode, valid_checksum FROM barcodes WHERE release_id = $1 ORDER BY barcode`, id)
	if err != nil {
		return d, err
	}
	for brows.Next() {
		var b Barcode
		if err := brows.Scan(&b.Value, &b.ValidChecksum); err != nil {
			brows.Close()
			return d, err
		}
		d.Barcodes = append(d.Barcodes, b)
	}
	if err := brows.Close(); err != nil {
		return d, err
	}

	d.Tracks = []Track{}
	trows, err := s.db.QueryContext(ctx, `
		SELECT position, title, COALESCE(duration, 0) FROM tracks
		WHERE release_id = $1 ORDER BY length(position), position`, id)
	if err != nil {
		return d, err
	}
	for trows.Next() {
		var t Track
		if err := trows.Scan(&t.Position, &t.Title, &t.Duration); err != nil {
			trows.Close()
			return d, err
		}
		d.Tracks = append(d.Tracks, t)
	}
	if err := trows.Close(); err != nil {
		return d, err
	}

	d.Pressings = []Pressing{}
	prows, err := s.db.QueryContext(ctx, `
		SELECT id, COALESCE(sid_master, ''), COALESCE(sid_mould, '') FROM pressings WHERE release_id = $1 ORDER BY id`, id)
	if err != nil {
		return d, err
	}
	idx := map[int64]int{}
	for prows.Next() {
		var p Pressing
		if err := prows.Scan(&p.ID, &p.SIDMaster, &p.SIDMould); err != nil {
			prows.Close()
			return d, err
		}
		p.Matrices = []Template{}
		idx[p.ID] = len(d.Pressings)
		d.Pressings = append(d.Pressings, p)
	}
	if err := prows.Close(); err != nil {
		return d, err
	}
	templates, err := s.ExpectedMatrices(ctx, id)
	if err != nil {
		return d, err
	}
	for _, t := range templates {
		if i, ok := idx[t.PressingID]; ok {
			d.Pressings[i].Matrices = append(d.Pressings[i].Matrices, t)
		}
	}
	return d, nil
}

func (s *Store) ExpectedMatrices(ctx context.Context, releaseID int64) ([]Template, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT p.id, m.raw, m.normalized, COALESCE(m.pattern, ''), COALESCE(m.variant, '')
		FROM matrix_templates m
		JOIN pressings p ON p.id = m.pressing_id
		WHERE p.release_id = $1
		ORDER BY p.id, m.id`, releaseID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Template{}
	for rows.Next() {
		var t Template
		if err := rows.Scan(&t.PressingID, &t.Raw, &t.Normalized, &t.Pattern, &t.Variant); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
