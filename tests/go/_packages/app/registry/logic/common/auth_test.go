package common

import (
	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/w7panel/w7panel-zpk/common/types/registry"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"path/filepath"
	"testing"
)

func TestResourceScopesUseDeclaredType(t *testing.T) {
	oldQ := *dao.Q
	t.Cleanup(func() { *dao.Q = oldQ })
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "scopes.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	t.Cleanup(func() { sqlDB.Close() })
	if err := db.AutoMigrate(&entity.RegistryRepository{}, &entity.RegistryNamespace{}, &entity.RegistryUserPermission{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	if err := db.Create(&entity.RegistryNamespace{Name: "team", VisibleType: VisibleTypePrivate}).Error; err != nil {
		t.Fatal(err)
	}
	resource := ResourcePermissionResource{Type: "document_library", Value: "team/book"}
	if err := (Resource{}).Set(t.Context(), resource, 42, VisibleTypePublicRead); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		resourceType, action string
		user                 *entity.RegistryUser
		allowed              bool
	}{
		{"document_library", "pull", nil, true},
		{"document_library", "push", nil, false},
		{"repository", "pull", nil, false},
		{"custom_resource", "pull", nil, false},
	} {
		err := (Auth{}).CheckScopes(t.Context(), test.user, []registry.PermissionScope{{Type: test.resourceType, Name: "team/book", Actions: []string{test.action}}})
		if (err == nil) != test.allowed {
			t.Fatalf("%s %s: %v", test.resourceType, test.action, err)
		}
	}
	if err := (Resource{}).Set(t.Context(), resource, 42, VisibleTypePrivate); err != nil {
		t.Fatal(err)
	}
	if err := (ResourcePermission{}).AddUserPermission(42, resource.Value, PermissionResourceType(resource.Type), accessor.PermissionActionOption{"pull", "push", "download"}); err != nil {
		t.Fatal(err)
	}
	owner := &entity.RegistryUser{ID: 42}
	if err := (Auth{}).CheckScopes(t.Context(), owner, []registry.PermissionScope{{Type: resource.Type, Name: resource.Value, Actions: []string{"download"}}}); err != nil {
		t.Fatal(err)
	}
	if err := (Auth{}).CheckScopes(t.Context(), owner, []registry.PermissionScope{{Type: "repository", Name: resource.Value, Actions: []string{"download"}}}); err == nil {
		t.Fatal("grant leaked to another resource type")
	}
}
