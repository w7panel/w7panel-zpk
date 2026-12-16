package logic

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/w7panel/w7panel-zpk/modules/document/common/dao"
	"github.com/w7panel/w7panel-zpk/modules/document/common/entity"
	"github.com/w7panel/w7panel-zpk/modules/document/common/service"
	"github.com/w7panel/w7panel-zpk/modules/document/common/service/app"
	"github.com/w7panel/w7panel-zpk/modules/document/common/service/permission"
	"github.com/w7panel/w7panel-zpk/modules/document/common/service/zpk"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestArtifactLibraryUsesSourcePermission(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "library.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldQ, oldSDK := *dao.Q, service.PermissionSdk
	dao.SetDefault(db)
	t.Cleanup(func() { *dao.Q, service.PermissionSdk = oldQ, oldSDK; sqlDB, _ := db.DB(); sqlDB.Close() })
	if err := db.AutoMigrate(&entity.DocumentLibrary{}, &entity.DocumentFile{}); err != nil {
		t.Fatal(err)
	}
	artifactPublic, selfPublic := true, false
	writes := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var signed struct {
			Body string `json:"body"`
		}
		if err := json.NewDecoder(r.Body).Decode(&signed); err != nil {
			t.Error(err)
		}
		var body struct {
			UserID      int32               `json:"user_id"`
			Resource    permission.Resource `json:"resource"`
			Action      string              `json:"action"`
			VisibleType int32               `json:"visible_type"`
		}
		if err := json.Unmarshal([]byte(signed.Body), &body); err != nil {
			t.Error(err)
		}
		switch r.URL.Path {
		case "/zpk/v2/openapi/namespace/get":
			w.Write([]byte(`{"data":{"id":1,"name":"app"}}`))
			return
		case "/zpk/v2/openapi/resource/check":
			allowed := false
			switch body.Resource {
			case permission.Resource{Type: "repository", Value: "app/demo_app"}:
				allowed = body.UserID == 42 || body.Action == "pull" && (artifactPublic || body.UserID == 77)
			case permission.Resource{Type: "document_library", Value: "app_doc/self"}:
				allowed = body.UserID == 42 || body.Action == "pull" && selfPublic
			default:
				t.Errorf("wrong resource: %+v", body)
			}
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"allowed": allowed}})
			return
		case "/zpk/v2/openapi/resource/set", "/zpk/v2/openapi/permission/add":
			writes++
			if body.Resource.Type != "document_library" || body.Resource.Value != "app_doc/self" {
				t.Errorf("artifact permissions overwritten: %+v", body)
			}
			if r.URL.Path == "/zpk/v2/openapi/resource/set" {
				selfPublic = body.VisibleType == 4
			}
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		w.Write([]byte(`{"data":"success"}`))
	}))
	defer server.Close()
	service.PermissionSdk = permission.New(server.URL, app.New("test", "secret"))
	user := zpk.User{ID: 42, Username: "original-owner"}
	lib, err := (Library{}).Create(t.Context(), user, entity.DocumentLibrary{Namespace: "app", Identifie: "demo-app", Name: "Demo", Protected: 1, Public: 0}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if writes != 0 || lib.UserID != 42 || lib.Username != "original-owner" {
		t.Fatalf("creation not authoritative: %+v writes=%d", lib, writes)
	}
	var stored entity.DocumentLibrary
	if err := db.First(&stored, lib.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Public != 0 {
		t.Fatal("visibility persisted locally")
	}
	artifactPublic = false
	page, err := (Library{}).List(t.Context(), user, 1, 20)
	if err != nil || len(page.List) != 1 || page.List[0].Public != 0 {
		t.Fatalf("private change not reflected: %+v %v", page, err)
	}
	allowed, err := (Library{}).CanRead(t.Context(), zpk.User{}, *lib)
	if err != nil || allowed {
		t.Fatalf("anonymous private read allowed: %v", err)
	}
	allowed, err = (Library{}).CanRead(t.Context(), zpk.User{ID: 77}, *lib)
	if err != nil || !allowed {
		t.Fatal("source pull grant not reused")
	}
	allowed, err = (Library{}).CanManage(t.Context(), zpk.User{ID: 77}, *lib)
	if err != nil || allowed {
		t.Fatal("pull grant allowed editing")
	}
	public := int32(1)
	if err := (Library{}).Edit(t.Context(), user, "app/demo-app", "Demo", "", &public); err == nil {
		t.Fatal("artifact public changed from document UI")
	}
	if err := (Library{}).Edit(t.Context(), user, "app/demo-app", "Renamed", "", nil); err != nil {
		t.Fatal(err)
	}
	artifactPublic = true
	info, err := (Library{}).Info(t.Context(), user, "app/demo-app")
	if err != nil {
		t.Fatalf("artifact info failed: %+v %v", info, err)
	}
	if writes != 0 {
		t.Fatal("editing content wrote source permission")
	}
	if err := db.Create(&entity.DocumentLibrary{Namespace: "app_doc", Identifie: "self", Name: "Self", UserID: 42, Public: 1}).Error; err != nil {
		t.Fatal(err)
	}
	private := int32(0)
	if err := (Library{}).Edit(t.Context(), user, "app_doc/self", "Self", "", &public); err != nil {
		t.Fatal(err)
	}
	self, err := (Library{}).Info(t.Context(), user, "app_doc/self")
	if err != nil || self.Public != 1 {
		t.Fatal("self-created library public setting failed")
	}
	if err := (Library{}).Edit(t.Context(), user, "app_doc/self", "Self", "", &private); err != nil {
		t.Fatal(err)
	}
	self, err = (Library{}).Info(t.Context(), user, "app_doc/self")
	if err != nil || self.Public != 0 {
		t.Fatal("self-created library private setting failed")
	}
}
