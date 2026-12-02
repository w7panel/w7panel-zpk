package openapi

import (
	"bytes"
	"encoding/json"
	"github.com/gin-gonic/gin"
	registrycommon "github.com/w7panel/w7panel-zpk/app/registry/logic/common"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/we7coreteam/w7-rangine-go/v2/src/core/err_handler"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestResourceAPIPublicActionsAndTypeIsolation(t *testing.T) {
	oldQ := *dao.Q
	oldHandler := err_handler.DefaultHandler
	err_handler.SetHandler(func(error) {})
	t.Cleanup(func() { *dao.Q = oldQ; err_handler.SetHandler(oldHandler) })
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "resource.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&entity.RegistryRepository{}, &entity.RegistryNamespace{}, &entity.RegistryUser{}, &entity.RegistryUserPermission{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	db.Create(&entity.RegistryNamespace{Name: "guides", VisibleType: 1})
	db.Create(&[]entity.RegistryUser{{ID: 42, Username: "owner", Role: "user"}, {ID: 77, Username: "reader", Role: "user"}})
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.POST("/set", Resource{}.Set)
	engine.POST("/get", Resource{}.Get)
	engine.POST("/check", Resource{}.Check)
	engine.POST("/delete", Resource{}.Delete)
	engine.POST("/add", ResourcePermission{}.Add)
	post := func(path string, payload any) json.RawMessage {
		t.Helper()
		raw, _ := json.Marshal(payload)
		r := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		var result struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data
	}
	doc := registrycommon.ResourcePermissionResource{Type: "document_library", Value: "guides/book"}
	image := registrycommon.ResourcePermissionResource{Type: "repository", Value: "guides/book"}
	set := func(resource registrycommon.ResourcePermissionResource, visibleType int32) {
		post("/set", gin.H{"resource": resource, "user_id": 42, "visible_type": visibleType})
	}
	check := func(resource registrycommon.ResourcePermissionResource, id int32, action string, want bool) {
		t.Helper()
		raw := post("/check", gin.H{"resource": resource, "user_id": id, "action": action})
		var result registrycommon.ResourcePermissionDecision
		json.Unmarshal(raw, &result)
		if result.Allowed != want {
			t.Fatalf("%s user %d %s: %s", resource.Type, id, action, raw)
		}
	}
	set(doc, registrycommon.VisibleTypePublicRead)
	set(image, registrycommon.VisibleTypePrivate)
	for _, id := range []int32{42, 77} {
		post("/add", gin.H{"resource": doc, "user_id": id, "actions": []string{"push", "pull"}})
	}
	check(doc, 0, "pull", true)
	check(doc, 0, "push", false)
	check(image, 0, "pull", false)
	set(doc, registrycommon.VisibleTypePrivate)
	check(doc, 0, "pull", false)
	check(doc, 42, "push", true)
	check(doc, 77, "push", true)
	// Visibility edits do not change ownership or erase explicit grants.
	post("/set", gin.H{"resource": doc, "user_id": 77, "visible_type": registrycommon.VisibleTypePublicRead})
	var row entity.RegistryRepository
	json.Unmarshal(post("/get", gin.H{"resource": doc}), &row)
	if row.UserID != 42 {
		t.Fatal("visibility edit changed owner")
	}
	check(doc, 0, "pull", true)
	check(doc, 0, "push", false)
	var count int64
	db.Model(&entity.RegistryUserPermission{}).Where("user_id = 0").Count(&count)
	if count != 0 {
		t.Fatal("public actions stored as user grant")
	}
	post("/delete", gin.H{"resource": doc})
	db.Model(&entity.RegistryUserPermission{}).Count(&count)
	if count != 0 {
		t.Fatal("resource grants retained after delete")
	}
	check(image, 0, "pull", false)
}
