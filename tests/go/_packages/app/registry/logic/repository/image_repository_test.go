package repository

import (
	"context"
	"fmt"
	registrycommon "github.com/w7panel/w7panel-zpk/app/registry/logic/common"
	"testing"

	EventBus "github.com/asaskevich/EventBus"
	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/w7panel/w7panel-zpk/common/types/registry"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupRepositoryTestDB(t *testing.T) {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())), &gorm.Config{})
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	if err := db.AutoMigrate(
		&entity.RegistryNamespace{},
		&entity.RegistryRepository{},
		&entity.RegistryRepositoryTag{},
		&entity.RegistryUser{},
		&entity.RegistryUserPermission{},
	); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	dao.SetDefault(db)
	facade.Event = EventBus.New()
}

func TestRepositoryPushedCreatesRepositoryBeforeRecordingTag(t *testing.T) {
	setupRepositoryTestDB(t)

	owner := &entity.RegistryUser{Username: "namespace-owner", Password: "test", Desc: "test"}
	pusher := &entity.RegistryUser{Username: "pusher", Password: "test", Desc: "test"}
	if err := dao.Q.RegistryUser.Create(owner, pusher); err != nil {
		t.Fatalf("create users: %v", err)
	}
	if err := dao.Q.RegistryNamespace.Create(&entity.RegistryNamespace{
		Name:        "team",
		UserID:      owner.ID,
		VisibleType: int32(registrycommon.VisibleTypePrivate),
	}); err != nil {
		t.Fatalf("create namespace: %v", err)
	}
	actions := accessor.PermissionActionOption{string(registrycommon.PermissionActionTypePush), string(registrycommon.PermissionActionTypePull)}
	if err := dao.Q.RegistryUserPermission.Create(&entity.RegistryUserPermission{
		UserID:        pusher.ID,
		ResourceType:  string(registrycommon.PermissionResourceTypeNamespace),
		ResourceValue: "team",
		Action:        &actions,
	}); err != nil {
		t.Fatalf("create namespace permission: %v", err)
	}

	scope := registry.PermissionScope{
		Type:    string(registrycommon.ScopeRegistryType),
		Name:    "team/example",
		Actions: []string{string(registrycommon.PermissionActionTypePush)},
	}
	if err := checkLegacyImageScopes(t, context.Background(), pusher, []registry.PermissionScope{scope}); err != nil {
		t.Fatalf("first push should be authorized without a repository row: %v", err)
	}
	(Repository{}).OnRepositoryPrepareOperate(registry.RegistryRepositoryPayLoad{
		User:  pusher,
		Scope: scope,
	})
	if repository, _ := (registrycommon.Resource{}).GetByNameAndNamespace(t.Context(), "repository", "example", "team"); repository != nil {
		t.Fatal("prepare event created a repository before push completed")
	}

	payload := registry.RegistryRepositoryWebHookPayLoad{}
	payload.Event.Target.Repository = "team/example"
	payload.Event.Target.Tag = "latest"
	payload.Event.Actor.Name = pusher.Username
	(Repository{}).OnRepositoryPushed(payload)

	repositoryModel, err := (registrycommon.Resource{}).GetByNameAndNamespace(t.Context(), "repository", "example", "team")
	if err != nil {
		t.Fatalf("get created repository: %v", err)
	}
	if repositoryModel.UserID != pusher.ID {
		t.Fatalf("repository owner = %d, want push actor %d", repositoryModel.UserID, pusher.ID)
	}

	count, err := dao.Q.RegistryRepositoryTag.Where(dao.Q.RegistryRepositoryTag.RepositoryID.Eq(repositoryModel.ID)).Count()
	if err != nil {
		t.Fatalf("count tags: %v", err)
	}
	if count != 1 {
		t.Fatalf("repository tag count = %d, want 1", count)
	}

	(Repository{}).OnRepositoryPushed(payload)
	count, err = dao.Q.RegistryRepository.
		Where(dao.Q.RegistryRepository.Name.Eq("example")).
		Where(dao.Q.RegistryRepository.Namespace.Eq("team")).
		Count()
	if err != nil {
		t.Fatalf("count repositories: %v", err)
	}
	if count != 1 {
		t.Fatalf("repository count = %d, want 1", count)
	}
	tagCount, err := dao.Q.RegistryRepositoryTag.Where(dao.Q.RegistryRepositoryTag.RepositoryID.Eq(repositoryModel.ID)).Count()
	if err != nil {
		t.Fatalf("count tags after duplicate push: %v", err)
	}
	if tagCount != 1 {
		t.Fatalf("repository tag count after duplicate push = %d, want 1", tagCount)
	}
}

func TestRepositoryPushedDoesNotCreateRepositoryForBlob(t *testing.T) {
	setupRepositoryTestDB(t)

	if err := dao.Q.RegistryNamespace.Create(&entity.RegistryNamespace{
		Name:        "team",
		VisibleType: int32(registrycommon.VisibleTypePublicWrite),
	}); err != nil {
		t.Fatalf("create namespace: %v", err)
	}

	payload := registry.RegistryRepositoryWebHookPayLoad{}
	payload.Event.Target.Repository = "team/example"
	(Repository{}).OnRepositoryPushed(payload)

	repositoryModel, _ := (registrycommon.Resource{}).GetByNameAndNamespace(t.Context(), "repository", "example", "team")
	if repositoryModel != nil {
		t.Fatal("blob push created a repository before a tagged manifest was committed")
	}
}
