package formula

import (
	"context"
	"encoding/json"
	"github.com/docker/distribution/registry/auth/token"
	"github.com/docker/libtrust"
	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	permissioncontroller "github.com/w7panel/w7panel-zpk/app/registry/http/controller/openapi"

	registrycommon "github.com/w7panel/w7panel-zpk/app/registry/logic/common"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/w7panel/w7panel-zpk/common/function"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	"github.com/w7panel/w7panel-zpk/common/service/w7/base"
	permissionsdk "github.com/w7panel/w7panel-zpk/common/service/w7/permission"
	"github.com/w7panel/w7panel-zpk/common/types/registry"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"github.com/we7coreteam/w7-rangine-go/v2/src/core/err_handler"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestArtifactRepositoryPermissions(t *testing.T) {
	previousQ, previousConfig := *dao.Q, facade.Config
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "permissions.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { *dao.Q = previousQ; facade.Config = previousConfig; sqlDB.Close() })
	if err := db.AutoMigrate(&entity.RegistryUser{}, &entity.RegistryRepository{}, &entity.RegistryNamespace{}, &entity.RegistryUserPermission{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	facade.Config = viper.New()
	facade.Config.Set("setting.depot.oci_namespace", "app")
	db.Create(&entity.RegistryNamespace{Name: "app", VisibleType: 1})
	startArtifactPermissionService(t, db)
	permission := w7.PermissionSdk
	set := func(visible int32) {
		t.Helper()
		if err := w7.PermissionSdk.SetResource(context.Background(), permissionsdk.Resource{Type: "repository", Value: "app/demo_app"}, 7, visible); err != nil {
			t.Fatal(err)
		}
		if err := permission.Add(t.Context(), permissionsdk.Grant{UserID: 7, Resource: permissionsdk.Resource{Type: "repository", Value: "app/demo_app"}, Actions: []string{"pull", "push"}}); err != nil {
			t.Fatal(err)
		}
	}
	scopes := []registry.PermissionScope{{Type: "repository", Name: "app/demo_app", Actions: []string{"pull"}}}
	check := registrycommon.Auth{}
	set(4)
	if check.CheckScopes(t.Context(), nil, scopes) != nil {
		t.Fatal("public artifact denied anonymous pull")
	}
	set(1)
	if check.CheckScopes(t.Context(), nil, scopes) == nil {
		t.Fatal("private artifact allowed anonymous pull")
	}
	if check.CheckScopes(t.Context(), &entity.RegistryUser{ID: 7}, scopes) != nil {
		t.Fatal("owner cannot pull")
	}
	if check.CheckScopes(t.Context(), &entity.RegistryUser{ID: 8}, scopes) == nil {
		t.Fatal("unrelated user can pull")
	}
	records, err := dao.Q.RegistryUserPermission.Find()
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.UserID == 0 {
			t.Fatal("public grant written")
		}
	}
	for _, test := range []struct {
		id      int32
		allowed bool
	}{{0, false}, {7, true}, {8, false}} {
		allowed, err := w7.PermissionSdk.Check(t.Context(), test.id, permissionsdk.Resource{Type: "repository", Value: "app/demo_app"}, "pull", "")
		if err != nil || allowed != test.allowed {
			t.Fatalf("permission API check user %d: %v %v", test.id, allowed, err)
		}
	}
}
func TestArtifactRegistryBearerToken(t *testing.T) {
	oldConfig, oldPrivate, oldPublic := facade.Config, registrycommon.PermissionPrivateKey, registrycommon.PermissionPublicKey
	facade.Config = viper.New()
	facade.Config.Set("registry_cli.default.oauth.issuer", "test-issuer")
	key, err := libtrust.GenerateRSA2048PrivateKey()
	if err != nil {
		t.Fatal(err)
	}
	registrycommon.PermissionPrivateKey = key
	registrycommon.PermissionPublicKey = key.PublicKey()
	t.Cleanup(func() {
		facade.Config = oldConfig
		registrycommon.PermissionPrivateKey = oldPrivate
		registrycommon.PermissionPublicKey = oldPublic
	})
	permission := registrycommon.Auth{}
	scope := registry.PermissionScope{Type: "repository", Name: "app/demo_app", Actions: []string{"pull"}}
	raw, err := permission.CreateToken(&entity.RegistryUser{Username: "reader"}, []registry.PermissionScope{scope})
	if err != nil {
		t.Fatal(err)
	}
	if err := permission.VerifyToken(raw, scope); err != nil {
		t.Fatal(err)
	}
	other := scope
	other.Name = "app/other"
	if permission.VerifyToken(raw, other) == nil {
		t.Fatal("accepted another repository")
	}
	push := scope
	push.Actions = []string{"push"}
	if permission.VerifyToken(raw, push) == nil {
		t.Fatal("accepted ungranted push")
	}
	if permission.VerifyToken(raw+"invalid", scope) == nil {
		t.Fatal("accepted forged signature")
	}
	parsed, _ := token.NewToken(raw)
	for _, invalid := range []string{"expired", "audience", "issuer"} {
		claims := *parsed.Claims
		switch invalid {
		case "expired":
			claims.Expiration = time.Now().Add(-time.Hour).Unix()
		case "audience":
			claims.Audience = "other"
		case "issuer":
			claims.Issuer = "other"
		}
		data, _ := json.Marshal(claims)
		payload := strings.Split(raw, ".")[0] + "." + function.JoseBase64UrlEncode(data)
		signature, _, err := key.Sign(strings.NewReader(payload), 0)
		if err != nil {
			t.Fatal(err)
		}
		signed := payload + "." + function.JoseBase64UrlEncode(signature)
		if permission.VerifyToken(signed, scope) == nil {
			t.Fatal("accepted " + invalid + " token")
		}
	}
}

func TestArtifactCreationGrantsOwner(t *testing.T) {
	previousQ, previousConfig := *dao.Q, facade.Config
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "creation.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { *dao.Q = previousQ; facade.Config = previousConfig; sqlDB.Close() })
	if err := db.AutoMigrate(&entity.Formula{}, &entity.Version{}, &entity.RegistryRepository{}, &entity.RegistryUserPermission{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	facade.Config = viper.New()
	facade.Config.Set("setting.depot.oci_namespace", "app")
	startArtifactPermissionService(t, db)
	depot := &Depot{basePath: t.TempDir()}
	if err := depot.AddFormula("new-app", "1.0", &entity.RegistryUser{ID: 7}); err != nil {
		t.Fatal(err)
	}
	var repo entity.RegistryRepository
	if err := db.Where(&entity.RegistryRepository{Namespace: "app", Name: "new_app"}).First(&repo).Error; err != nil {
		t.Fatal(err)
	}
	if repo.UserID != 7 || repo.VisibleType != registrycommon.VisibleTypePublicRead {
		t.Fatalf("wrong default repo: %+v", repo)
	}
	var grant entity.RegistryUserPermission
	if err := db.Where(&entity.RegistryUserPermission{UserID: 7, ResourceType: "repository", ResourceValue: "app/new_app"}).First(&grant).Error; err != nil {
		t.Fatal(err)
	}
	if grant.Action == nil || len(*grant.Action) != 2 {
		t.Fatalf("owner grant missing: %+v", grant)
	}
	if err := depot.AddFormula("new-app", "1.0", &entity.RegistryUser{ID: 7}); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Model(&entity.RegistryUserPermission{}).Count(&count)
	if count != 1 {
		t.Fatal("duplicate owner grants")
	}
	for _, kind := range []string{"docker", "tradition", "app-plugin", "system-image", "cloud-desktop", "gateway-plugin", "metrics-plugin"} {
		t.Run(kind, func(t *testing.T) {
			name := "demo-" + kind
			user := &entity.RegistryUser{ID: 7}
			if err := depot.AddFormulaWithType(name, "1.0.0", user, kind); err != nil {
				t.Fatal(err)
			}
			row := GetFormulaByName(name)
			if row == nil {
				t.Fatal("missing artifact")
			}
			content, err := depot.rootManifestContent(row)
			if err != nil {
				t.Fatal(err)
			}
			manifest, err := ParseFormulaManifest(string(content), nil)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "gateway-plugin" && !manifest.Platform.GatewayPlugin.Supports.Global {
				t.Fatal("gateway plugin must default to global support")
			}
			if manifest.Application.Type != kind || manifest.Application.Identifie != name || manifest.Application.InstallOnlyOnce != (kind == "gateway-plugin") {
				t.Fatalf("wrong initial manifest: %s", content)
			}
			if err := depot.AddFormulaWithType(name, "1.0.0", user, kind); err != nil {
				t.Fatal(err)
			}
			if err := depot.AddFormulaWithType(name, "1.0.0", &entity.RegistryUser{ID: 8}, kind); err != ErrFormulaTypeConflict {
				t.Fatalf("other owner: %v", err)
			}
		})
	}
}

func startArtifactPermissionService(t *testing.T, db *gorm.DB) {
	t.Helper()
	oldHandler := err_handler.DefaultHandler
	err_handler.SetHandler(func(error) {})
	t.Cleanup(func() { err_handler.SetHandler(oldHandler) })
	oldSDK := w7.PermissionSdk
	t.Cleanup(func() { w7.PermissionSdk = oldSDK })
	if err := db.AutoMigrate(&entity.RegistryUser{}, &entity.RegistryNamespace{}); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&[]entity.RegistryUser{{ID: 7, Username: "owner", Role: "user"}, {ID: 8, Username: "other", Role: "user"}}).Error; err != nil {
		t.Fatal(err)
	}
	signer := base.Base{Appid: "test-app", Secret: "test-secret"}
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.POST("/zpk/v2/openapi/resource/get", permissioncontroller.Resource{}.Get)
	engine.POST("/zpk/v2/openapi/resource/set", permissioncontroller.Resource{}.Set)
	engine.POST("/zpk/v2/openapi/permission/add", permissioncontroller.ResourcePermission{}.Add)
	engine.POST("/zpk/v2/openapi/namespace/get", permissioncontroller.NamespaceService{}.Get)
	engine.POST("/zpk/v2/openapi/namespace/create", permissioncontroller.NamespaceService{}.Create)
	engine.POST("/zpk/v2/openapi/resource/check", permissioncontroller.Resource{}.Check)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := signer.Verify(r); err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}
		engine.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	w7.PermissionSdk = permissionsdk.New(server.URL, signer.Appid, signer.Secret)
}

func TestDevelopmentTypeTracksCurrentRoot(t *testing.T) {
	depot := &Depot{basePath: t.TempDir()}
	row := &entity.Formula{Name: "test-app", VersionLatestID: 1}
	write := func(version int32, file, kind string) {
		t.Helper()
		f := &Formula{Name: row.Name, VersionId: version}
		if err := depot.SaveManifestFile(f, file, "application: {type: "+kind+"}"); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		got, err := depot.developmentType(row)
		if err != nil || got != want {
			t.Fatalf("got %q, %v, want %q", got, err, want)
		}
	}
	write(1, "manifest.yaml", "helm")
	write(2, "manifest.yaml", "metrics-plugin")
	check("docker")
	write(1, "child/manifest.yaml", "gateway-plugin")
	check("docker")
	row.VersionLatestID = 2
	check("metrics-plugin")
	write(2, "manifest.yaml", "app-plugin")
	check("app-plugin")
	row.VersionLatestID = 1
	check("docker")
}
