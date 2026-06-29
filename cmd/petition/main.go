package main

import (
	"log"
	"net/http"
	"os"
	"time"

	"petition/internal/service"
	"petition/internal/store"
	"petition/internal/web"
)

func main() {
	dsn := os.Getenv("DB_PATH")
	if dsn == "" {
		dsn = "petition.db"
	}
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}

	db, err := store.Open(dsn)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()

	if err := store.Migrate(db); err != nil {
		log.Fatalf("migrate: %v", err)
	}
	if err := store.Seed(db, wallClock{}); err != nil {
		log.Fatalf("seed: %v", err)
	}

	petitionStore := store.NewPetitionStore(db)
	svc := service.NewPetitionService(petitionStore)
	handler := web.NewHandler(svc)

	log.Printf("listening on %s", addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatalf("serve: %v", err)
	}
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }
