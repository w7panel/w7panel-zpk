package command

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mattn/go-sqlite3"
	"github.com/w7panel/w7panel-zpk/common/entity"
)

func TestMigrateNamespacePermissionSQLiteContention(t *testing.T) {
	for _, mode := range []string{"released", "cancelled", "persistent"} {
		t.Run(mode, func(t *testing.T) {
			db := namespaceMigrationDB(t)
			if err := db.Create(&entity.RegistryNamespace{Name: "app", VisibleType: 1}).Error; err != nil {
				t.Fatal(err)
			}
			writer := db.Begin()
			if writer.Error != nil {
				t.Fatal(writer.Error)
			}
			defer writer.Rollback()
			if err := writer.Exec("UPDATE ims_registry_namespace SET visible_type = 1 WHERE name = 'app'").Error; err != nil {
				t.Fatal(err)
			}
			item := &entity.Formula{Name: "test-app", UserID: 42}
			// A deferred read/write transaction cannot upgrade while another writer holds the lock.
			err := migrateNamespacePermissionOnce(t.Context(), []*entity.Formula{item}, nil)
			var busy sqlite3.Error
			if !errors.As(err, &busy) || (busy.Code != sqlite3.ErrBusy && busy.Code != sqlite3.ErrLocked) {
				t.Fatalf("expected real SQLite contention, got %v", err)
			}
			ctx := t.Context()
			if mode == "released" {
				released := make(chan error, 1)
				timer := time.AfterFunc(300*time.Millisecond, func() { released <- writer.Rollback().Error })
				defer timer.Stop()
				if err := migrateNamespacePermission(ctx, []*entity.Formula{item}, nil); err != nil {
					t.Fatal(err)
				}
				if err := <-released; err != nil {
					t.Fatal(err)
				}
				if err := migrateNamespacePermission(ctx, []*entity.Formula{item}, nil); err != nil {
					t.Fatal(err)
				}
				var count int64
				if err := db.Model(&entity.RegistryUserPermission{}).Where("resource_value = ? AND user_id = ?", "app/test_app", 42).Count(&count).Error; err != nil || count != 1 {
					t.Fatalf("duplicate or missing grant: count=%d err=%v", count, err)
				}
			} else if mode == "cancelled" {
				ctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
				defer cancel()
				if err := migrateNamespacePermission(ctx, []*entity.Formula{item}, nil); !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("cancellation lost: %v", err)
				}
			} else {
				err := migrateNamespacePermission(ctx, []*entity.Formula{item}, nil)
				if !errors.As(err, &busy) {
					t.Fatalf("persistent lock must remain an error: %v", err)
				}
			}
		})
	}
}
