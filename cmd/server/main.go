package main

import (
	"log"

	"my-finace-app-backend/internal/api/router"
	"my-finace-app-backend/internal/config"
	"my-finace-app-backend/internal/infrastructure/database"
	"my-finace-app-backend/internal/infrastructure/seed"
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

	engine := router.New(cfg, db)
	if err := engine.Run(cfg.HTTP.Addr()); err != nil {
		log.Fatalf("start server: %v", err)
	}
}
