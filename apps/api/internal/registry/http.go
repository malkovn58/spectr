package registry

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
)

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	var b errorBody
	b.Error.Code = code
	b.Error.Message = msg
	writeJSON(w, status, b)
}

func (s *Store) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/registry/search", s.handleSearch)
	mux.HandleFunc("GET /api/v1/registry/releases/{id}", s.handleRelease)
	mux.HandleFunc("GET /api/v1/registry/expected-matrices", s.handleExpected)
	return mux
}

func (s *Store) handleSearch(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query()
	limit := 0
	if v := p.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "limit must be a non-negative integer")
			return
		}
		limit = n
	}
	res, err := s.Search(r.Context(), Query{
		Matrix: p.Get("matrix"),
		EAN:    p.Get("ean"),
		CatNo:  p.Get("catno"),
		Artist: p.Get("artist"),
		Album:  p.Get("album"),
		SIDs:   p["sid"],
		Limit:  limit,
	})
	switch {
	case errors.Is(err, ErrNoKeys):
		writeError(w, http.StatusBadRequest, "MISSING_KEYS", "provide at least one of: matrix, ean, catno, artist, album")
	case err != nil:
		log.Printf("registry search: %v", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "search failed")
	default:
		if res.Candidates == nil {
			res.Candidates = []Candidate{}
		}
		writeJSON(w, http.StatusOK, res)
	}
}

func parseID(w http.ResponseWriter, raw string) (int64, bool) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "release id must be a positive integer")
		return 0, false
	}
	return id, true
}

func (s *Store) handleRelease(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.PathValue("id"))
	if !ok {
		return
	}
	d, err := s.Release(r.Context(), id)
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "RELEASE_NOT_FOUND", "release not found")
	case err != nil:
		log.Printf("registry release: %v", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "lookup failed")
	default:
		writeJSON(w, http.StatusOK, d)
	}
}

func (s *Store) handleExpected(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r.URL.Query().Get("release_id"))
	if !ok {
		return
	}
	t, err := s.ExpectedMatrices(r.Context(), id)
	if err != nil {
		log.Printf("registry expected: %v", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "lookup failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"release_id": id, "templates": t})
}
