package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"spectr/apps/api/internal/importer"
)

func main() {
	in := flag.String("in", "", "path to discogs_*_releases.xml.gz")
	out := flag.String("out", "out", "output directory for CSV files and load.sql")
	limit := flag.Int64("limit", 0, "stop after this many CD releases (0 = whole file)")
	workers := flag.Int("workers", 0, "parser workers (0 = number of CPUs)")
	checksum := flag.String("checksum", "", "path to discogs_*_CHECKSUM.txt (default: found next to the input file)")
	flag.Parse()

	if *in == "" {
		fmt.Fprintln(os.Stderr, "usage: importer -in discogs_YYYYMMDD_releases.xml.gz [-out dir] [-limit N] [-checksum file]")
		os.Exit(2)
	}

	sum := *checksum
	if sum == "" {
		guess := filepath.Join(filepath.Dir(*in), strings.Replace(filepath.Base(*in), "_releases.xml.gz", "_CHECKSUM.txt", 1))
		if _, err := os.Stat(guess); err == nil {
			sum = guess
		}
	}

	st, err := importer.Run(importer.Config{
		Input:        *in,
		OutDir:       *out,
		Limit:        *limit,
		Workers:      *workers,
		ChecksumFile: sum,
		Progress:     os.Stderr,
	})
	js, _ := json.MarshalIndent(st, "", "  ")
	fmt.Println(string(js))
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
