package controller

import (
	"bytes"
	"encoding/json"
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

func setupFormulaController(t *testing.T) (string, *gorm.DB) {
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
	oldQuery, oldConfig, oldContainer := *dao.Q, facade.Config, facade.Container
	dao.SetDefault(db)
	facade.Config, facade.Container = viper.New(), container.New()
	facade.Config.Set("setting.depot.storage.local.path", root)
	t.Cleanup(func() {
		*dao.Q, facade.Config, facade.Container = oldQuery, oldConfig, oldContainer
		_ = sqlDB.Close()
	})
	if err := db.AutoMigrate(&entity.Formula{}, &entity.Version{}, &entity.Tag{}, &entity.TagFormula{}); err != nil {
		t.Fatal(err)
	}
	if err := formulalogic.RegisterDepot(); err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{
		&entity.Formula{ID: 1, Name: "demo", Title: "Demo", UserID: 7, VersionLatestID: 1},
		&entity.Version{ID: 1, FormulaID: 1, Name: "1.0.0"},
	} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	for name, content := range map[string]string{
		"Formula/demo/1/files/manifest.yaml": "application:\n  identifie: demo\n  name: Demo\n",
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
	return root, db
}

func TestFormulaReadmeStoredWithSettings(t *testing.T) {
	root, _ := setupFormulaController(t)
	post := func(handler gin.HandlerFunc, body string) *httptest.ResponseRecorder {
		t.Helper()
		response := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(response)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(body))
		ctx.Request.Header.Set("Content-Type", "application/json")
		ctx.Set("user", &entity.RegistryUser{ID: 7})
		handler(ctx)
		if response.Code != http.StatusOK {
			t.Fatalf("request failed: %d %s", response.Code, response.Body.String())
		}
		return response
	}
	for _, test := range []struct{ body, want string }{
		{`{"identifie":"demo","readme":"# Intro<script>alert(1)</script>"}`, "# Intro"},
		{`{"identifie":"demo","support_cross_upgrade":true}`, "# Intro"},
		{`{"identifie":"demo","readme":""}`, ""},
	} {
		post(FormulaSetting{}.Set, test.body)
		row, err := dao.Q.Formula.Where(dao.Q.Formula.ID.Eq(1)).First()
		if err != nil || row.Readme == nil || *row.Readme != test.want {
			t.Fatalf("unexpected database introduction: %+v, %v", row, err)
		}
	}
	response := post(FormulaSetting{}.Get, `{"identifie":"demo"}`)
	var result struct {
		Data struct {
			Readme              *string `json:"readme"`
			SupportCrossUpgrade bool    `json:"support_cross_upgrade"`
		} `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || result.Data.Readme == nil || *result.Data.Readme != "" || !result.Data.SupportCrossUpgrade {
		t.Fatalf("settings response lost introduction or other settings: %s, %v", response.Body.String(), err)
	}
	if _, err := os.Stat(filepath.Join(root, "Formula/demo/files")); !os.IsNotExist(err) {
		t.Fatalf("saving introduction still accessed shared files: %v", err)
	}
}
