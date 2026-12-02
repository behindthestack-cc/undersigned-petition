package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/joho/godotenv"

	"petition/internal/mailer"
	"petition/internal/service"
	"petition/internal/store"
	"petition/internal/uploads"
	"petition/internal/web"
	"petition/internal/web/i18n"
	"petition/internal/worker"
)

func main() {
	sub := ""
	if len(os.Args) > 1 {
		sub = os.Args[1]
	}

	switch sub {
	case "", "serve":
		cmdServe()
	case "migrate":
		cmdMigrate()
	case "gc-uploads":
		cmdGCUploads()
	default:
		fmt.Fprintf(os.Stderr, "Usage: %s [serve|migrate|gc-uploads]\n", os.Args[0])
		os.Exit(2)
	}
}

// bootstrap loads the environment, opens the database, runs migrations and
// seeds the base data. Both serve and migrate go through this so neither
// can run against an unmigrated database.
func bootstrap() (*sql.DB, wallClock) {
	_ = godotenv.Load()

	dsn := os.Getenv("DB_PATH")
	if dsn == "" {
		dsn = "petition.db"
	}

	db, err := store.Open(dsn)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}

	if err := store.Migrate(db); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	clock := wallClock{}
	if err := store.Seed(db, clock); err != nil {
		log.Fatalf("seed: %v", err)
	}

	return db, clock
}

func cmdServe() {
	db, clock := bootstrap()
	defer db.Close()

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}

	csrfKey := csrfKeyFromEnv()

	if adminEmail := os.Getenv("ADMIN_EMAIL"); adminEmail != "" {
		adminHash := os.Getenv("ADMIN_PASSWORD_HASH")
		if adminHash == "" {
			log.Fatal("ADMIN_EMAIL set but ADMIN_PASSWORD_HASH is empty")
		}
		if err := store.SeedAdmin(db, adminEmail, adminHash, clock.Now()); err != nil {
			log.Fatalf("seed admin: %v", err)
		}
	}

	petitionStore := store.NewPetitionStore(db)
	svc := service.NewPetitionService(petitionStore, clock)
	signingSvc := service.NewSigningService(petitionStore, clock)
	confirmationSvc := service.NewConfirmationService(petitionStore, clock)
	withdrawalSvc := service.NewWithdrawalService(petitionStore, clock)
	adminSvc := service.NewAdminService(petitionStore, clock)
	reviewSvc := service.NewReviewService(petitionStore, clock)
	moderationSvc := service.NewModerationService(petitionStore, clock)
	bypassSvc := service.NewBypassService(petitionStore, clock)
	articleSvc := service.NewArticleService(petitionStore, clock)
	purgeSvc := service.NewPurgeService(petitionStore, clock)
	settingsSvc := service.NewSettingsService(petitionStore, clock)

	siteURL := os.Getenv("SITE_URL")

	cat := i18n.NewCatalog()
	emailRenderer := func(locale, key string, data ...any) string {
		return cat.NewLoc(locale).T(key, data...)
	}

	mailerImpl, err := mailer.Select(siteURL, emailRenderer)
	if err != nil {
		log.Fatalf("mailer: %v", err)
	}

	w := worker.NewEmailWorker(petitionStore, mailerImpl, clock, 5*time.Second)
	go w.Run(context.Background())

	devMode := os.Getenv("APP_ENV") == "development"

	handler := web.NewHandler(db, svc, signingSvc, confirmationSvc, adminSvc, withdrawalSvc, reviewSvc, moderationSvc, bypassSvc, articleSvc, purgeSvc, settingsSvc, csrfKey, clock, web.DefaultRateLimitConfig(), siteURL, devMode)

	log.Printf("listening on %s", addr)
	if err := http.ListenAndServe(addr, handler); err != nil {
		log.Fatalf("serve: %v", err)
	}
}

func cmdMigrate() {
	db, _ := bootstrap()
	db.Close()
}

func csrfKeyFromEnv() []byte {
	if s := os.Getenv("CSRF_KEY"); s != "" {
		return []byte(s)
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatalf("generate csrf key: %v", err)
	}
	return b
}

func cmdGCUploads() {
	fs := flag.NewFlagSet("gc-uploads", flag.ExitOnError)
	apply := fs.Bool("apply", false, "delete orphaned files (dry-run by default)")
	uploadDir := fs.String("upload-dir", uploads.DefaultDir, "upload directory to sweep")
	fs.Parse(os.Args[2:])

	db, _ := bootstrap()
	defer db.Close()

	absDir, err := filepath.Abs(*uploadDir)
	if err != nil {
		log.Fatalf("resolve upload dir: %v", err)
	}

	refs, err := store.ImageReferences(db)
	if err != nil {
		log.Fatalf("gc-uploads: %v", err)
	}

	orphans, err := uploads.New(absDir).Sweep(refs, time.Now(), !*apply)
	if err != nil {
		log.Fatalf("gc-uploads: %v", err)
	}

	if len(orphans) == 0 {
		fmt.Println("no orphaned uploads found")
		return
	}

	mode := "dry-run"
	if *apply {
		mode = "apply"
	}
	fmt.Printf("gc-uploads (%s): %d orphaned file(s)\n", mode, len(orphans))
	for _, name := range orphans {
		fmt.Println("  " + name)
	}
}

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now() }
