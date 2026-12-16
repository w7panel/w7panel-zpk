package repository

import (
	"context"
	"errors"
	registrycommon "github.com/w7panel/w7panel-zpk/app/registry/logic/common"
	"path/filepath"
	"strings"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	userlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/w7panel/w7panel-zpk/common/types/registry"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupPermissionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	originalQuery := *dao.Q
	t.Cleanup(func() { *dao.Q = originalQuery })
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "permissions.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&entity.RegistryUserPermission{}, &entity.RegistryNamespace{}, &entity.RegistryRepository{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	return db
}

func TestResourcePermissionAnonymousAndErrors(t *testing.T) {
	setupPermissionTestDB(t)
	permissions := registrycommon.ResourcePermission{}
	resource := registrycommon.ResourcePermissionResource{Type: "document_library", Value: "team/book"}
	decision, err := permissions.CheckResource(t.Context(), nil, resource, []string{"pull"})
	if err != nil || decision.Allowed || decision.Explicit {
		t.Fatalf("unconfigured resource: decision=%+v error=%v", decision, err)
	}
	if err := permissions.AddUserPermission(0, resource.Value, registrycommon.PermissionResourceType(resource.Type), accessor.PermissionActionOption{"pull"}); err != nil {
		t.Fatal(err)
	}
	resource.PublicActions = []string{"pull"}
	decision, err = permissions.CheckResource(t.Context(), nil, resource, []string{"pull"})
	if err != nil || !decision.Allowed {
		t.Fatalf("public anonymous pull: decision=%+v error=%v", decision, err)
	}
	decision, err = permissions.CheckResource(t.Context(), nil, resource, []string{"push"})
	if err != nil || decision.Allowed {
		t.Fatalf("public anonymous push: decision=%+v error=%v", decision, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	resource.PublicActions = nil
	decision, err = permissions.CheckResource(ctx, &entity.RegistryUser{ID: 42}, resource, []string{"pull"})
	if !errors.Is(err, context.Canceled) || decision.Allowed {
		t.Fatalf("query error lost: decision=%+v error=%v", decision, err)
	}
}

func TestResourcePermissionAcceptsNewTypes(t *testing.T) {
	setupPermissionTestDB(t)
	permissions := registrycommon.ResourcePermission{}
	resource := registrycommon.ResourcePermissionResource{Type: "custom_resource", Value: "team/example"}
	if err := permissions.AddUserPermission(42, resource.Value, registrycommon.PermissionResourceType(resource.Type), accessor.PermissionActionOption{"push", "pull"}); err != nil {
		t.Fatal(err)
	}
	decision, err := permissions.CheckResource(t.Context(), &entity.RegistryUser{ID: 42}, resource, []string{"pull"})
	if err != nil || !decision.Allowed {
		t.Fatalf("new resource type rejected: decision=%+v error=%v", decision, err)
	}
	if record, err := permissions.GetUserPermission(t.Context(), 42, resource); err != nil || record == nil {
		t.Fatalf("new resource type unavailable: record=%+v error=%v", record, err)
	}
}

func TestResourcePermissionMatchesPublicActions(t *testing.T) {
	for _, test := range []struct {
		name          string
		publicActions []string
		requested     []string
		allowed       bool
	}{
		{name: "private", requested: []string{"pull"}},
		{name: "public pull", publicActions: []string{"pull"}, requested: []string{"pull"}, allowed: true},
		{name: "public push does not imply pull", publicActions: []string{"push"}, requested: []string{"pull"}},
		{name: "fine grained read", publicActions: []string{"read"}, requested: []string{"read"}, allowed: true},
		{name: "read does not imply download", publicActions: []string{"read"}, requested: []string{"download"}},
		{name: "all public actions required", publicActions: []string{"read"}, requested: []string{"read", "download"}},
		{name: "empty request does not grant anonymous access", publicActions: []string{"pull"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			resource := registrycommon.ResourcePermissionResource{
				Type: "document_library", Value: "team/book", PublicActions: test.publicActions,
			}
			decision, err := (registrycommon.ResourcePermission{}).CheckResource(t.Context(), nil, resource, test.requested)
			if err != nil || decision.Allowed != test.allowed {
				t.Fatalf("decision=%+v error=%v, want allowed=%v", decision, err, test.allowed)
			}
		})
	}
}

func TestResourcePermissionCheckPermissionDoesNotInherit(t *testing.T) {
	setupPermissionTestDB(t)
	permissions := registrycommon.ResourcePermission{}
	if err := permissions.AddUserPermission(42, "team", registrycommon.PermissionResourceTypeNamespace, accessor.PermissionActionOption{"push", "pull"}); err != nil {
		t.Fatal(err)
	}
	resource := registrycommon.ResourcePermissionResource{Type: "document_library", Value: "team/book", PublicActions: []string{"pull"}}
	decision := permissions.CheckPermission(resource, nil, []string{"push"})
	if decision.Allowed || decision.Explicit {
		t.Fatalf("bottom layer inherited namespace: %+v", decision)
	}
	actions := accessor.PermissionActionOption{"push"}
	permission := &entity.RegistryUserPermission{UserID: 42, Action: &actions}
	decision = permissions.CheckPermission(resource, permission, []string{"push", "pull"})
	if decision.Allowed || !decision.Explicit {
		t.Fatalf("bottom layer merged public and user actions: %+v", decision)
	}
	decision = permissions.CheckPermission(resource, permission, []string{"push"})
	if !decision.Allowed || !decision.Explicit {
		t.Fatalf("bottom layer ignored prepared user grant: %+v", decision)
	}
}

func TestResourcePermissionUsesBuiltinNamespaceRules(t *testing.T) {
	for _, resourceType := range []string{"document_library", "custom_resource"} {
		for _, test := range []struct {
			name         string
			grantUser    int32
			grantActions []string
			action       string
			allowed      bool
		}{
			{"namespace push", -1, nil, "push", true},
			{"namespace pull", -1, nil, "pull", true},
			{"own exact grant permits push", 42, []string{"push", "pull"}, "push", true},
			{"own exact grant rejects namespace push", 42, []string{"pull"}, "push", false},
			{"own exact grant rejects namespace pull", 42, []string{"push"}, "pull", false},
			{"other grant rejects namespace push", 77, []string{"push", "pull"}, "push", false},
			{"other grant permits namespace pull", 77, []string{"push", "pull"}, "pull", true},
		} {
			t.Run(resourceType+"/"+test.name, func(t *testing.T) {
				setupPermissionTestDB(t)
				permissions := registrycommon.ResourcePermission{}
				resource := registrycommon.ResourcePermissionResource{Type: resourceType, Value: "team/book"}
				if err := permissions.AddUserPermission(42, "team", registrycommon.PermissionResourceTypeNamespace, accessor.PermissionActionOption{"push", "pull"}); err != nil {
					t.Fatal(err)
				}
				if test.grantUser >= 0 {
					if err := permissions.AddUserPermission(test.grantUser, resource.Value, registrycommon.PermissionResourceType(resource.Type), accessor.PermissionActionOption(test.grantActions)); err != nil {
						t.Fatal(err)
					}
				}
				decision, err := permissions.CheckResource(t.Context(), &entity.RegistryUser{ID: 42}, resource, []string{test.action})
				if err != nil || decision.Allowed != test.allowed {
					t.Fatalf("decision=%+v error=%v, want allowed=%v", decision, err, test.allowed)
				}
			})
		}
	}
}

func TestResourcePermissionNamespaceFromFullPath(t *testing.T) {
	for _, test := range []struct {
		name      string
		resource  registrycommon.ResourcePermissionResource
		namespace string
		allowed   bool
	}{
		{"nested resource", registrycommon.ResourcePermissionResource{Type: "custom_resource", Value: "team/manual/book"}, "team", true},
		{"default namespace", registrycommon.ResourcePermissionResource{Type: "custom_resource", Value: "book"}, userlogic.DefaultNamespace, true},
		{"unrelated namespace", registrycommon.ResourcePermissionResource{Type: "custom_resource", Value: "team/book"}, "other", false},
		{"namespace does not inherit again", registrycommon.ResourcePermissionResource{Type: "namespace", Value: "team"}, userlogic.DefaultNamespace, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			setupPermissionTestDB(t)
			permissions := registrycommon.ResourcePermission{}
			if err := permissions.AddUserPermission(42, test.namespace, registrycommon.PermissionResourceTypeNamespace, accessor.PermissionActionOption{"push", "pull"}); err != nil {
				t.Fatal(err)
			}
			decision, err := permissions.CheckResource(t.Context(), &entity.RegistryUser{ID: 42}, test.resource, []string{"push", "pull"})
			if err != nil || decision.Allowed != test.allowed {
				t.Fatalf("decision=%+v error=%v, want allowed=%v", decision, err, test.allowed)
			}
		})
	}
}

func TestRegistryPermissionScopes(t *testing.T) {
	for _, test := range []struct {
		name           string
		namespaceMode  int
		repositoryMode int
		anonymous      bool
		super          bool
		grantType      string
		grantUser      int32
		grantActions   []string
		actions        []string
		allowed        bool
	}{
		{name: "anonymous public read", namespaceMode: registrycommon.VisibleTypePrivate, repositoryMode: registrycommon.VisibleTypePublicRead, anonymous: true, actions: []string{"pull"}, allowed: true},
		{name: "public read rejects push", namespaceMode: registrycommon.VisibleTypePrivate, repositoryMode: registrycommon.VisibleTypePublicRead, anonymous: true, actions: []string{"push", "pull"}},
		{name: "anonymous public write", namespaceMode: registrycommon.VisibleTypePrivate, repositoryMode: registrycommon.VisibleTypePublicWrite, anonymous: true, actions: []string{"push", "pull"}, allowed: true},
		{name: "public push keeps mixed action behavior", namespaceMode: registrycommon.VisibleTypePrivate, repositoryMode: registrycommon.VisibleTypePublicWrite, anonymous: true, actions: []string{"push", "custom"}, allowed: true},
		{name: "public pull keeps mixed action behavior", namespaceMode: registrycommon.VisibleTypePrivate, repositoryMode: registrycommon.VisibleTypePublicRead, anonymous: true, actions: []string{"pull", "custom"}, allowed: true},
		{name: "public read rejects push with custom action", namespaceMode: registrycommon.VisibleTypePrivate, repositoryMode: registrycommon.VisibleTypePublicRead, anonymous: true, actions: []string{"push", "pull", "custom"}},
		{name: "public write rejects unrelated action", namespaceMode: registrycommon.VisibleTypePrivate, repositoryMode: registrycommon.VisibleTypePublicWrite, anonymous: true, actions: []string{"custom"}},
		{name: "public write rejects empty actions", namespaceMode: registrycommon.VisibleTypePrivate, repositoryMode: registrycommon.VisibleTypePublicWrite, anonymous: true},
		{name: "follow namespace", namespaceMode: registrycommon.VisibleTypePublicRead, repositoryMode: registrycommon.VisibleTypeFollowNamespace, anonymous: true, actions: []string{"pull"}, allowed: true},
		{name: "follow namespace write", namespaceMode: registrycommon.VisibleTypePublicWrite, repositoryMode: registrycommon.VisibleTypeFollowNamespace, anonymous: true, actions: []string{"push", "pull"}, allowed: true},
		{name: "follow read namespace rejects push", namespaceMode: registrycommon.VisibleTypePublicRead, repositoryMode: registrycommon.VisibleTypeFollowNamespace, anonymous: true, actions: []string{"push"}},
		{name: "private overrides public namespace", namespaceMode: registrycommon.VisibleTypePublicRead, repositoryMode: registrycommon.VisibleTypePrivate, anonymous: true, actions: []string{"pull"}},
		{name: "first push", namespaceMode: registrycommon.VisibleTypePrivate, grantType: "namespace", grantUser: 42, grantActions: []string{"push", "pull"}, actions: []string{"push", "pull"}, allowed: true},
		{name: "all actions required", namespaceMode: registrycommon.VisibleTypePrivate, repositoryMode: registrycommon.VisibleTypePrivate, grantType: "repository", grantUser: 42, grantActions: []string{"pull"}, actions: []string{"push", "pull"}},
		{name: "foreign grant blocks push", namespaceMode: registrycommon.VisibleTypePrivate, repositoryMode: registrycommon.VisibleTypePrivate, grantType: "repository", grantUser: 77, grantActions: []string{"push", "pull"}, actions: []string{"push"}},
		{name: "foreign grant permits namespace pull", namespaceMode: registrycommon.VisibleTypePrivate, repositoryMode: registrycommon.VisibleTypePrivate, grantType: "repository", grantUser: 77, grantActions: []string{"push", "pull"}, actions: []string{"pull"}, allowed: true},
		{name: "super user", namespaceMode: registrycommon.VisibleTypePrivate, repositoryMode: registrycommon.VisibleTypePrivate, super: true, actions: []string{"push", "pull"}, allowed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			setupPermissionTestDB(t)
			if err := dao.Q.RegistryNamespace.Create(&entity.RegistryNamespace{Name: "team", VisibleType: int32(test.namespaceMode)}); err != nil {
				t.Fatal(err)
			}
			if test.repositoryMode != 0 {
				if err := dao.Q.RegistryRepository.Create(&entity.RegistryRepository{Name: "book", Namespace: "team", VisibleType: int32(test.repositoryMode)}); err != nil {
					t.Fatal(err)
				}
			}
			if test.grantType != "" {
				value := "team"
				if test.grantType == "repository" {
					value = "team/book"
					if err := (registrycommon.ResourcePermission{}).AddUserPermission(42, "team", registrycommon.PermissionResourceTypeNamespace, accessor.PermissionActionOption{"push", "pull"}); err != nil {
						t.Fatal(err)
					}
				}
				if err := (registrycommon.ResourcePermission{}).AddUserPermission(test.grantUser, value, registrycommon.PermissionResourceType(test.grantType), accessor.PermissionActionOption(test.grantActions)); err != nil {
					t.Fatal(err)
				}
			}
			user := &entity.RegistryUser{ID: 42}
			if test.anonymous {
				user = nil
			} else if test.super {
				user.Type = userlogic.UserTypeSuperAdminForRegistry
			}
			err := checkLegacyImageScopes(t, t.Context(), user, []registry.PermissionScope{{Type: "repository", Name: "team/book", Actions: test.actions}})
			if (err == nil) != test.allowed {
				t.Fatalf("error=%v, want allowed=%v", err, test.allowed)
			}
		})
	}
}

