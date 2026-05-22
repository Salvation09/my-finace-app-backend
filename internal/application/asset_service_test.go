package application

import "testing"

func TestSystemCashAssetCannotBeManagedThroughAssetCRUD(t *testing.T) {
	code := "CASH"

	err := ensureNotSystemCashAsset("system", &code, "asset")

	if err == nil {
		t.Fatalf("system cash asset should be protected from asset CRUD")
	}
}
