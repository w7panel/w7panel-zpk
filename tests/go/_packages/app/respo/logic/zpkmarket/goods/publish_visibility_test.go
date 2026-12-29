package goods

import (
	"path/filepath"
	"testing"
	"testing/synctest"

	EventBus "github.com/asaskevich/EventBus"
	"github.com/spf13/viper"

	registrycommon "github.com/w7panel/w7panel-zpk/app/registry/logic/common"
	registryrepository "github.com/w7panel/w7panel-zpk/app/registry/logic/repository"
	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/w7panel/w7panel-zpk/common/types/registry"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestPublishedGoodsVisibilityFollowsPrice(t *testing.T) {
	synctest.Test(t, testPublishedGoodsVisibilityFollowsPrice)
}

func testPublishedGoodsVisibilityFollowsPrice(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "goods.db")), &gorm.Config{DisableForeignKeyConstraintWhenMigrating: true})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	oldQ, oldConfig, oldEvent := *dao.Q, facade.Config, facade.Event
	dao.SetDefault(db)
	facade.Config = viper.New()
	facade.Event = EventBus.New()
	if err := facade.GetEvent().Subscribe(registry.UpdateRepositoryEvent, registryrepository.Repository{}.OnUpdateRepositoryEvent); err != nil {
		t.Fatal(err)
	}
	facade.Config.Set("setting.depot.oci_namespace", "zpk_oci")
	t.Cleanup(func() { *dao.Q, facade.Config, facade.Event = oldQ, oldConfig, oldEvent; _ = sqlDB.Close() })
	if err := db.AutoMigrate(&entity.Formula{}, &entity.RegistryRepository{}, &entity.RegistryNamespace{}); err != nil {
		t.Fatal(err)
	}
	app := &entity.Formula{Name: "demo-app", Title: "Demo"}
	namespace := &entity.RegistryNamespace{Name: "zpk_oci", VisibleType: int32(registrycommon.VisibleTypePublicRead)}
	repository := &entity.RegistryRepository{Name: "demo_app", Namespace: "zpk_oci", VisibleType: int32(registrycommon.VisibleTypeFollowNamespace)}
	sibling := &entity.RegistryRepository{Name: "other", Namespace: "zpk_oci", VisibleType: int32(registrycommon.VisibleTypePrivate)}
	for _, value := range []any{app, namespace, repository, sibling} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	events := 0
	release := make(chan struct{})
	if err := facade.GetEvent().Subscribe(registry.UpdateRepositoryEvent, func(payload registry.UpdateRepositoryPayload) {
		events++
		if payload.Repository != "zpk_oci/demo_app" {
			t.Errorf("event repository = %q", payload.Repository)
		}
		want := int32(registrycommon.VisibleTypePublicRead)
		if events == 2 {
			want = int32(registrycommon.VisibleTypePrivate)
		}
		if payload.VisibleType != want {
			t.Errorf("event visible type = %d, want %d", payload.VisibleType, want)
		}
		stored, err := dao.Q.Formula.Where(dao.Q.Formula.ID.Eq(app.ID)).First()
		if err != nil || stored.GoodsID != 42 {
			t.Errorf("event published before goods metadata was saved: %v, %v", stored, err)
		}
		<-release
	}); err != nil {
		t.Fatal(err)
	}
	for i, price := range []float64{0, 20, 0} {
		formula := &formulalogic.Formula{ID: app.ID, Name: app.Name, InstallServiceFee: price}
		done := make(chan error, 1)
		go func() {
			done <- savePublishedGoods(formula, entity.Formula{GoodsID: 42, RemoteUID: 7})
		}()
		synctest.Wait()
		if i == 0 {
			// 首次通知仍在执行时，商品绑定保存必须已经返回，允许后续 Helm 入队。
			if len(done) == 0 {
				t.Error("saving goods waited for the repository event handler")
			}
			close(release)
			synctest.Wait()
		}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		stored, err := (registrycommon.Resource{}).GetByNameAndNamespace(t.Context(), "repository", repository.Name, repository.Namespace)
		want := int32(registrycommon.VisibleTypePrivate)
		if price == 0 {
			want = int32(registrycommon.VisibleTypePublicRead)
		}
		if err != nil || stored.VisibleType != want {
			t.Fatalf("price %v: repository=%v, err=%v; want %d", price, stored, err, want)
		}
	}
	storedNamespace, err := (registrycommon.Namespace{}).GetByName(namespace.Name)
	if err != nil || storedNamespace.VisibleType != namespace.VisibleType {
		t.Fatalf("namespace changed: %v, %v", storedNamespace, err)
	}
	storedSibling, err := (registrycommon.Resource{}).GetByNameAndNamespace(t.Context(), "repository", sibling.Name, sibling.Namespace)
	if err != nil || storedSibling.VisibleType != sibling.VisibleType {
		t.Fatalf("sibling changed: %v, %v", storedSibling, err)
	}
	storedApp, err := dao.Q.Formula.Where(dao.Q.Formula.ID.Eq(app.ID)).First()
	if err != nil || storedApp.GoodsID != 42 || storedApp.GoodsProductID != 0 || storedApp.RemoteUID != 7 {
		t.Fatalf("goods metadata was not saved: %v, %v", storedApp, err)
	}
	if err := db.Exec(`CREATE TRIGGER reject_goods_metadata BEFORE UPDATE ON ims_formula
BEGIN SELECT RAISE(ABORT, 'fixture metadata failure'); END`).Error; err != nil {
		t.Fatal(err)
	}
	if err := savePublishedGoods(&formulalogic.Formula{ID: app.ID, Name: app.Name}, entity.Formula{GoodsID: 42, RemoteUID: 7}); err == nil {
		t.Fatal("expected metadata save failure")
	}
	synctest.Wait()
	if events != 3 {
		t.Fatalf("event count = %d, want 3 successful publications only", events)
	}
}
