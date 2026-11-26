package registry

import (
	"errors"

	"spectr/apps/api/internal/verdict"
)

var (
	ErrNotFound = errors.New("registry: not found")
	ErrNoKeys   = errors.New("registry: no search keys")
)

const (
	defaultLimit = 10
	maxLimit     = 50
)

type Query struct {
	Matrix string
	EAN    string
	CatNo  string
	Artist string
	Album  string
	SIDs   []string
	Limit  int
}

type Signals struct {
	Matrix            string `json:"matrix"`
	MatrixRef         string `json:"matrix_ref,omitempty"`
	MatrixRefReleases int    `json:"matrix_ref_releases,omitempty"`
	EAN               bool   `json:"ean"`
	CatNo             bool   `json:"catno"`
	SIDMatches        int    `json:"sid_matches"`
}

type Candidate struct {
	ReleaseID int64         `json:"release_id"`
	Title     string        `json:"title"`
	Artist    string        `json:"artist"`
	Label     string        `json:"label"`
	CatNo     string        `json:"catno"`
	Country   string        `json:"country"`
	Year      int           `json:"year"`
	Kind      string        `json:"kind"`
	Score     int           `json:"score"`
	Signals   Signals       `json:"signals"`
	Facts     verdict.Facts `json:"-"`
}

type Result struct {
	Mode       string      `json:"mode"`
	EANInvalid bool        `json:"ean_invalid"`
	Candidates []Candidate `json:"candidates"`
}

type Template struct {
	PressingID int64  `json:"pressing_id"`
	Raw        string `json:"raw"`
	Normalized string `json:"normalized"`
	Pattern    string `json:"pattern"`
	Variant    string `json:"variant"`
}

type Track struct {
	Position string `json:"position"`
	Title    string `json:"title"`
	Duration int    `json:"duration_seconds"`
}

type Pressing struct {
	ID        int64      `json:"id"`
	SIDMaster string     `json:"sid_master"`
	SIDMould  string     `json:"sid_mould"`
	Matrices  []Template `json:"matrices"`
}

type Barcode struct {
	Value         string `json:"value"`
	ValidChecksum bool   `json:"valid_checksum"`
}

type ReleaseDetail struct {
	ReleaseID int64      `json:"release_id"`
	DiscogsID int64      `json:"discogs_id"`
	Title     string     `json:"title"`
	Artist    string     `json:"artist"`
	Label     string     `json:"label"`
	CatNo     string     `json:"catno"`
	Country   string     `json:"country"`
	Year      int        `json:"year"`
	Kind      string     `json:"kind"`
	Barcodes  []Barcode  `json:"barcodes"`
	Pressings []Pressing `json:"pressings"`
	Tracks    []Track    `json:"tracks"`
}
