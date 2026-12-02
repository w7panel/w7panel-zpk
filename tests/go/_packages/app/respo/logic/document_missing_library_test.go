package logic

import (
	"github.com/spf13/viper"
	permissionsdk "github.com/w7panel/w7panel-zpk/common/service/w7/permission"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	documentsdk "github.com/w7panel/w7panel-zpk/common/service/w7/document"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSyncHomepageRecreatesMissingLibrary(t *testing.T) {
	setupDocumentResourceTest(t)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "document.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldQ, oldSDK := *dao.Q, w7.DocumentSdk
	dao.SetDefault(db)
	t.Cleanup(func() { *dao.Q, w7.DocumentSdk = oldQ, oldSDK; sqlDB, _ := db.DB(); sqlDB.Close() })
	if err := db.AutoMigrate(&entity.RegistryUser{}, &entity.Formula{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.RegistryUser{ID: 7, Username: "owner"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, status := range []int{404, 403, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			calls := []string{}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls = append(calls, r.URL.Path)
				if r.URL.Path == "/doc/openapi/file/save" {
					w.WriteHeader(status)
					w.Write([]byte(`{"error":"missing"}`))
					return
				}
				if r.URL.Path != "/doc/openapi/library/create" {
					t.Errorf("unexpected request: %s", r.URL.Path)
				}
				w.Write([]byte(`{"data":"success"}`))
			}))
			defer server.Close()
			w7.DocumentSdk = documentsdk.New(server.URL, "test", "secret")
			item := homepageExample()
			item.UserId = 7
			item.Setting = &accessor.FormulaSettingOption{DocumentRef: "app/helpdesk"}
			err := (FormulaDocument{}).SyncHomepage(t.Context(), item)
			if status == 404 {
				if err != nil || len(calls) != 2 {
					t.Fatalf("recreate: err=%v calls=%v", err, calls)
				}
			} else if err == nil || len(calls) != 1 {
				t.Fatalf("must preserve error: err=%v calls=%v", err, calls)
			}
		})
	}
}

func TestDocumentFilesMissingIsEmpty(t *testing.T) {
	oldSDK := w7.DocumentSdk
	defer func() { w7.DocumentSdk = oldSDK }()
	for _, status := range []int{404, 403, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				if r.URL.Path != "/doc/openapi/file/list" {
					t.Errorf("read created library: %s", r.URL.Path)
				}
				w.WriteHeader(status)
				w.Write([]byte(`{"error":"missing"}`))
			}))
			defer server.Close()
			w7.DocumentSdk = documentsdk.New(server.URL, "test", "secret")
			files, err := (FormulaDocument{}).Files(t.Context(), 7, "app/demo")
			if status == 404 {
				if err != nil || len(files) != 0 {
					t.Fatalf("expected empty list: %v %v", files, err)
				}
			} else if err == nil {
				t.Fatal("service error swallowed")
			}
			if calls != 1 {
				t.Fatalf("unexpected calls: %d", calls)
			}
		})
	}
}

func TestDocumentPublishWithoutReference(t *testing.T) {
	setupDocumentResourceTest(t)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "publish.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldQ, oldSDK := *dao.Q, w7.DocumentSdk
	dao.SetDefault(db)
	t.Cleanup(func() { *dao.Q, w7.DocumentSdk = oldQ, oldSDK; sqlDB, _ := db.DB(); sqlDB.Close() })
	if err := db.AutoMigrate(&entity.RegistryUser{}, &entity.Formula{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.RegistryUser{ID: 7, Username: "owner"}).Error; err != nil {
		t.Fatal(err)
	}
	app := &entity.Formula{ID: 1, Name: "helpdesk", UserID: 7}
	if err := db.Create(app).Error; err != nil {
		t.Fatal(err)
	}
	w7.DocumentSdk = nil
	reference, err := (FormulaDocument{}).Reference(t.Context(), "helpdesk", &entity.RegistryUser{ID: 7})
	if err != nil || reference != "app/helpdesk" {
		t.Fatalf("reference: %s %v", reference, err)
	}
	var unchanged entity.Formula
	if err := db.First(&unchanged, 1).Error; err != nil {
		t.Fatal(err)
	}
	if unchanged.Setting != nil {
		t.Fatal("reading reference wrote settings")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/doc/openapi/library/create" {
			t.Errorf("unexpected request: %s", r.URL.Path)
		}
		w.Write([]byte(`{"data":"success"}`))
	}))
	defer server.Close()
	w7.DocumentSdk = documentsdk.New(server.URL, "test", "secret")
	item := homepageExample()
	item.ID = 1
	item.UserId = 7
	if err := (FormulaDocument{}).SyncHomepage(t.Context(), item); err != nil {
		t.Fatal(err)
	}
	var saved entity.Formula
	if err := db.First(&saved, 1).Error; err != nil {
		t.Fatal(err)
	}
	if saved.Setting == nil || saved.Setting.DocumentRef != "app/helpdesk" {
		t.Fatal("publication did not save reference")
	}
}

func setupDocumentResourceTest(t *testing.T) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "resource.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldQ, oldPermission, oldConfig := *dao.Q, w7.PermissionSdk, facade.Config
	dao.SetDefault(db)
	facade.Config = viper.New()
	facade.Config.Set("setting.depot.oci_namespace", "app")
	t.Cleanup(func() {
		*dao.Q, w7.PermissionSdk, facade.Config = oldQ, oldPermission, oldConfig
		sqlDB, _ := db.DB()
		sqlDB.Close()
	})
	if err := db.AutoMigrate(&entity.RegistryUser{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.RegistryUser{ID: 7, Username: "owner"}).Error; err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/zpk/v2/openapi/resource/get" {
			t.Errorf("unexpected permissions request: %s", r.URL.Path)
		}
		w.Write([]byte(`{"data":{"visible_type":4,"resource_type":"repository","user_id":7}}`))
	}))
	t.Cleanup(server.Close)
	w7.PermissionSdk = permissionsdk.New(server.URL, "test", "secret")
}
