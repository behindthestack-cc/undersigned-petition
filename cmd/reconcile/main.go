package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"petition/internal/store"
)

func main() {
	fix := flag.Bool("fix", false, "repair mismatched confirmed_count values")
	flag.Parse()

	dsn := os.Getenv("DB_PATH")
	if dsn == "" {
		dsn = "petition.db"
	}
	if len(flag.Args()) > 0 {
		dsn = flag.Arg(0)
	}

	db, err := store.Open(dsn)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()

	if err := store.Migrate(db); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	clock := wallClock{}
	if err := store.Seed(db, clock); err != nil {
		log.Fatalf("seed: %v", err)
	}

	ps := store.NewPetitionStore(db)

	results, err := ps.VerifyConfirmedCount()
	if err != nil {
		log.Fatalf("verify: %v", err)
	}

	for _, r := range results {
		mark := "✓"
		if r.Delta != 0 {
			mark = "✗"
		}
		fmt.Printf("petition %d: cached=%d actual=%d delta=%d %s\n", r.PetitionID, r.Cached, r.Actual, r.Delta, mark)
	}

	if *fix {
		actor := fmt.Sprintf("reconcile/%s", hostname())
		if err := ps.RepairConfirmedCount(actor, clock.Now()); err != nil {
			log.Fatalf("repair: %v", err)
		}
		fmt.Println("repair complete")
	}
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }

func hostname() string {
	h, err := os.Hostname()
	if err != nil {
		return "unknown"
	}
	return h
}
