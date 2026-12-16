package common

import (
	"path/filepath"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	userlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/w7panel/w7panel-zpk/common/types/registry"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupResourceRoleDB(t *testing.T) {
	t.Helper()
	old := *dao.Q
	t.Cleanup(func() { *dao.Q = old })
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "roles.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&entity.RegistryRepository{}, &entity.RegistryNamespace{}, &entity.RegistryUserPermission{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
}

func TestResourceCheckDoesNotGrantBusinessRoles(t *testing.T) {
	setupResourceRoleDB(t)
	resource := ResourcePermissionResource{Type: "document_library", Value: "app_doc/demo"}
	if err := (Resource{}).Set(t.Context(), resource, 42, VisibleTypePrivate); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{"user", "founder", "super"} {
		t.Run(role, func(t *testing.T) {
			user := &entity.RegistryUser{ID: 77, Role: role}
			decision, err := (Resource{}).Check(t.Context(), user, resource, []string{"pull"})
			if err != nil || decision.Allowed {
				t.Fatalf("role alone granted access: %+v %v", decision, err)
			}
		})
	}
	if err := (ResourcePermission{}).AddUserPermission(77, resource.Value, PermissionResourceType(resource.Type), accessor.PermissionActionOption{"pull"}); err != nil {
		t.Fatal(err)
	}
	decision, err := (Resource{}).Check(t.Context(), &entity.RegistryUser{ID: 77, Role: "founder"}, resource, []string{"pull"})
	if err != nil || !decision.Allowed {
		t.Fatalf("explicit grant rejected: %+v %v", decision, err)
	}
	decision, err = (Resource{}).Check(t.Context(), &entity.RegistryUser{ID: 77, Role: "founder"}, resource, []string{"push"})
	if err != nil || decision.Allowed {
		t.Fatalf("read grant allowed push: %+v %v", decision, err)
	}
}

func TestResourceCheckRegistrySuperAdmin(t *testing.T) {
	setupResourceRoleDB(t)
	repo := ResourcePermissionResource{Type: "repository", Value: "app/id_photos"}
	doc := ResourcePermissionResource{Type: "document_library", Value: "app_doc/demo"}
	ns := ResourcePermissionResource{Type: "namespace", Value: "app"}
	for _, resource := range []ResourcePermissionResource{repo, doc, ns} {
		if err := (Resource{}).Set(t.Context(), resource, 42, VisibleTypePrivate); err != nil {
			t.Fatal(err)
		}
	}
	admin := &entity.RegistryUser{ID: 77, Type: userlogic.UserTypeSuperAdminForRegistry}
	for _, tc := range []struct {
		user     *entity.RegistryUser
		resource ResourcePermissionResource
		actions  []string
		allowed  bool
	}{
		{admin, repo, []string{"push"}, true},
		{admin, repo, []string{"pull"}, true},
		{admin, repo, []string{"pull", "push"}, true},
		{admin, repo, []string{"pull", "delete"}, true},
		{admin, repo, nil, true},
		{admin, doc, []string{"push"}, true},
		{admin, ns, []string{"push"}, true},
		{&entity.RegistryUser{ID: 80}, ns, []string{"push"}, false},
		{&entity.RegistryUser{ID: 80}, doc, []string{"push"}, false},
		{&entity.RegistryUser{ID: 80}, repo, []string{"pull", "delete"}, false},
		{nil, repo, []string{"pull"}, false},
		{&entity.RegistryUser{ID: 78, Role: "super"}, repo, []string{"push"}, false},
		{&entity.RegistryUser{ID: 79, Role: "founder"}, repo, []string{"push"}, false},
	} {
		got, err := (Resource{}).Check(t.Context(), tc.user, tc.resource, tc.actions)
		if err != nil || got.Allowed != tc.allowed || got.Explicit {
			t.Errorf("Resource.Check: resource=%s actions=%v: got %+v, err=%v", tc.resource.Type, tc.actions, got, err)
		}
		direct, err := (ResourcePermission{}).CheckResource(t.Context(), tc.user, tc.resource, tc.actions)
		if err != nil || direct.Allowed || direct.Explicit {
			t.Errorf("CheckResource: resource=%s actions=%v: got %+v, err=%v", tc.resource.Type, tc.actions, direct, err)
		}
	}
}

func TestRegistrySuperAdminFirstPushWithoutNamespace(t *testing.T) {
	setupResourceRoleDB(t)
	admin := &entity.RegistryUser{ID: 77, Type: userlogic.UserTypeSuperAdminForRegistry}
	scope := registry.PermissionScope{Type: "repository", Name: "missing/new", Actions: []string{"push", "pull"}}
	if err := (Auth{}).CheckScopes(t.Context(), admin, []registry.PermissionScope{scope}); err != nil {
		t.Fatal(err)
	}
	resource := ResourcePermissionResource{Type: scope.Type, Value: scope.Name}
	if got, err := (Resource{}).Check(t.Context(), admin, resource, scope.Actions); err != nil || !got.Allowed || got.Explicit {
		t.Fatalf("admin must pass before namespace lookup: %+v, %v", got, err)
	}
	if got, err := (Resource{}).Check(t.Context(), &entity.RegistryUser{ID: 78}, resource, scope.Actions); err == nil || got.Allowed {
		t.Fatalf("ordinary user must preserve namespace lookup errors: %+v, %v", got, err)
	}
}
