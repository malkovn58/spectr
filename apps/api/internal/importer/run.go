package importer

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"hash"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

type Config struct {
	Input        string
	OutDir       string
	Limit        int64
	Workers      int
	ChecksumFile string
	Progress     io.Writer
}

type Stats struct {
	Scanned         int64  `json:"scanned_releases"`
	SkippedNotCD    int64  `json:"skipped_not_cd"`
	SkippedStatus   int64  `json:"skipped_status"`
	ParseErrors     int64  `json:"parse_errors"`
	Releases        int64  `json:"releases_written"`
	Artists         int64  `json:"artists_written"`
	Labels          int64  `json:"labels_written"`
	Barcodes        int64  `json:"barcodes_written"`
	InvalidBarcodes int64  `json:"barcodes_invalid_checksum"`
	Pressings       int64  `json:"pressings_written"`
	Matrices        int64  `json:"matrices_written"`
	Tracks          int64  `json:"tracks_written"`
	WithMatrix      int64  `json:"releases_with_matrix"`
	WithSID         int64  `json:"releases_with_sid"`
	WithBarcode     int64  `json:"releases_with_barcode"`
	Checksum        string `json:"checksum"`
	Limited         bool   `json:"limited"`
	Elapsed         string `json:"elapsed"`
}

type countReader struct {
	r io.Reader
	n atomic.Int64
}

func (c *countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n.Add(int64(n))
	return n, err
}

func newHasher(hexLen int) hash.Hash {
	switch hexLen {
	case 64:
		return sha256.New()
	case 40:
		return sha1.New()
	case 32:
		return md5.New()
	}
	return nil
}

func expectedChecksum(file, name string) (string, hash.Hash, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", nil, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		if strings.TrimPrefix(fields[len(fields)-1], "*") == name {
			h := newHasher(len(fields[0]))
			if h == nil {
				return "", nil, fmt.Errorf("checksum: unsupported hash length %d", len(fields[0]))
			}
			return strings.ToLower(fields[0]), h, nil
		}
	}
	return "", nil, fmt.Errorf("checksum: %s not listed in %s", name, file)
}

func sanitize(b []byte) []byte {
	if !utf8.Valid(b) {
		b = bytes.ToValidUTF8(b, []byte("?"))
	}
	for i, c := range b {
		if c < 0x20 && c != '\t' && c != '\n' && c != '\r' {
			b[i] = ' '
		}
	}
	return b
}

func Run(cfg Config) (Stats, error) {
	start := time.Now()
	var st Stats

	if cfg.Workers <= 0 {
		cfg.Workers = runtime.NumCPU()
	}
	progress := cfg.Progress
	if progress == nil {
		progress = io.Discard
	}

	f, err := os.Open(cfg.Input)
	if err != nil {
		return st, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return st, err
	}

	cr := &countReader{r: f}
	var src io.Reader = cr
	var wantSum string
	var hasher hash.Hash
	if cfg.ChecksumFile != "" {
		wantSum, hasher, err = expectedChecksum(cfg.ChecksumFile, filepath.Base(cfg.Input))
		if err != nil {
			return st, err
		}
		src = io.TeeReader(cr, hasher)
	}

	br := bufio.NewReaderSize(src, 1<<20)
	var xmlSrc io.Reader = br
	if magic, _ := br.Peek(2); len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return st, err
		}
		defer gz.Close()
		xmlSrc = gz
	}

	sk, err := openSink(cfg.OutDir)
	if err != nil {
		return st, err
	}

	jobs := make(chan []byte, cfg.Workers*8)
	results := make(chan Record, cfg.Workers*8)

	var parseErrors, skippedStatus, skippedOther atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < cfg.Workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for chunk := range jobs {
				var x xmlRelease
				if err := xml.Unmarshal(sanitize(chunk), &x); err != nil {
					parseErrors.Add(1)
					continue
				}
				if x.Status != "" && x.Status != "Accepted" {
					skippedStatus.Add(1)
					continue
				}
				rec, ok := Convert(&x)
				if !ok {
					skippedOther.Add(1)
					continue
				}
				results <- rec
			}
		}()
	}

	var c counts
	var writeErr error
	writerDone := make(chan struct{})
	go func() {
		defer close(writerDone)
		for rec := range results {
			if writeErr != nil {
				continue
			}
			if err := sk.write(rec, &c); err != nil {
				writeErr = err
			}
		}
	}()

	sc := bufio.NewScanner(xmlSrc)
	sc.Buffer(make([]byte, 1<<20), 256<<20)
	sc.Split(splitRelease)

	var sent int64
	for sc.Scan() {
		st.Scanned++
		tok := sc.Bytes()
		if !bytes.Contains(tok, cdMarker) {
			st.SkippedNotCD++
		} else {
			jobs <- append([]byte(nil), tok...)
			sent++
			if cfg.Limit > 0 && sent >= cfg.Limit {
				st.Limited = true
				break
			}
		}
		if st.Scanned%200000 == 0 {
			pct := 0.0
			if info.Size() > 0 {
				pct = float64(cr.n.Load()) / float64(info.Size()) * 100
			}
			fmt.Fprintf(progress, "scanned %d, cd candidates %d, %.1f%% of file, %s\n", st.Scanned, sent, pct, time.Since(start).Round(time.Second))
		}
	}
	scanErr := sc.Err()
	close(jobs)
	wg.Wait()
	close(results)
	<-writerDone

	closeErr := sk.closeAll()

	st.ParseErrors = parseErrors.Load()
	st.SkippedStatus = skippedStatus.Load()
	st.SkippedNotCD += skippedOther.Load()
	st.Releases, st.Artists, st.Labels = c.Releases, c.Artists, c.Labels
	st.Barcodes, st.InvalidBarcodes, st.Pressings = c.Barcodes, c.InvalidBarcodes, c.Pressings
	st.Matrices, st.Tracks = c.Matrices, c.Tracks
	st.WithMatrix, st.WithSID, st.WithBarcode = c.WithMatrix, c.WithSID, c.WithBarcode

	switch {
	case hasher == nil:
		st.Checksum = "not checked"
	case st.Limited:
		st.Checksum = "not checked (limited run)"
	default:
		io.Copy(io.Discard, src)
		got := hex.EncodeToString(hasher.Sum(nil))
		if got != wantSum {
			st.Checksum = "MISMATCH"
			st.Elapsed = time.Since(start).Round(time.Millisecond).String()
			return st, fmt.Errorf("checksum mismatch: want %s, got %s", wantSum, got)
		}
		st.Checksum = "ok"
	}
	st.Elapsed = time.Since(start).Round(time.Millisecond).String()

	if scanErr != nil {
		return st, scanErr
	}
	if writeErr != nil {
		return st, writeErr
	}
	if closeErr != nil {
		return st, closeErr
	}
	if err := os.WriteFile(filepath.Join(cfg.OutDir, "load.sql"), []byte(loadSQL), 0o644); err != nil {
		return st, err
	}
	js, _ := json.MarshalIndent(st, "", "  ")
	if err := os.WriteFile(filepath.Join(cfg.OutDir, "stats.json"), js, 0o644); err != nil {
		return st, err
	}
	return st, nil
}
