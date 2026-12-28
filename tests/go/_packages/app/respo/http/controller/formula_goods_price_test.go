package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/golobby/container/v3"
	"github.com/spf13/viper"
	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newFeeSaver(t *testing.T) func(string, float64) *entity.Formula {
	t.Helper()
	root := t.TempDir()
	db, err := gorm.Open(sqlite.Open(filepath.Join(root, "test.db")), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	oldQ, oldConfig, oldContainer := *dao.Q, facade.Config, facade.Container
	dao.SetDefault(db)
	facade.Config, facade.Container = viper.New(), container.New()
	facade.Config.Set("setting.depot.storage.local.path", root)
	t.Cleanup(func() {
		*dao.Q, facade.Config, facade.Container = oldQ, oldConfig, oldContainer
		_ = sqlDB.Close()
	})
	if err := db.AutoMigrate(&entity.Formula{}, &entity.Version{}, &entity.Tag{}, &entity.TagFormula{}); err != nil {
		t.Fatal(err)
	}
	if err := formulalogic.RegisterDepot(); err != nil {
		t.Fatal(err)
	}
	app := &entity.Formula{ID: 1, UserID: 7, Name: "demo", Title: "Demo", Status: 2, VersionLatestID: 1, InstallServiceFee: 10}
	version := &entity.Version{ID: 1, FormulaID: 1, Name: "1.0.0", PublishStatus: 2}
	for _, value := range []any{app, version} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Local fixtures keep GetFormula from contacting a real OCI registry.
	for name, content := range map[string]string{
		"Formula/demo/1/files/manifest.yaml": "application:\n  identifie: demo\n  name: Demo\n",
		"Formula/demo/files/README.md":       "demo",
		"icon/demo.icon.jpg":                 "fixture",
	} {
		filename := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filename, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return func(body string, wantFee float64) *entity.Formula {
		t.Helper()
		response := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(response)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/zpk/respo/goods/set-service-fee", bytes.NewBufferString(body))
		ctx.Request.Header.Set("Content-Type", "application/json")
		ctx.Set("user", &entity.RegistryUser{ID: 7})
		(FormulaGoods{}).SetServiceFee(ctx)
		if response.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
		}
		stored, err := dao.Q.Formula.Where(dao.Q.Formula.ID.Eq(app.ID)).First()
		if err != nil || stored.InstallServiceFee != wantFee {
			t.Fatalf("stored price = %v, err = %v, want %v", stored, err, wantFee)
		}
		return stored
	}
}

func TestSetServiceFeeSavesZeroPrice(t *testing.T) {
	setFee := newFeeSaver(t)
	setFee(`{"identifie":"demo","service_fee":0}`, 0)
	setFee(`{"identifie":"demo","service_fee":20}`, 20)
	setFee(`{"identifie":"demo","service_fee":0}`, 0)
}

func TestSetServiceFeeStableIDs(t *testing.T) {
	setFee := newFeeSaver(t)
	setFee(`{"identifie":"demo","enable_service_package_fee":true,
			"service_packages":[{"month":6},{"month":12}],
			"version_prices":[{"version":2},{"version":3}]}`, 0)
	stored := setFee(`{"identifie":"demo","enable_service_package_fee":true,
			"service_packages":[{"id":2,"month":12},{"month":24}],
			"version_prices":[{"id":2,"version":3},{"version":4}]}`, 0)
	p, v := stored.ServicePackages.List, stored.VersionPrices.List
	if len(p) != 2 || p[0].Id != 2 || p[1].Id != 3 || len(v) != 2 || v[0].Id != 2 || v[1].Id != 3 {
		t.Fatalf("delete and append: packages=%+v versions=%+v", p, v)
	}
	stored = setFee(`{"identifie":"demo","enable_service_package_fee":true,
			"service_packages":[{"month":36},{"id":2,"month":12},{"id":2,"month":24}],
			"version_prices":[{"id":2,"version":3},{"id":2,"version":4},{"id":7,"version":5}]}`, 0)
	p, v = stored.ServicePackages.List, stored.VersionPrices.List
	if len(p) != 3 || p[0].Id != 4 || p[1].Id != 2 || p[2].Id != 5 ||
		len(v) != 3 || v[0].Id != 2 || v[1].Id != 8 || v[2].Id != 7 {
		t.Fatalf("repair: packages=%+v versions=%+v", p, v)
	}
}
