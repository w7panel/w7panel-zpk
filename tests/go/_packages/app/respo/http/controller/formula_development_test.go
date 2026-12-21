package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/we7coreteam/w7-rangine-go/v2/src/core/err_handler"
)

func TestDevelopmentTypeList(t *testing.T) {
	root, db := setupFormulaController(t)
	if err := db.Create(&entity.Tag{ID: 1, Name: "tools"}).Error; err != nil {
		t.Fatal(err)
	}
	for i, kind := range []string{"helm", "environment", "docker", "metrics-plugin", "front", "tradition", "docker"} {
		id := int32(i + 2)
		name := fmt.Sprintf("demo-%d", id)
		item := &entity.Formula{ID: id, Name: name, Title: "Search " + name, VersionLatestID: id, UserID: 7}
		if id == 8 {
			item.UserID = 8
		}
		for _, record := range []any{item, &entity.Version{ID: id, FormulaID: id, Name: "1.0.0"}, &entity.TagFormula{FormulaID: id, TagID: 1}} {
			if err := db.Create(record).Error; err != nil {
				t.Fatal(err)
			}
		}
		dir := filepath.Join(root, "Formula", name, fmt.Sprint(id), "files")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		content := fmt.Sprintf("application: {identifie: %s, type: %s}\n", name, kind)
		if err := os.WriteFile(filepath.Join(dir, "manifest.yaml"), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "icon", name+".icon.jpg"), []byte("icon"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		query string
		total int
		first string
	}{
		{"formula_type=docker&limit=2&page=2", 4, "demo-2"},
		{"formula_type=docker&tag=tools&limit=1&page=3", 3, "demo-2"},
		{"formula_type=docker&keyword=Search", 3, "demo-6"},
		{"formula_type=tradition&limit=1&page=2", 2, "demo-3"},
		{"formula_type=metrics-plugin", 1, "demo-5"},
		{"formula_type=system-image", 0, ""},
		{"formula_type=tradition&page=3&limit=1", 2, ""},
		{"limit=1", 7, "demo-7"},
	} {
		t.Run(tc.query, func(t *testing.T) {
			response := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(response)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/respo/list?owner=true&"+tc.query, nil)
			ctx.Set("user", &entity.RegistryUser{ID: 7})
			Formula{}.List(ctx)
			var result struct {
				Data struct {
					Total int `json:"total"`
					List  []struct {
						Identifie string          `json:"identifie"`
						Name      string          `json:"name"`
						Version   *entity.Version `json:"version"`
					} `json:"list"`
				} `json:"data"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			items := result.Data.List
			if result.Data.Total != tc.total || (tc.first == "") != (len(items) == 0) ||
				len(items) > 0 && (items[0].Identifie != tc.first || items[0].Version == nil || items[0].Name == "") {
				t.Fatalf("unexpected list %s", response.Body.String())
			}
		})
	}
}

func TestDevelopmentTypeValidation(t *testing.T) {
	root, _ := setupFormulaController(t)
	old := err_handler.DefaultHandler
	err_handler.SetHandler(func(error) {})
	t.Cleanup(func() { err_handler.SetHandler(old) })
	path := filepath.Join(root, "Formula/demo/1/files/manifest.yaml")
	if err := os.WriteFile(path, []byte("application: {identifie: demo, type: docker}"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		body string
		want int
	}{
		{`{"identifie":"demo","formula_type":"unknown"}`, 400},
		{`{"identifie":"demo","formula_type":"tradition"}`, 409},
	} {
		response := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(response)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(tc.body))
		ctx.Request.Header.Set("Content-Type", "application/json")
		ctx.Set("user", &entity.RegistryUser{ID: 7})
		Formula{}.Add(ctx)
		if response.Code != tc.want {
			t.Fatalf("want %d, got %d %s", tc.want, response.Code, response.Body.String())
		}
	}
}
