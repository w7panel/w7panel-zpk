package logic

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	EventBus "github.com/asaskevich/EventBus"
	"github.com/gin-gonic/gin"
	"github.com/golobby/container/v3"
	"github.com/opencontainers/go-digest"
	"github.com/opencontainers/image-spec/specs-go"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/spf13/viper"
	permissioncontroller "github.com/w7panel/w7panel-zpk/app/registry/http/controller/openapi"
	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/app/respo/logic/helm"
	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	"github.com/w7panel/w7panel-zpk/common/service/w7/base"
	documentsdk "github.com/w7panel/w7panel-zpk/common/service/w7/document"
	permissionsdk "github.com/w7panel/w7panel-zpk/common/service/w7/permission"
	"github.com/w7panel/w7panel-zpk/common/types/registry"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"github.com/we7coreteam/w7-rangine-go/v2/src/core/err_handler"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPushedApplicationPublication(t *testing.T) {
	helm.InitFormulaHelmPackQueue()
	for _, test := range []struct {
		name       string
		publish    bool
		actor      string
		newApp     bool
		unowned    bool
		stale      bool
		nonApp     bool
		market     bool
		wantStatus int32
		wantBuild  bool
	}{
		{name: "upload only", actor: "owner", wantStatus: -1},
		{name: "owner publishes", publish: true, actor: "owner", wantStatus: 2, wantBuild: true},
		{name: "admin publishes", publish: true, actor: "admin", wantStatus: 2, wantBuild: true},
		{name: "admin publishes unowned app", publish: true, actor: "admin", unowned: true, wantStatus: 2, wantBuild: true},
		{name: "other user denied", publish: true, actor: "other", wantStatus: -1},
		{name: "anonymous denied", publish: true, wantStatus: -1},
		{name: "new app restores uploaded manifest", publish: true, actor: "owner", newApp: true, wantStatus: 2, wantBuild: true},
		{name: "stale callback ignored", publish: true, actor: "owner", stale: true, wantStatus: -1},
		{name: "publication uses marker", publish: true, actor: "owner", nonApp: true, wantStatus: 2, wantBuild: true},
		{name: "market binding required", publish: true, actor: "owner", market: true, wantStatus: 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			db, err := gorm.Open(sqlite.Open(filepath.Join(root, "test.db")), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
			if err != nil {
				t.Fatal(err)
			}
			sqlDB, err := db.DB()
			if err != nil {
				t.Fatal(err)
			}
			oldQ, oldConfig, oldContainer, oldEvent := *dao.Q, facade.Config, facade.Container, facade.Event
			dao.SetDefault(db)
			facade.Config, facade.Container, facade.Event = viper.New(), container.New(), EventBus.New()
			t.Cleanup(func() {
				*dao.Q, facade.Config, facade.Container, facade.Event = oldQ, oldConfig, oldContainer, oldEvent
				_ = sqlDB.Close()
			})
			if err := db.AutoMigrate(&entity.Formula{}, &entity.Version{}, &entity.RegistryUser{}, &entity.Tag{}, &entity.TagFormula{}, &entity.RegistryRepository{}, &entity.RegistryNamespace{}, &entity.RegistryUserPermission{}); err != nil {
				t.Fatal(err)
			}
			if err := db.Create(&[]entity.RegistryUser{{ID: 7, Username: "owner"}, {ID: 8, Username: "other"}, {ID: 9, Username: "admin", Role: commonlogic.UserRoleSuper}}).Error; err != nil {
				t.Fatal(err)
			}
			ownerID, documentID := int32(7), int32(7)
			if test.unowned {
				ownerID, documentID = 0, 11
				if err := db.Create(&entity.RegistryUser{ID: documentID, Username: "registry-admin", Type: commonlogic.UserTypeSuperAdminForRegistry}).Error; err != nil {
					t.Fatal(err)
				}
			}
			if !test.newApp {
				app := &entity.Formula{ID: 1, Name: "demo", Title: "Demo", UserID: ownerID, VersionLatestID: 1, Setting: &accessor.FormulaSettingOption{SupportAutoPublishToZpkMarket: test.market}}
				version := &entity.Version{ID: 1, FormulaID: 1, Name: "1.0.0", PublishStatus: -1, PublishFailReason: "previous failure"}
				for _, value := range []any{app, version} {
					if err := db.Create(value).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			for name, content := range map[string]string{"Formula/demo/files/README.md": "demo", "icon/demo.icon.jpg": "icon"} {
				filename := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filename, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			files, _ := json.Marshal(map[string]string{"manifest.yaml": "application:\n  identifie: demo\n  name: Uploaded\n  type: docker\nplatform:\n  container:\n    image: nginx:alpine\n"})
			blobDigest := digest.FromBytes(files)
			manifest := v1.Manifest{Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: v1.MediaTypeImageManifest, ArtifactType: "application/vnd.w7.files.v1+tar", Layers: []v1.Descriptor{{MediaType: commonlogic.MediaTypeFilesJson, Digest: blobDigest, Size: int64(len(files))}}}
			if test.publish {
				manifest.Annotations = map[string]string{"w7.cc/auto_publish": "true"}
			}
			if test.nonApp {
				manifest.ArtifactType = ""
			}
			manifestBytes, _ := json.Marshal(manifest)
			manifestDigest := digest.FromBytes(manifestBytes)
			var writes atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet && r.Method != http.MethodHead {
					writes.Add(1)
					http.Error(w, "unexpected upload", http.StatusMethodNotAllowed)
					return
				}
				var content []byte
				switch r.URL.Path {
				case "/v2/zpk_oci/demo/manifests/1.0.0", "/v2/zpk_oci/demo/manifests/" + manifestDigest.String():
					content = manifestBytes
					w.Header().Set("Content-Type", v1.MediaTypeImageManifest)
					w.Header().Set("Docker-Content-Digest", manifestDigest.String())
				case "/v2/zpk_oci/demo/blobs/" + blobDigest.String():
					content = files
					w.Header().Set("Content-Type", "application/octet-stream")
					w.Header().Set("Docker-Content-Digest", blobDigest.String())
				default:
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(content)))
				if r.Method != http.MethodHead {
					_, _ = w.Write(content)
				}
			}))
			t.Cleanup(server.Close)
			facade.Config.Set("registry_cli.default.url", server.URL)
			facade.Config.Set("setting.depot.oci_namespace", "zpk_oci")
			facade.Config.Set("setting.depot.storage.local.path", root)
			if err := formulalogic.RegisterDepot(); err != nil {
				t.Fatal(err)
			}
			oldSDK, oldHandler := w7.PermissionSdk, err_handler.DefaultHandler
			err_handler.SetHandler(func(error) {})
			t.Cleanup(func() { w7.PermissionSdk = oldSDK; err_handler.SetHandler(oldHandler) })
			gin.SetMode(gin.TestMode)
			api := gin.New()
			api.POST("/zpk/v2/openapi/resource/set", permissioncontroller.Resource{}.Set)
			api.POST("/zpk/v2/openapi/permission/add", permissioncontroller.ResourcePermission{}.Add)
			api.POST("/zpk/v2/openapi/namespace/get", permissioncontroller.NamespaceService{}.Get)
			api.POST("/zpk/v2/openapi/namespace/create", permissioncontroller.NamespaceService{}.Create)
			api.POST("/doc/openapi/library/create", func(c *gin.Context) {
				var body struct {
					UserID int32 `json:"user_id"`
					documentsdk.CreateLibrary
				}
				if err := c.ShouldBindJSON(&body); err != nil || body.UserID != documentID || body.OwnerID != documentID || body.Ref != "app/demo" {
					t.Errorf("unexpected document owner: user=%d owner=%d ref=%q err=%v", body.UserID, body.OwnerID, body.Ref, err)
				}
				c.JSON(http.StatusOK, gin.H{"data": "success"})
			})
			signer := base.Base{Appid: "test-app", Secret: "test-secret"}
			permissionServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := signer.Verify(r); err != nil {
					http.Error(w, err.Error(), 401)
					return
				}
				api.ServeHTTP(w, r)
			}))
			t.Cleanup(permissionServer.Close)
			oldDocument := w7.DocumentSdk
			t.Cleanup(func() { w7.DocumentSdk = oldDocument })
			w7.DocumentSdk = documentsdk.New(permissionServer.URL, signer.Appid, signer.Secret)
			w7.PermissionSdk = permissionsdk.New(permissionServer.URL, signer.Appid, signer.Secret)
			payload := registry.RegistryRepositoryWebHookPayLoad{Event: registry.Event{Target: registry.Target{Repository: "zpk_oci/demo", Tag: "1.0.0", Digest: manifestDigest.String()}}}
			payload.Event.Actor.Name = test.actor
			if test.stale {
				payload.Event.Target.Digest = digest.FromString("older upload").String()
			}
			FormulaPublish{}.OnRepositoryPushed(payload)
			if test.newApp {
				var owner entity.RegistryUserPermission
				if err := db.Where(&entity.RegistryUserPermission{UserID: 7, ResourceType: "repository", ResourceValue: "zpk_oci/demo"}).First(&owner).Error; err != nil {
					t.Fatal(err)
				}
				if owner.Action == nil || len(*owner.Action) != 2 {
					t.Fatal("new application owner grant missing")
				}
			}
			deadline := time.Now().Add(5 * time.Second)
			for helm.IsFormulaHelmPackPending("demo", "1.0.0") {
				if time.Now().After(deadline) {
					t.Fatal("Helm build did not complete")
				}
				time.Sleep(10 * time.Millisecond)
			}
			version, err := dao.Q.Version.Where(dao.Q.Version.Name.Eq("1.0.0")).First()
			if err != nil || version.PublishStatus != test.wantStatus {
				t.Fatalf("version = %+v, err = %v, want status %d", version, err, test.wantStatus)
			}
			if test.wantBuild {
				if version.PublishFailReason != "" {
					t.Fatalf("stale failure was not cleared: %s", version.PublishFailReason)
				}
				content, err := os.ReadFile(filepath.Join(root, "Formula/demo", fmt.Sprint(version.ID), "files/manifest.yaml"))
				if err != nil || !strings.Contains(string(content), "Uploaded") {
					t.Fatalf("uploaded manifest was not restored: %s, %v", content, err)
				}
				if _, err := os.Stat(filepath.Join(root, "Helm", fmt.Sprintf("demo-%d.tgz", version.ID))); err != nil {
					t.Fatalf("missing published Helm archive: %v", err)
				}
			}
			if test.market && !strings.Contains(version.PublishFailReason, "绑定微擎云端账号") {
				t.Fatalf("missing market failure reason: %s", version.PublishFailReason)
			}
			if writes.Load() != 0 {
				t.Fatalf("publication re-uploaded OCI: %d writes", writes.Load())
			}
		})
	}
}
