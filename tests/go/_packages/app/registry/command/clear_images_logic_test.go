package command

import (
	"bytes"
	"context"
	"fmt"
	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClearImages(t *testing.T) {
	for _, test := range []struct {
		name                                                        string
		dry, fail, resolveMissing, deleteMissing, repositoryMissing bool
	}{
		{name: "delete"},
		{name: "preview", dry: true},
		{name: "failure", fail: true},
		{name: "missing tag", resolveMissing: true},
		{name: "missing manifest", deleteMissing: true},
		{name: "missing repository", repositoryMissing: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			deletes, resolves := 0, 0
			digest := "sha256:" + strings.Repeat("a", 64)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/v2/_catalog":
					fmt.Fprint(w, `{"repositories":["team/image","team-other/image","other/image","team/sub/image"]}`)
				case r.URL.Path == "/v2/team/image/tags/list":
					fmt.Fprint(w, `{"tags":["latest","v1"]}`)
				case r.URL.Path == "/v2/team/sub/image/tags/list":
					if test.repositoryMissing {
						http.NotFound(w, r)
						return
					}
					fmt.Fprint(w, `{"tags":null}`)
				case r.Method == http.MethodHead && strings.HasPrefix(r.URL.Path, "/v2/team/image/manifests/"):
					resolves++
					if test.resolveMissing && strings.HasSuffix(r.URL.Path, "/latest") {
						http.NotFound(w, r)
						return
					}
					w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
					w.Header().Set("Docker-Content-Digest", digest)
					w.Header().Set("Content-Length", "2")
				case r.Method == http.MethodDelete && r.URL.Path == "/v2/team/image/manifests/"+digest:
					if resolves != 2 {
						t.Error("deleted before all tags were resolved")
					}
					deletes++
					if test.deleteMissing {
						http.NotFound(w, r)
					} else if test.fail {
						http.Error(w, "denied", http.StatusForbidden)
					} else {
						w.WriteHeader(http.StatusAccepted)
					}
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			var output bytes.Buffer
			err := clearRegistryImages(context.Background(), ClearImagesOptions{
				Endpoint:  MigrationEndpoint{Address: strings.TrimPrefix(server.URL, "http://"), PlainHTTP: true},
				Namespace: "team", DryRun: test.dry, Timeout: time.Second, Progress: &output,
			})
			if (err != nil) != test.fail {
				t.Fatalf("err=%v output=%s", err, output.String())
			}
			expected := 1
			if test.dry {
				expected = 0
			}
			if deletes != expected {
				t.Fatalf("deletes=%d want=%d", deletes, expected)
			}
			if (test.resolveMissing || test.deleteMissing || test.repositoryMissing) && !strings.Contains(output.String(), "跳过不存在") {
				t.Fatalf("missing skip message: %s", output.String())
			}
		})
	}
}

func TestClearImagesNamespaceValidation(t *testing.T) {
	for _, ns := range []string{"", "team/", "/team", "team/../other", "team:latest", " team", "team//sub"} {
		err := clearRegistryImages(context.Background(), ClearImagesOptions{Namespace: ns, Timeout: time.Second})
		if err == nil {
			t.Errorf("accepted %q", ns)
		}
	}
}

func TestClearImagesRemoteFailurePreservesDatabase(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err := db.AutoMigrate(&entity.RegistryNamespace{}, &entity.RegistryRepository{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.RegistryNamespace{Name: "team"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.RegistryRepository{Namespace: "team", Name: "image"}).Error; err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "denied", http.StatusForbidden)
	}))
	defer server.Close()
	err = ClearImagesAndDatabase(context.Background(), db, ClearImagesOptions{
		Endpoint:  MigrationEndpoint{Address: strings.TrimPrefix(server.URL, "http://"), PlainHTTP: true},
		Namespace: "team", Timeout: time.Second,
	})
	if err == nil {
		t.Fatal("expected remote failure")
	}
	for _, model := range []interface{}{&entity.RegistryNamespace{}, &entity.RegistryRepository{}} {
		var count int64
		if err := db.Model(model).Count(&count).Error; err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("%T deleted after remote failure", model)
		}
	}
}

