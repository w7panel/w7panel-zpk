package common

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/w7panel/w7panel-zpk/app/registry/http/controller/openapi"

	registrycommon "github.com/w7panel/w7panel-zpk/app/registry/logic/common"
	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"github.com/we7coreteam/w7-rangine-go/v2/src/core/err_handler"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestNamespaceManagementDoesNotChangeDocumentPermissions(t *testing.T) {
	originalQuery, originalConfig, originalHandler := *dao.Q, facade.Config, err_handler.DefaultHandler
	t.Cleanup(func() {
		*dao.Q, facade.Config = originalQuery, originalConfig
		err_handler.SetHandler(originalHandler)
	})
	facade.Config = viper.New()
	err_handler.SetHandler(func(error) {})
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "namespaces.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { sqlDB.Close() })
	// Existing namespaces remain available after the schema migration.
	if err := db.Exec(`CREATE TABLE ims_registry_namespace (
 id INTEGER PRIMARY KEY AUTOINCREMENT, user_id integer, name text NOT NULL,
 visible_type integer NOT NULL DEFAULT 1, created_at datetime NOT NULL DEFAULT CURRENT_TIMESTAMP,
 updated_at datetime, deleted_at datetime
)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO ims_registry_namespace (name, user_id) VALUES ('legacy', 1)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&entity.RegistryNamespace{}, &entity.RegistryRepository{}, &entity.RegistryUser{}, &entity.RegistryUserPermission{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	actor := &entity.RegistryUser{ID: 1, Username: "founder", Role: "founder"}
	if err := dao.Q.RegistryUser.Create(actor); err != nil {
		t.Fatal(err)
	}
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.POST("/service/get", openapi.NamespaceService{}.Get)
	engine.POST("/service/create", openapi.NamespaceService{}.Create)
	engine.POST("/service/rename", openapi.NamespaceService{}.Rename)
	engine.POST("/service/delete", openapi.NamespaceService{}.Delete)
	userRoutes := engine.Group("", func(ctx *gin.Context) { ctx.Set("user", actor) })
	userRoutes.POST("/add", Namespace{}.Create)
	userRoutes.POST("/list", Namespace{}.List)
	userRoutes.POST("/info", Namespace{}.Info)
	userRoutes.POST("/edit", Namespace{}.Edit)
	userRoutes.POST("/del", Namespace{}.Delete)
	post := func(route string, payload any, status int) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, route, bytes.NewReader(data))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		if response.Code != status {
			t.Fatalf("%s: HTTP %d, want %d: %s", route, response.Code, status, response.Body.String())
		}
		return response
	}
	post("/add", map[string]any{"name": "images", "visible_type": 1}, 200)
	post("/add", map[string]any{"name": "app", "visible_type": 1}, 200)
	list := func(payload any, expected ...string) {
		t.Helper()
		response := post("/list", payload, 200)
		var result struct {
			Data struct {
				List []entity.RegistryNamespace `json:"list"`
			} `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		names := map[string]bool{}
		for _, item := range result.Data.List {
			names[item.Name] = true
		}
		if len(names) != len(expected) {
			t.Fatalf("unexpected namespace list: %+v, want %v", names, expected)
		}
		for _, name := range expected {
			if !names[name] {
				t.Fatalf("missing namespace %s: %+v", name, names)
			}
		}
	}
	list(map[string]any{}, "legacy", "images", "app")
	namespace, err := (registrycommon.Namespace{}).GetByName("app")
	if err != nil || namespace.VisibleType != 1 {
		t.Fatalf("namespace creation changed its permission settings: %+v, %v", namespace, err)
	}
	// The document service can resolve an existing namespace without owning it.
	founder := actor
	actor = &entity.RegistryUser{ID: 42, Username: "reader", Role: "user"}
	post("/service/get", map[string]any{"name": "app"}, 200)
	post("/service/get", map[string]any{"name": "missing"}, 404)
	actor = founder
	resource := registrycommon.ResourcePermissionResource{Type: "document_library", Value: "app/demo"}
	if err := (registrycommon.ResourcePermission{}).AddUserPermission(actor.ID, resource.Value, registrycommon.PermissionResourceType(resource.Type), accessor.PermissionActionOption{"push", "pull"}); err != nil {
		t.Fatal(err)
	}
	post("/edit", map[string]any{"id": namespace.ID, "name": "app", "visible_type": 1}, 200)
	list(map[string]any{}, "legacy", "images", "app")
	// Namespace management never grants document access.
	decision, err := (registrycommon.ResourcePermission{}).CheckResource(t.Context(), nil, resource, []string{"pull"})
	if err != nil || decision.Allowed {
		t.Fatalf("namespace management affected private document access: %+v, %v", decision, err)
	}
	post("/service/create", map[string]any{"name": "service-docs", "visible_type": 1}, 200)
	created, err := (registrycommon.Namespace{}).GetByName("service-docs")
	if err != nil || created.UserID != 0 {
		t.Fatalf("service namespace creation depended on a user or changed its permission settings: %+v, %v", created, err)
	}
	post("/service/delete", map[string]any{"id": created.ID}, 200)
	post("/service/get", map[string]any{"name": "service-docs"}, 404)
	post("/service/rename", map[string]any{"id": namespace.ID, "name": "manuals"}, 200)
	post("/service/get", map[string]any{"name": "app"}, 404)
	renamedResource := registrycommon.ResourcePermissionResource{Type: resource.Type, Value: "manuals/demo"}
	record, err := (registrycommon.ResourcePermission{}).GetUserPermission(t.Context(), founder.ID, renamedResource)
	if err != nil || record == nil || record.UserID != founder.ID {
		t.Fatalf("renaming a namespace lost its resource permissions: %+v, %v", record, err)
	}
	post("/service/delete", map[string]any{"id": namespace.ID}, 409)
	if err := (registrycommon.ResourcePermission{}).DelUserPermission(founder.ID, renamedResource.Value, registrycommon.PermissionResourceType(renamedResource.Type)); err != nil {
		t.Fatal(err)
	}
	post("/service/delete", map[string]any{"id": namespace.ID}, 200)
	post("/service/get", map[string]any{"name": "manuals"}, 404)
}
