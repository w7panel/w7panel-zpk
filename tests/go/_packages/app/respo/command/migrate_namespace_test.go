package command

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func namespaceMigrationDB(t *testing.T) *gorm.DB {
	t.Helper()
	oldQuery, oldConfig := *dao.Q, facade.Config
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "migration.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&entity.Formula{}, &entity.Version{}, &entity.RegistryRepository{}, &entity.RegistryNamespace{}, &entity.RegistryUserPermission{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	facade.Config = viper.New()
	facade.Config.Set("setting.db_dir", t.TempDir())
	facade.Config.Set("setting.depot.oci_namespace", "app")
	t.Cleanup(func() { *dao.Q = oldQuery; facade.Config = oldConfig; sqlDB, _ := db.DB(); sqlDB.Close() })
	return db
}

func TestMigrateNamespacePermissions(t *testing.T) {
	db := namespaceMigrationDB(t)
	mustCreate := func(row any) {
		t.Helper()
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	mustCreate(&entity.RegistryNamespace{Name: "zpk_oci", VisibleType: 4})
	mustCreate(&entity.RegistryNamespace{Name: "app", VisibleType: 1})
	mustCreate(&entity.RegistryRepository{Name: "demo_app", Namespace: "zpk_oci", UserID: 7, VisibleType: 3})
	pull := accessor.PermissionActionOption{"pull"}
	mustCreate(&entity.RegistryUserPermission{UserID: 8, ResourceType: "repository", ResourceValue: "zpk_oci/demo_app", Action: &pull})
	mustCreate(&entity.RegistryUserPermission{UserID: 9, ResourceType: "namespace", ResourceValue: "zpk_oci", Action: &pull})
	item := &entity.Formula{Name: "demo-app", UserID: 7}
	if err := migrateNamespacePermission(t.Context(), []*entity.Formula{item}, nil); err != nil {
		t.Fatal(err)
	}
	var target entity.RegistryRepository
	if err := db.Where(&entity.RegistryRepository{Name: "demo_app", Namespace: "app"}).First(&target).Error; err != nil {
		t.Fatal(err)
	}
	if target.VisibleType != 4 || target.UserID != 7 {
		t.Fatalf("wrong inherited permission: %+v", target)
	}
	var owner entity.RegistryUserPermission
	if err := db.Where(&entity.RegistryUserPermission{UserID: 7, ResourceType: "repository", ResourceValue: "app/demo_app"}).First(&owner).Error; err != nil {
		t.Fatal(err)
	}
	if owner.Action == nil || len(*owner.Action) != 2 {
		t.Fatalf("owner default grant missing: %+v", owner)
	}
	var reader entity.RegistryUserPermission
	if err := db.Where(&entity.RegistryUserPermission{UserID: 8, ResourceType: "repository", ResourceValue: "app/demo_app"}).First(&reader).Error; err != nil {
		t.Fatal(err)
	}
	if reader.Action == nil || len(*reader.Action) != 1 || (*reader.Action)[0] != "pull" {
		t.Fatal("reader grant changed")
	}
	if err := db.Model(&target).Update("visible_type", 1).Error; err != nil {
		t.Fatal(err)
	}
	if err := migrateNamespacePermission(t.Context(), []*entity.Formula{item}, nil); err != nil {
		t.Fatal(err)
	}
	db.First(&target, target.ID)
	if target.VisibleType != 1 {
		t.Fatal("rerun overwrote app privacy")
	}
	var count int64
	db.Model(&entity.RegistryUserPermission{}).Where("resource_value = ?", "app/demo_app").Count(&count)
	if count != 2 {
		t.Fatalf("duplicate grants: %d", count)
	}
	db.Model(&entity.RegistryUserPermission{}).Where("resource_type = ? AND resource_value = ?", "namespace", "app").Count(&count)
	if count != 0 {
		t.Fatal("copied broad namespace grants")
	}
	db.Model(&entity.RegistryUserPermission{}).Where("resource_value = ?", "zpk_oci").Count(&count)
	if count != 1 {
		t.Fatal("deleted source grants")
	}
}

func TestMigrateNamespaceSelectsAllVersions(t *testing.T) {
	db := namespaceMigrationDB(t)
	item := &entity.Formula{Name: "demo-app", UserID: 7}
	if err := db.Create(item).Error; err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 20; i++ {
		if err := db.Create(&entity.Version{FormulaID: item.ID, Name: fmt.Sprintf("v%d", i)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	var tags []string
	raw := []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{},"layers":[]}`)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		prefix := "/v2/app/demo_app/manifests/"
		if !strings.HasPrefix(r.URL.Path, prefix) {
			t.Errorf("unexpected legacy request: %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		var grants int64
		if err := db.Model(&entity.RegistryUserPermission{}).Count(&grants).Error; err != nil {
			t.Error(err)
		} else if grants != 0 {
			t.Error("permission writes occurred before OCI copies completed")
		}
		if len(tags) == 0 {
			// Simulate the tagged push callback creating a target with the push account.
			if err := db.Create(&entity.RegistryRepository{Name: "demo_app", Namespace: "app", UserID: 99, VisibleType: 3}).Error; err != nil {
				t.Error(err)
			}
		}
		tags = append(tags, strings.TrimPrefix(r.URL.Path, prefix))
		w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
		w.Header().Set("Docker-Content-Digest", digest.FromBytes(raw).String())
		w.Header().Set("Content-Length", fmt.Sprint(len(raw)))
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	facade.Config.Set("registry_cli.default.url", server.URL)
	command := MigrateNamespace{}
	cmd := &cobra.Command{}
	cmd.SetOut(io.Discard)
	cmd.SetContext(t.Context())
	command.Configure(cmd)
	if err := command.run(cmd, nil); err != nil {
		t.Fatal(err)
	}
	var target entity.RegistryRepository
	if err := db.Where("namespace = ? AND name = ?", "app", "demo_app").First(&target).Error; err != nil {
		t.Fatal(err)
	}
	if target.UserID != 7 || target.VisibleType != 4 {
		t.Fatalf("push callback metadata was not restored: %+v", target)
	}
	var grants int64
	if err := db.Model(&entity.RegistryUserPermission{}).Where("resource_value = ?", "app/demo_app").Count(&grants).Error; err != nil || grants != 1 {
		t.Fatalf("final owner permission missing: count=%d err=%v", grants, err)
	}
	if len(tags) != 20 || tags[0] != "v20" || tags[19] != "v1" {
		t.Fatalf("wrong versions: %v", tags)
	}
}

func TestMigrateNamespacePermissionBatches(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(fmt.Sprint("failLastBatch=", fail), func(t *testing.T) {
			db := namespaceMigrationDB(t)
			items := make([]*entity.Formula, 205)
			for i := range items {
				items[i] = &entity.Formula{Name: fmt.Sprintf("batch-%03d", i), UserID: int32(i + 1)}
			}
			if err := db.CreateInBatches(items, 100).Error; err != nil {
				t.Fatal(err)
			}
			if fail {
				if err := db.Exec(`CREATE TRIGGER reject_last_grant BEFORE INSERT ON ims_registry_user_permission WHEN NEW.user_id = 205 BEGIN SELECT RAISE(ABORT, 'last batch failed'); END`).Error; err != nil {
					t.Fatal(err)
				}
			}
			run := func() error {
				cmd := &cobra.Command{}
				cmd.SetOut(io.Discard)
				cmd.SetContext(t.Context())
				command := MigrateNamespace{}
				command.Configure(cmd)
				return command.run(cmd, nil)
			}
			if err := run(); (err != nil) != fail {
				t.Fatalf("unexpected result: %v", err)
			}
			want := int64(205)
			if fail {
				want = 200
			}
			check := func(want int64) {
				t.Helper()
				var resources, grants int64
				if err := db.Model(&entity.RegistryRepository{}).Count(&resources).Error; err != nil {
					t.Fatal(err)
				}
				if err := db.Model(&entity.RegistryUserPermission{}).Count(&grants).Error; err != nil {
					t.Fatal(err)
				}
				if resources != want || grants != want {
					t.Fatalf("wrong commit scope: resources=%d grants=%d want=%d", resources, grants, want)
				}
			}
			check(want)
			if fail {
				if err := db.Exec("DROP TRIGGER reject_last_grant").Error; err != nil {
					t.Fatal(err)
				}
			}
			// Rerunning completes the failed batch without duplicating committed data.
			if err := run(); err != nil {
				t.Fatal(err)
			}
			check(205)
		})
	}
}

func TestMigrateNamespaceMixedTargetIDs(t *testing.T) {
	db := namespaceMigrationDB(t)
	callback := &entity.RegistryRepository{Name: "callback", Namespace: "app", UserID: 99, VisibleType: 3}
	if err := db.Create(callback).Error; err != nil {
		t.Fatal(err)
	}
	items := []*entity.Formula{{ID: 1, Name: "fresh", UserID: 7}, {ID: 2, Name: "callback", UserID: 8}}
	if err := migrateNamespacePermission(t.Context(), items, map[int32]bool{1: true, 2: true}); err != nil {
		t.Fatal(err)
	}
	for _, item := range items {
		var target entity.RegistryRepository
		if err := db.Where("namespace = ? AND name = ?", "app", item.Name).First(&target).Error; err != nil {
			t.Fatal(err)
		}
		if target.UserID != item.UserID || target.VisibleType != 4 {
			t.Fatalf("incorrect target: %+v", target)
		}
		if item.Name == "callback" && target.ID != callback.ID {
			t.Fatal("callback resource replaced")
		}
	}
	if err := migrateNamespacePermission(t.Context(), items, nil); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Model(&entity.RegistryUserPermission{}).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("duplicate grants: %d", count)
	}
}