func TestClearImagesDatabase(t *testing.T) {
	for _, mode := range []string{"delete", "preview", "rollback"} {
		t.Run(mode, func(t *testing.T) {
			db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{})
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, _ := db.DB()
			defer sqlDB.Close()
			models := []interface{}{&entity.RegistryNamespace{}, &entity.RegistryRepository{}, &entity.RegistryRepositoryTag{}, &entity.RegistryRepositoryDeployRule{}, &entity.RegistryRepositoryDeployRuleMatchLog{}, &entity.RegistryUserPermission{}}
			if err := db.AutoMigrate(models...); err != nil {
				t.Fatal(err)
			}
			for i, name := range []string{"team_one", "team_one/sub", "teamXone", "other"} {
				id := int32(i + 1)
				ns := entity.RegistryNamespace{ID: id, Name: name}
				repo := entity.RegistryRepository{ID: id, Name: "image", Namespace: name}
				// In real records subdirectories belong to the first namespace segment.
				if i == 1 {
					repo.Namespace = "team_one"
					repo.Name = "sub/image"
				}
				for _, row := range []interface{}{&ns, &repo, &entity.RegistryRepositoryTag{ID: id, RepositoryID: id, Name: "v1"}, &entity.RegistryRepositoryDeployRule{ID: id, RepositoryID: id}, &entity.RegistryRepositoryDeployRuleMatchLog{ID: id, RuleID: id}, &entity.RegistryUserPermission{ID: id, Action: &accessor.PermissionActionOption{"pull"}, ResourceType: "repository", ResourceValue: name + "/image"}, &entity.RegistryUserPermission{ID: id + 10, Action: &accessor.PermissionActionOption{"pull"}, ResourceType: "namespace", ResourceValue: name}} {
					if err := db.Create(row).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			if mode == "rollback" {
				if err := db.Exec("CREATE TRIGGER deny_namespace_delete BEFORE UPDATE ON ims_registry_namespace BEGIN SELECT RAISE(ABORT, 'denied'); END").Error; err != nil {
					t.Fatal(err)
				}
			}
			err = clearImagesDatabase(context.Background(), db, "team_one", mode == "preview", io.Discard)
			if (err != nil) != (mode == "rollback") {
				t.Fatalf("err=%v", err)
			}
			for _, model := range models {
				var count int64
				if err := db.Model(model).Count(&count).Error; err != nil {
					t.Fatal(err)
				}
				want := int64(4)
				if mode == "delete" {
					want = 2
				}
				if _, ok := model.(*entity.RegistryUserPermission); ok {
					want *= 2
				}
				if count != want {
					t.Errorf("%T count=%d want=%d", model, count, want)
				}
			}
		})
	}
}

func TestClearImagesKeepsSharedDocumentNamespace(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "shared.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&entity.RegistryNamespace{}, &entity.RegistryRepository{}, &entity.RegistryRepositoryTag{}, &entity.RegistryRepositoryDeployRule{}, &entity.RegistryRepositoryDeployRuleMatchLog{}, &entity.RegistryUserPermission{}); err != nil {
		t.Fatal(err)
	}
	actions := accessor.PermissionActionOption{"pull"}
	for _, row := range []any{
		&entity.RegistryNamespace{Name: "team"},
		&entity.RegistryRepository{ResourceType: "repository", Namespace: "team", Name: "image"},
		&entity.RegistryRepository{ResourceType: "document_library", Namespace: "team", Name: "book"},
		&entity.RegistryUserPermission{UserID: 42, ResourceType: "namespace", ResourceValue: "team", Action: &actions},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := clearImagesDatabase(context.Background(), db, "team", false, io.Discard); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&entity.RegistryRepository{}).Where("resource_type = ?", "repository").Count(&count)
	if count != 0 {
		t.Fatal("image not removed")
	}
	db.Model(&entity.RegistryRepository{}).Where("resource_type = ?", "document_library").Count(&count)
	if count != 1 {
		t.Fatal("document removed")
	}
	db.Model(&entity.RegistryNamespace{}).Count(&count)
	if count != 1 {
		t.Fatal("shared namespace removed")
	}
	db.Model(&entity.RegistryUserPermission{}).Count(&count)
	if count != 1 {
		t.Fatal("shared namespace grant removed")
	}
}
