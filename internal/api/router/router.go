package router

import (
	"my-finace-app-backend/internal/api/handler"
	"my-finace-app-backend/internal/application"
	"my-finace-app-backend/internal/config"
	"my-finace-app-backend/internal/repository"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func New(cfg config.Config, db *gorm.DB) *gin.Engine {
	if cfg.App.Env == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	engine := gin.New()
	engine.Use(gin.Logger(), gin.Recovery())
	_ = engine.SetTrustedProxies(nil)

	healthHandler := handler.NewHealthHandler(cfg, db)
	ownerRepo := repository.NewOwnerRepository(db)
	channelRepo := repository.NewChannelRepository(db)
	accountRepo := repository.NewAccountRepository(db)
	assetRepo := repository.NewAssetRepository(db)
	tagRepo := repository.NewTagRepository(db)
	holdingRepo := repository.NewHoldingRepository(db)
	priceQuoteRepo := repository.NewPriceQuoteRepository(db)
	setupRepo := repository.NewSetupRepository(db)
	transactionRepo := repository.NewTransactionRepository(db)
	correctionRepo := repository.NewCorrectionRepository(db)
	snapshotRepo := repository.NewSnapshotRepository(db)
	settlementRepo := repository.NewSettlementRepository(db)
	dashboardRepo := repository.NewDashboardRepository(db)
	diaryRepo := repository.NewDiaryRepository(db)

	ownerHandler := handler.NewOwnerHandler(application.NewOwnerService(ownerRepo))
	channelHandler := handler.NewChannelHandler(application.NewChannelService(channelRepo))
	accountHandler := handler.NewAccountHandler(application.NewAccountService(accountRepo, ownerRepo, channelRepo, assetRepo, holdingRepo, transactionRepo))
	assetHandler := handler.NewAssetHandler(application.NewAssetService(assetRepo))
	tagHandler := handler.NewTagHandler(application.NewTagService(tagRepo))
	holdingHandler := handler.NewHoldingHandler(application.NewHoldingService(holdingRepo, accountRepo, assetRepo, tagRepo, transactionRepo))
	priceQuoteHandler := handler.NewPriceQuoteHandler(application.NewPriceQuoteService(priceQuoteRepo, assetRepo, holdingRepo))
	quoteSyncHandler := handler.NewQuoteSyncHandler(application.NewQuoteSyncService(priceQuoteRepo, application.NewEastmoneyQuoteProvider()))
	setupHandler := handler.NewSetupHandler(application.NewSetupService(setupRepo))
	transactionHandler := handler.NewTransactionHandler(application.NewTransactionService(transactionRepo))
	correctionHandler := handler.NewCorrectionHandler(application.NewCorrectionService(correctionRepo))
	snapshotHandler := handler.NewSnapshotHandler(application.NewSnapshotService(snapshotRepo))
	settlementHandler := handler.NewSettlementHandler(application.NewSettlementService(settlementRepo))
	dashboardHandler := handler.NewDashboardHandler(application.NewDashboardService(dashboardRepo))
	diaryHandler := handler.NewDiaryHandler(application.NewDiaryService(diaryRepo, application.DiaryUploadConfig{
		UploadRoot:    "data/uploads/review-diaries",
		PublicBaseURL: "/uploads/review-diaries",
		MaxBytes:      10 * 1024 * 1024,
	}))

	engine.Static("/uploads", "data/uploads")

	api := engine.Group("/api/v1")
	{
		api.GET("/health", healthHandler.Check)

		api.GET("/owners", ownerHandler.List)
		api.POST("/owners", ownerHandler.Create)
		api.PUT("/owners/:id", ownerHandler.Update)
		api.POST("/owners/:id/disable", func(c *gin.Context) { ownerHandler.SetEnabled(c, false) })
		api.POST("/owners/:id/enable", func(c *gin.Context) { ownerHandler.SetEnabled(c, true) })

		api.GET("/channels", channelHandler.List)
		api.POST("/channels", channelHandler.Create)
		api.PUT("/channels/:id", channelHandler.Update)
		api.POST("/channels/:id/disable", func(c *gin.Context) { channelHandler.SetEnabled(c, false) })
		api.POST("/channels/:id/enable", func(c *gin.Context) { channelHandler.SetEnabled(c, true) })

		api.GET("/accounts", accountHandler.List)
		api.POST("/accounts", accountHandler.Create)
		api.GET("/accounts/:id", accountHandler.Get)
		api.PUT("/accounts/:id", accountHandler.Update)
		api.POST("/accounts/:id/disable", func(c *gin.Context) { accountHandler.SetStatus(c, "disabled") })
		api.POST("/accounts/:id/enable", func(c *gin.Context) { accountHandler.SetStatus(c, "normal") })

		api.GET("/assets", assetHandler.List)
		api.POST("/assets", assetHandler.Create)
		api.GET("/assets/:id", assetHandler.Get)
		api.PUT("/assets/:id", assetHandler.Update)
		api.POST("/assets/:id/disable", func(c *gin.Context) { assetHandler.SetStatus(c, "disabled") })
		api.POST("/assets/:id/enable", func(c *gin.Context) { assetHandler.SetStatus(c, "normal") })

		api.GET("/tags", tagHandler.List)
		api.POST("/tags", tagHandler.Create)
		api.PUT("/tags/:id", tagHandler.Update)
		api.POST("/tags/:id/disable", func(c *gin.Context) { tagHandler.SetEnabled(c, false) })
		api.POST("/tags/:id/enable", func(c *gin.Context) { tagHandler.SetEnabled(c, true) })

		api.GET("/holdings", holdingHandler.List)
		api.POST("/holdings", holdingHandler.Create)
		api.GET("/holdings/:id/performance", holdingHandler.Performance)
		api.GET("/holdings/:id", holdingHandler.Get)
		api.PUT("/holdings/:id", holdingHandler.Update)
		api.POST("/holdings/:id/clear", func(c *gin.Context) { holdingHandler.SetStatus(c, "cleared") })
		api.POST("/holdings/:id/archive", func(c *gin.Context) { holdingHandler.SetStatus(c, "archived") })
		api.POST("/holdings/:id/reactivate", func(c *gin.Context) { holdingHandler.SetStatus(c, "holding") })

		api.GET("/price-quotes", priceQuoteHandler.List)
		api.POST("/price-quotes", priceQuoteHandler.Create)
		api.POST("/quote-sync/run", quoteSyncHandler.Run)
		api.GET("/quote-sync/runs", quoteSyncHandler.ListRuns)
		api.GET("/quote-sync/runs/:id/items", quoteSyncHandler.ListRunItems)

		api.GET("/setup/batches/current", setupHandler.CurrentBatch)
		api.POST("/setup/batches/:batchId/accounts", setupHandler.CreateAccountItem)
		api.PUT("/setup/accounts/:itemId", setupHandler.UpdateAccountItem)
		api.POST("/setup/accounts/:itemId/remove", setupHandler.RemoveAccountItem)
		api.POST("/setup/accounts/:itemId/holdings", setupHandler.CreateInitialHolding)
		api.PUT("/setup/holdings/:holdingId", setupHandler.UpdateInitialHolding)
		api.POST("/setup/holdings/:holdingId/remove", setupHandler.RemoveInitialHolding)
		api.GET("/setup/batches/:batchId/report", setupHandler.Report)
		api.POST("/setup/batches/:batchId/confirm", setupHandler.Confirm)

		api.GET("/transactions", transactionHandler.ListTransactions)
		api.POST("/transactions", transactionHandler.CreateTransaction)
		api.GET("/transactions/:id", transactionHandler.GetTransaction)
		api.PUT("/transactions/:id", transactionHandler.UpdateTransaction)
		api.POST("/transactions/:id/void", transactionHandler.VoidTransaction)
		api.POST("/transactions/:id/review", dashboardHandler.ReviewTransaction)

		api.GET("/capital-flows", transactionHandler.ListCapitalFlows)
		api.POST("/capital-flows", transactionHandler.CreateCapitalFlow)
		api.GET("/capital-flows/:id", transactionHandler.GetCapitalFlow)
		api.POST("/capital-flows/:id/void", transactionHandler.VoidCapitalFlow)

		api.POST("/corrections/preview", correctionHandler.Preview)
		api.GET("/corrections", correctionHandler.List)
		api.POST("/corrections", correctionHandler.Create)
		api.GET("/corrections/:id", correctionHandler.Get)
		api.POST("/corrections/:id/void", correctionHandler.Void)

		api.GET("/audit-logs", correctionHandler.ListAuditLogs)
		api.GET("/audit-logs/:id", correctionHandler.GetAuditLog)

		api.POST("/snapshots/generate", snapshotHandler.Generate)
		api.GET("/snapshots", snapshotHandler.List)
		api.GET("/snapshots/:id", snapshotHandler.Get)
		api.POST("/snapshots/:id/confirm", snapshotHandler.Confirm)
		api.POST("/snapshots/:id/rebuild", snapshotHandler.Rebuild)
		api.POST("/snapshots/:id/invalidate", snapshotHandler.Invalidate)

		api.GET("/statistics/asset-series", snapshotHandler.AssetSeries)
		api.GET("/statistics/allocation", snapshotHandler.AssetAllocation)
		api.GET("/statistics/account-allocation", snapshotHandler.AccountAllocation)
		api.GET("/statistics/top-holdings", snapshotHandler.TopHoldings)

		api.GET("/equity-ledger", settlementHandler.ListEquityLedger)
		api.GET("/equity-ledger/balance", settlementHandler.EquityBalance)
		api.GET("/settlement-rules", settlementHandler.ListRules)
		api.PUT("/settlement-rules/:year", settlementHandler.UpsertRule)
		api.GET("/settlements/:year/trial", settlementHandler.Trial)
		api.POST("/settlements/:year/trial/recalculate", settlementHandler.RecalculateTrial)
		api.GET("/settlements/:year", settlementHandler.Detail)
		api.POST("/settlements/:year/confirm", settlementHandler.Confirm)
		api.POST("/settlements/:year/adjust", settlementHandler.Adjust)
		api.POST("/settlements/:year/void", settlementHandler.Void)

		api.GET("/dashboard/summary", dashboardHandler.Summary)
		api.GET("/dashboard/timeseries", dashboardHandler.Timeseries)
		api.GET("/dashboard/allocation", dashboardHandler.Allocation)
		api.GET("/dashboard/top-holdings", dashboardHandler.TopHoldings)
		api.GET("/dashboard/preferences", dashboardHandler.Preferences)
		api.PUT("/dashboard/preferences", dashboardHandler.SavePreferences)
		api.GET("/targets", dashboardHandler.ListTargets)
		api.POST("/targets", dashboardHandler.CreateTarget)
		api.PUT("/targets/:id", dashboardHandler.UpdateTarget)
		api.POST("/targets/:id/disable", func(c *gin.Context) { dashboardHandler.SetTargetEnabled(c, false) })
		api.POST("/targets/:id/enable", func(c *gin.Context) { dashboardHandler.SetTargetEnabled(c, true) })
		api.GET("/goals/ten-year-double", dashboardHandler.TenYearGoal)
		api.GET("/reviews/monthly/:period", dashboardHandler.MonthlyReview)
		api.POST("/reviews/monthly/:period", dashboardHandler.SaveMonthlyReview)

		api.GET("/review-diaries", diaryHandler.List)
		api.POST("/review-diaries", diaryHandler.Create)
		api.GET("/review-diaries/:id", diaryHandler.Get)
		api.PUT("/review-diaries/:id", diaryHandler.Update)
		api.POST("/review-diaries/:id/delete", diaryHandler.Delete)
		api.POST("/review-diaries/:id/attachments", diaryHandler.UploadAttachment)
		api.POST("/review-diary-attachments", diaryHandler.UploadTemporaryAttachment)
	}

	return engine
}
