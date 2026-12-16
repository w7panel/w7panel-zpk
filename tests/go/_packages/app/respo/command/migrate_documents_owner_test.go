package command

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/entity"
	userlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	documentsdk "github.com/w7panel/w7panel-zpk/common/service/w7/document"
	"gorm.io/gorm"
)

func TestMigrateDocumentsInitialOwner(t *testing.T) {
	db := namespaceMigrationDB(t)
	if err := db.AutoMigrate(&entity.RegistryUser{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.RegistryUser{ID: 42, Username: "original-owner"}).Error; err != nil {
		t.Fatal(err)
	}
	item := &entity.Formula{Name: "demo", UserID: 42, Title: "Demo", Setting: &accessor.FormulaSettingOption{DocumentRef: "app/demo"}}
	if err := db.Create(item).Error; err != nil {
		t.Fatal(err)
	}
	oldDoc := w7.DocumentSdk
	t.Cleanup(func() { w7.DocumentSdk = oldDoc })
	creates := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/doc/openapi/file/list":
			w.Write([]byte(`{"data":{"files":[{"path":"index.md"}]}}`))
			return
		case "/doc/openapi/library/create":
			creates++
			var signed struct {
				Body string `json:"body"`
			}
			json.NewDecoder(r.Body).Decode(&signed)
			var body struct {
				UserID    int32  `json:"user_id"`
				OwnerID   int32  `json:"owner_id"`
				OwnerName string `json:"owner_name"`
				Ref       string `json:"ref"`
			}
			json.Unmarshal([]byte(signed.Body), &body)
			if body.UserID != 42 || body.OwnerID != 42 || body.OwnerName != "original-owner" || body.Ref != "app/demo" {
				t.Errorf("wrong initial owner: %+v", body)
			}
			w.WriteHeader(409)
			w.Write([]byte(`{"error":"exists"}`))
		default:
			t.Errorf("unexpected synchronization request: %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer server.Close()
	w7.DocumentSdk = documentsdk.New(server.URL, "test", "secret")
	for i := 0; i < 2; i++ {
		if err := migrateFormulaDocuments(t.Context(), item, map[string]string{}); err != nil {
			t.Fatal(err)
		}
	}
	if creates != 2 {
		t.Fatal("missing create requests")
	}
}

func TestMigrateDocumentsZeroOwner(t *testing.T) {
	db := namespaceMigrationDB(t)
	if err := db.AutoMigrate(&entity.RegistryUser{}); err != nil {
		t.Fatal(err)
	}
	item := &entity.Formula{Name: "legacy"}
	if err := db.Create(item).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.RegistryUser{ID: 2, Username: "panel-admin", Role: userlogic.UserRoleSuper}).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateFormulaDocuments(t.Context(), item, nil); !errors.Is(err, gorm.ErrRecordNotFound) || !strings.Contains(err.Error(), "Registry 超级管理员") {
		t.Fatalf("missing Registry super admin: %v", err)
	}
	if err := db.Create(&entity.RegistryUser{ID: 73, Username: "migration-admin", Type: userlogic.UserTypeSuperAdminForRegistry}).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateFormulaDocuments(t.Context(), &entity.Formula{UserID: 99}, nil); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("missing nonzero owner: %v", err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var signed struct{ Body string }
		var body struct {
			UserID int32 `json:"user_id"`
			documentsdk.CreateLibrary
		}
		if json.NewDecoder(r.Body).Decode(&signed) != nil || json.Unmarshal([]byte(signed.Body), &body) != nil {
			t.Error("invalid signed request")
			w.WriteHeader(400)
			return
		}
		if body.UserID != 73 {
			t.Errorf("%s user_id=%d", r.URL.Path, body.UserID)
		}
		switch r.URL.Path {
		case "/doc/openapi/library/create":
			if body.OwnerID != 73 || body.OwnerName != "migration-admin" {
				t.Errorf("wrong owner: %+v", body)
			}
		case "/doc/openapi/file/list":
			w.Write([]byte(`{"data":{"files":[{"path":"index.md"}]}}`))
			return
		case "/doc/openapi/file/save", "/doc/openapi/file/order":
		default:
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		w.Write([]byte(`{}`))
	}))
	defer server.Close()
	oldDoc := w7.DocumentSdk
	t.Cleanup(func() { w7.DocumentSdk = oldDoc })
	w7.DocumentSdk = documentsdk.New(server.URL, "test", "secret")
	if err := migrateFormulaDocuments(t.Context(), item, map[string]string{"docs/guide.md": "guide"}); err != nil {
		t.Fatal(err)
	}
	var stored entity.Formula
	if err := db.First(&stored, item.ID).Error; err != nil {
		t.Fatal(err)
	}
	if item.UserID != 0 || stored.UserID != 0 || stored.Setting == nil || stored.Setting.DocumentRef != "app/legacy" {
		t.Fatal("expected document reference without changing formula ownership")
	}
}
