package router

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"my-finace-app-backend/internal/config"
	"my-finace-app-backend/internal/domain/account"
	"my-finace-app-backend/internal/domain/asset"
	"my-finace-app-backend/internal/domain/channel"
	"my-finace-app-backend/internal/domain/owner"
	"my-finace-app-backend/internal/domain/snapshot"
	"my-finace-app-backend/internal/infrastructure/database"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestStatisticsTopHoldingsOnlyConfirmedQueryUsesConfirmedSnapshot(t *testing.T) {
	db := newRouterIntegrationTestDB(t)
	scope := seedRouterAccountScope(t, db)
	stock := seedRouterStockAsset(t, db)
	confirmed := seedRouterSnapshot(t, db, "2026-03-31", "month_end", "confirmed", "1000.0000")
	seedRouterSnapshotHolding(t, db, confirmed.ID, scope.Account.ID, stock.ID, 101, "900.0000")
	estimated := seedRouterSnapshot(t, db, "2026-04-07", "weekly", "estimated", "2000.0000")
	seedRouterSnapshotHolding(t, db, estimated.ID, scope.Account.ID, stock.ID, 202, "1800.0000")

	gin.SetMode(gin.TestMode)
	engine := New(config.Config{}, db)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/statistics/top-holdings?only_confirmed=true&limit=1", nil)
	response := httptest.NewRecorder()

	engine.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var body struct {
		Data struct {
			Items []struct {
				HoldingID   uint64 `json:"holding_id"`
				MarketValue string `json:"market_value"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Data.Items) != 1 {
		t.Fatalf("top holding count = %d, want 1", len(body.Data.Items))
	}
	if body.Data.Items[0].HoldingID != 101 || body.Data.Items[0].MarketValue != "900.0000" {
		t.Fatalf("top holding = %+v, want confirmed snapshot holding", body.Data.Items[0])
	}
}

func TestStatisticsTopHoldingsWithoutSnapshotsReturnsEmptyResult(t *testing.T) {
	db := newRouterIntegrationTestDB(t)

	gin.SetMode(gin.TestMode)
	engine := New(config.Config{}, db)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/statistics/top-holdings?limit=5", nil)
	response := httptest.NewRecorder()

	engine.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var body struct {
		Code int `json:"code"`
		Data struct {
			Items []struct {
				HoldingID uint64 `json:"holding_id"`
			} `json:"items"`
			Total int64 `json:"total"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Code != 0 {
		t.Fatalf("code = %d, want 0; body = %s", body.Code, response.Body.String())
	}
	if len(body.Data.Items) != 0 || body.Data.Total != 0 {
		t.Fatalf("top holdings = %+v, want empty result", body.Data)
	}
}

func TestStatisticsTopHoldingsDefaultUsesBusinessSnapshotPriorityForSameDate(t *testing.T) {
	db := newRouterIntegrationTestDB(t)
	scope := seedRouterAccountScope(t, db)
	stock := seedRouterStockAsset(t, db)
	confirmed := seedRouterSnapshot(t, db, "2026-03-31", "month_end", "confirmed", "1000.0000")
	seedRouterSnapshotHolding(t, db, confirmed.ID, scope.Account.ID, stock.ID, 301, "900.0000")
	estimated := seedRouterSnapshot(t, db, "2026-03-31", "weekly", "estimated", "2000.0000")
	seedRouterSnapshotHolding(t, db, estimated.ID, scope.Account.ID, stock.ID, 302, "1800.0000")

	gin.SetMode(gin.TestMode)
	engine := New(config.Config{}, db)
	request := httptest.NewRequest(http.MethodGet, "/api/v1/statistics/top-holdings?limit=1", nil)
	response := httptest.NewRecorder()

	engine.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var body struct {
		Data struct {
			Items []struct {
				HoldingID   uint64 `json:"holding_id"`
				MarketValue string `json:"market_value"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(body.Data.Items) != 1 {
		t.Fatalf("top holding count = %d, want 1", len(body.Data.Items))
	}
	if body.Data.Items[0].HoldingID != 301 || body.Data.Items[0].MarketValue != "900.0000" {
		t.Fatalf("top holding = %+v, want same-date confirmed month-end snapshot holding", body.Data.Items[0])
	}
}

type routerAccountScope struct {
	Account account.Account
}

func newRouterIntegrationTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	adminDSN := os.Getenv("TEST_MYSQL_ADMIN_DSN")
	if adminDSN == "" {
		adminDSN = "root:myfinance_root@tcp(127.0.0.1:3306)/?parseTime=true&loc=Local"
	}
	admin, err := gorm.Open(mysql.Open(adminDSN), &gorm.Config{})
	if err != nil {
		t.Fatalf("connect mysql admin: %v", err)
	}
	dbName := fmt.Sprintf("finance_router_test_%d", time.Now().UnixNano())
	if err := admin.Exec("CREATE DATABASE `" + dbName + "` CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci").Error; err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		_ = admin.Exec("DROP DATABASE `" + dbName + "`").Error
		sqlDB, _ := admin.DB()
		if sqlDB != nil {
			_ = sqlDB.Close()
		}
	})

	testDSN := os.Getenv("TEST_MYSQL_DSN_PREFIX")
	if testDSN == "" {
		testDSN = "root:myfinance_root@tcp(127.0.0.1:3306)/"
	}
	db, err := gorm.Open(mysql.Open(testDSN+dbName+"?parseTime=true&loc=Local"), &gorm.Config{})
	if err != nil {
		t.Fatalf("connect mysql test database: %v", err)
	}
	if err := database.AutoMigrate(db); err != nil {
		t.Fatalf("auto migrate test database: %v", err)
	}
	t.Cleanup(func() {
		sqlDB, _ := db.DB()
		if sqlDB != nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func seedRouterAccountScope(t *testing.T, db *gorm.DB) routerAccountScope {
	t.Helper()
	ownerItem := owner.Owner{Name: "owner", Enabled: true}
	channelItem := channel.Channel{Name: "channel", ChannelType: "broker", Enabled: true}
	if err := db.Create(&ownerItem).Error; err != nil {
		t.Fatalf("seed owner: %v", err)
	}
	if err := db.Create(&channelItem).Error; err != nil {
		t.Fatalf("seed channel: %v", err)
	}
	accountItem := account.Account{OwnerID: ownerItem.ID, ChannelID: channelItem.ID, Name: "account", AccountType: "brokerage", Currency: "CNY", Status: "normal"}
	if err := db.Create(&accountItem).Error; err != nil {
		t.Fatalf("seed account: %v", err)
	}
	return routerAccountScope{Account: accountItem}
}

func seedRouterStockAsset(t *testing.T, db *gorm.DB) asset.Asset {
	t.Helper()
	code := fmt.Sprintf("ROUTERSTOCK%d", time.Now().UnixNano())
	item := asset.Asset{Name: "Stock", Code: &code, AssetClass: "stock", SubType: "stock", Market: "CN", Currency: "CNY", Status: "normal"}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed stock asset: %v", err)
	}
	return item
}

func seedRouterSnapshot(t *testing.T, db *gorm.DB, snapshotDate string, snapshotType string, status string, totalAssets string) snapshot.Snapshot {
	t.Helper()
	activeKey := snapshotDate + ":" + snapshotType
	item := snapshot.Snapshot{
		SnapshotDate: snapshotDate, SnapshotType: snapshotType, Status: status,
		ActiveKey: &activeKey, TotalAssets: totalAssets,
	}
	if status == "confirmed" {
		confirmedAt := time.Now()
		item.ConfirmedAt = &confirmedAt
	}
	if err := db.Create(&item).Error; err != nil {
		t.Fatalf("seed snapshot: %v", err)
	}
	return item
}

func seedRouterSnapshotHolding(t *testing.T, db *gorm.DB, snapshotID uint64, accountID uint64, assetID uint64, holdingID uint64, marketValue string) {
	t.Helper()
	if err := db.Create(&snapshot.SnapshotHolding{
		SnapshotID: snapshotID, AccountID: accountID, HoldingID: holdingID, AssetID: assetID,
		AccountName: "account", AssetName: "Stock", AssetClass: "stock", SubType: "stock",
		MarketValue: marketValue, ValuationSource: "manual",
	}).Error; err != nil {
		t.Fatalf("seed snapshot holding: %v", err)
	}
}
