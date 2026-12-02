package common

import (
	"path/filepath"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestResourceCheckDoesNotGrantBusinessRoles(t *testing.T) {
	old := *dao.Q
	t.Cleanup(func() { *dao.Q = old })
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "roles.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	if err := db.AutoMigrate(&entity.RegistryRepository{}, &entity.RegistryNamespace{}, &entity.RegistryUserPermission{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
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
