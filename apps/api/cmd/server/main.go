package main

import (
	"database/sql"
	"log"
	"net/http"
	"os"
	"time"

	_ "github.com/lib/pq"

	"spectr/apps/api/internal/registry"
	"spectr/apps/api/internal/verdict"
	"spectr/packages/rules"
)

func main() {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		log.Fatal("DATABASE_URL is required, e.g. postgres://postgres:password@localhost:5432/spectr?sslmode=disable")
	}
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}

	set, err := rules.Load()
	if err != nil {
		log.Fatal(err)
	}
	engine, err := verdict.New(set)
	if err != nil {
		log.Fatal(err)
	}

	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(20)
	db.SetConnMaxLifetime(30 * time.Minute)
	if err := db.Ping(); err != nil {
		log.Fatalf("database: %v", err)
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           registry.NewStore(db, engine).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	log.Printf("spectr api listening on %s, rules %s", addr, set.Version)
	log.Fatal(srv.ListenAndServe())
}
