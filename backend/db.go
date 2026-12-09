package main

// Koneksi Postgres + migrasi. Migrasi disimpan sebagai file SQL di
// migrations/ dan dijalankan otomatis saat server start (CREATE TABLE
// IF NOT EXISTS, jadi aman dijalankan berulang kali).

import (
	"database/sql"
	"embed"
	"log"

	_ "github.com/lib/pq"
)

//go:embed migrations/*.sql
var migrations embed.FS

func openDB(dsn string) *sql.DB {
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		log.Fatalf("buka postgres: %v", err)
	}
	if err := db.Ping(); err != nil {
		log.Fatalf("ping postgres: %v", err)
	}
	return db
}

func migrate(db *sql.DB) {
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		log.Fatalf("baca folder migrasi: %v", err)
	}
	for _, e := range entries {
		b, err := migrations.ReadFile("migrations/" + e.Name())
		if err != nil {
			log.Fatalf("baca migrasi %s: %v", e.Name(), err)
		}
		if _, err := db.Exec(string(b)); err != nil {
			log.Fatalf("migrasi %s: %v", e.Name(), err)
		}
	}
	log.Println("migrasi OK")
}