func TestRegistryPermissionPreservesUserQueries(t *testing.T) {
	for _, test := range []struct {
		name    string
		action  string
		allowed bool
	}{
		{"pull uses namespace without checking other grants", "pull", true},
		{"push checks configured grants before namespace", "push", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := setupPermissionTestDB(t)
			if err := dao.Q.RegistryNamespace.Create(&entity.RegistryNamespace{Name: "team", VisibleType: int32(registrycommon.VisibleTypePrivate)}); err != nil {
				t.Fatal(err)
			}
			if err := dao.Q.RegistryRepository.Create(&entity.RegistryRepository{Name: "book", Namespace: "team", VisibleType: int32(registrycommon.VisibleTypePrivate)}); err != nil {
				t.Fatal(err)
			}
			permissions := registrycommon.Auth{}
			if err := (registrycommon.ResourcePermission{}).AddUserPermission(42, "team", registrycommon.PermissionResourceTypeNamespace, accessor.PermissionActionOption{"push", "pull"}); err != nil {
				t.Fatal(err)
			}
			if err := (registrycommon.ResourcePermission{}).AddUserPermission(77, "team/book", registrycommon.PermissionResourceTypeRepository, accessor.PermissionActionOption{"push", "pull"}); err != nil {
				t.Fatal(err)
			}
			var queries []string
			if err := db.Callback().Query().After("gorm:query").Register("test:permission_queries", func(tx *gorm.DB) {
				if tx.Statement.Table == (&entity.RegistryUserPermission{}).TableName() {
					queries = append(queries, tx.Statement.SQL.String())
				}
			}); err != nil {
				t.Fatal(err)
			}
			err := permissions.CheckScopes(t.Context(), &entity.RegistryUser{ID: 42}, []registry.PermissionScope{{Type: "repository", Name: "team/book", Actions: []string{test.action}}})
			if (err == nil) != test.allowed {
				t.Fatalf("error=%v, want allowed=%v", err, test.allowed)
			}
			if len(queries) != 2 {
				t.Fatalf("want two permission queries, got %v", queries)
			}
			for _, query := range queries {
				if !strings.Contains(query, "LIMIT 1") {
					t.Fatalf("permission query loaded multiple grants: %s", query)
				}
			}
			if !strings.Contains(queries[0], "`user_id` =") {
				t.Fatalf("repository query lost current user filter: %s", queries[0])
			}
			if test.action == "pull" && !strings.Contains(queries[1], "`user_id` =") {
				t.Fatalf("namespace query lost current user filter: %s", queries[1])
			}
			if test.action == "push" && strings.Contains(queries[1], "`user_id` =") {
				t.Fatalf("configured check must include grants for any user: %s", queries[1])
			}
		})
	}
}

