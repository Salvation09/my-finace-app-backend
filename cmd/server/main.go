package main

import (
	"context"
	"log"
	"time"

	"my-finace-app-backend/internal/api/router"
	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/config"
	"my-finace-app-backend/internal/infrastructure/database"
	"my-finace-app-backend/internal/infrastructure/seed"
	"my-finace-app-backend/internal/repository"
)

func main() {
	cfg := config.Load()

	db, err := database.Open(cfg.Database)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}

	if err := database.AutoMigrate(db); err != nil {
		log.Fatalf("run migrations: %v", err)
	}

	if err := seed.Apply(db); err != nil {
		log.Fatalf("apply seed data: %v", err)
	}

	if cfg.QuoteSync.Enabled {
		location, err := time.LoadLocation("Asia/Shanghai")
		if err != nil {
			location = time.Local
		}
		quoteSyncService := application.NewQuoteSyncService(
			repository.NewPriceQuoteRepository(db),
			application.NewEastmoneyQuoteProvider(),
		)
		application.StartQuoteSyncScheduler(context.Background(), quoteSyncService, application.QuoteSyncSchedule{
			Times: cfg.QuoteSync.ScheduleTimes,
		}, location)
		log.Printf("quote sync scheduler enabled: %v", cfg.QuoteSync.ScheduleTimes)
	}

	engine := router.New(cfg, db)
	if err := engine.Run(cfg.HTTP.Addr()); err != nil {
		log.Fatalf("start server: %v", err)
	}
}
