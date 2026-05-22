package router

import (
	"testing"

	"my-finace-app-backend/internal/config"

	"github.com/gin-gonic/gin"
)

func TestRouterExposesSettlementVoidEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)

	engine := New(config.Config{}, nil)

	for _, route := range engine.Routes() {
		if route.Method == "POST" && route.Path == "/api/v1/settlements/:year/void" {
			return
		}
	}
	t.Fatalf("POST /api/v1/settlements/:year/void route is not registered")
}

func TestRouterExposesSnapshotInvalidateEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)

	engine := New(config.Config{}, nil)

	for _, route := range engine.Routes() {
		if route.Method == "POST" && route.Path == "/api/v1/snapshots/:id/invalidate" {
			return
		}
	}
	t.Fatalf("POST /api/v1/snapshots/:id/invalidate route is not registered")
}