func TestRegistryPermissionDoesNotUseAnonymousGrants(t *testing.T) {
	setupPermissionTestDB(t)
	if err := dao.Q.RegistryNamespace.Create(&entity.RegistryNamespace{Name: "team", VisibleType: int32(registrycommon.VisibleTypePrivate)}); err != nil {
		t.Fatal(err)
	}
	if err := dao.Q.RegistryRepository.Create(&entity.RegistryRepository{Name: "book", Namespace: "team", VisibleType: int32(registrycommon.VisibleTypePrivate)}); err != nil {
		t.Fatal(err)
	}
	if err := (registrycommon.ResourcePermission{}).AddUserPermission(0, "team/book", registrycommon.PermissionResourceTypeRepository, accessor.PermissionActionOption{"push", "pull"}); err != nil {
		t.Fatal(err)
	}
	for _, user := range []*entity.RegistryUser{nil, {ID: 42}, {ID: 42, Role: userlogic.UserRoleFounder}} {
		if err := checkLegacyImageScopes(t, t.Context(), user, []registry.PermissionScope{{Type: "repository", Name: "team/book", Actions: []string{"pull"}}}); err == nil {
			t.Fatalf("private registry granted access outside original user rules: %+v", user)
		}
	}
}

func TestRegistryPermissionUsesFirstUserGrant(t *testing.T) {
	setupPermissionTestDB(t)
	if err := dao.Q.RegistryNamespace.Create(&entity.RegistryNamespace{Name: "team", VisibleType: int32(registrycommon.VisibleTypePrivate)}); err != nil {
		t.Fatal(err)
	}
	if err := dao.Q.RegistryRepository.Create(&entity.RegistryRepository{Name: "book", Namespace: "team", VisibleType: int32(registrycommon.VisibleTypePrivate)}); err != nil {
		t.Fatal(err)
	}
	permissions := registrycommon.Auth{}
	for _, actions := range []accessor.PermissionActionOption{{"pull"}, {"push", "pull"}} {
		if err := (registrycommon.ResourcePermission{}).AddUserPermission(42, "team/book", registrycommon.PermissionResourceTypeRepository, actions); err != nil {
			t.Fatal(err)
		}
	}
	if err := permissions.CheckScopes(t.Context(), &entity.RegistryUser{ID: 42}, []registry.PermissionScope{{Type: "repository", Name: "team/book", Actions: []string{"push"}}}); err == nil {
		t.Fatal("registry combined duplicate grants instead of using the first user grant")
	}
}

func checkLegacyImageScopes(t *testing.T, ctx context.Context, user *entity.RegistryUser, scopes []registry.PermissionScope) error {
	t.Helper()
	db := dao.Q.RegistryRepository.WithContext(ctx).UnderlyingDB().Session(&gorm.Session{NewDB: true})
	if err := (registrycommon.Resource{}).MigrateLegacy(db); err != nil {
		return err
	}
	return (registrycommon.Auth{}).CheckScopes(ctx, user, scopes)
}
