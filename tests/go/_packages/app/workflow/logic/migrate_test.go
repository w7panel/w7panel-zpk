package logic

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestWorkflowStartupMigrationPreservesRuleAndLogIDsAndRetries(t *testing.T) {
	previousQuery, previousConfig := *dao.Q, facade.Config
	t.Cleanup(func() { *dao.Q, facade.Config = previousQuery, previousConfig })
	facade.Config = viper.New()
	facade.Config.Set("setting.secret", "migration-test")
	facade.Config.Set("setting.depot.storage.local.path", t.TempDir())
	facade.Config.Set("registry_cli.default.external_domain", "registry.example.test")
	facade.Config.Set("registry_cli.default.url", "http://registry.example.test")
	facade.Config.Set("registry_cli.default.username", "workflow-admin")
	facade.Config.Set("registry_cli.default.password", "test-password")
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "migration.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&entity.RegistryRepository{}, &entity.RegistryRepositoryDeployRule{}, &entity.RegistryRepositoryDeployRuleMatchLog{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	if err := db.Create(&entity.RegistryRepository{ID: 42, UserID: 7, Namespace: "team", Name: "image"}).Error; err != nil {
		t.Fatal(err)
	}
	rule := entity.RegistryRepositoryDeployRule{ID: 99, RepositoryID: 42, DeployType: 1, TagName: "latest", K8sNamespace: "default", K8sControllerType: "deployments", K8sAppName: "demo", K8sContainerName: "app"}
	if err := db.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.RegistryRepositoryDeployRuleMatchLog{ID: 101, RuleID: 99, K8sLog: "historical deployment log"}).Error; err != nil {
		t.Fatal(err)
	}
	fail := true
	if err := db.Callback().Create().Before("gorm:create").Register("fail_migration_log_once", func(tx *gorm.DB) {
		if fail && tx.Statement.Table == entity.TableNameRegistryRepositoryDeployRuleMatchLog {
			fail = false
			tx.AddError(errors.New("injected migration failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := (Workflow{}).MigrateWorkflowRules(); err == nil {
		t.Fatal("expected injected failure")
	}
	if err := (Workflow{}).MigrateWorkflowRules(); err != nil {
		t.Fatal(err)
	}
	if err := (Workflow{}).MigrateWorkflowRules(); err != nil {
		t.Fatal(err)
	}
	saved, err := dao.Q.RegistryRepositoryDeployRule.Where(dao.Q.RegistryRepositoryDeployRule.ID.Eq(99)).First()
	if err != nil {
		t.Fatal(err)
	}
	if saved.RepositoryID != 0 || saved.UserID != 7 || saved.RepositoryName != "team/image" || saved.WorkflowTaskKey != "rule-99" {
		t.Fatal("rule identity or ownership was not migrated")
	}
	config, err := (Workflow{}).Get(saved.RepositoryName)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "test-password") || strings.Contains(string(data), "workflow-admin") {
		t.Fatal("response leaked registry credentials")
	}
	rows, total, err := (Workflow{}).Runs(saved.RepositoryName, saved.WorkflowTaskKey, 1, 10)
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != 101 || rows[0].RuleID != 99 || rows[0].K8sLog != "historical deployment log" {
		t.Fatal("historical log was not preserved", err)
	}
}

func testWorkflowMigrationRepairsAlreadyMigratedAddresses(t *testing.T, repositoryHost, fallbackHost string) {
	previousQuery, previousConfig := *dao.Q, facade.Config
	t.Cleanup(func() { *dao.Q, facade.Config = previousQuery, previousConfig })
	facade.Config = viper.New()
	facade.Config.Set("registry_cli.default.external_domain", fallbackHost)
	facade.Config.Set("registry_cli.default.url", "http://old.example.test")
	facade.Config.Set("setting.secret", "migration-test")
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "repair.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&entity.RegistryRepository{}, &entity.RegistryRepositoryDeployRule{}, &entity.RegistryRepositoryDeployRuleMatchLog{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	repository := entity.RegistryRepository{ID: 10, Name: "oowy/systemd", Namespace: "cache", Registry: repositoryHost, UserID: 7}
	if err := db.Create(&repository).Error; err != nil {
		t.Fatal(err)
	}
	rule := entity.RegistryRepositoryDeployRule{ID: 99, RepositoryID: 0, UserID: 7, RepositoryName: "cache/oowy/systemd", WorkflowTaskKey: "rule-99", TaskName: "old task", TaskAction: ActionDeploy, ImageSource: SourceOriginal, ExecutionOrder: 1}
	if err := db.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	unrelated := rule
	unrelated.ID, unrelated.UserID, unrelated.WorkflowTaskKey = 100, 8, "new-task"
	unrelated.RepositoryName = "other/image"
	if err := db.Create(&unrelated).Error; err != nil {
		t.Fatal(err)
	}
	logs := []entity.RegistryRepositoryDeployRuleMatchLog{
		{ID: 101, WorkflowRunID: "old-run", TriggerRepository: "old.example.test/cache/oowy/systemd", EncryptedConfigSnapshot: "unchanged-snapshot", ExecutionStatus: "succeeded"},
		{ID: 102, WorkflowRunID: "old-run", WorkflowTaskKey: rule.WorkflowTaskKey, RuleID: rule.ID, TriggerRepository: "old.example.test/cache/oowy/systemd", K8sLog: "saved log", ExecutionStatus: "succeeded"},
	}
	if err := db.Create(&logs).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := (Workflow{}).MigrateWorkflowRules(); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := (Workflow{}).Rule("actual.example.test/cache/oowy/systemd")
	if err != nil || saved.ID != 99 || saved.RepositoryID != 0 {
		t.Fatalf("migrated rule missing: %+v, %v", saved, err)
	}
	var remaining entity.RegistryRepositoryDeployRule
	if err := db.First(&remaining, 100).Error; err != nil {
		t.Fatal(err)
	}
	if remaining.RepositoryName != unrelated.RepositoryName {
		t.Fatal("another owner's rule was changed")
	}
	rows, total, err := (Workflow{}).Runs(saved.RepositoryName, saved.WorkflowTaskKey, 1, 10)
	if err != nil || total != 1 || len(rows) != 1 || rows[0].ID != 102 || rows[0].K8sLog != "saved log" {
		t.Fatalf("history lost: %+v %d %v", rows, total, err)
	}
	run, err := (Workflow{}).Status(saved.RepositoryName, "old-run")
	if err != nil || run.ID != 101 || run.EncryptedConfigSnapshot != "unchanged-snapshot" {
		t.Fatalf("snapshot changed: %+v %v", run, err)
	}
}

func testWorkflowMigrationUsesRepositoryPath(t *testing.T, namespace, repositoryName, expectedName string) {
	previousQuery, previousConfig := *dao.Q, facade.Config
	t.Cleanup(func() { *dao.Q, facade.Config = previousQuery, previousConfig })
	facade.Config = viper.New()
	facade.Config.Set("registry_cli.default.external_domain", "fallback.example.test")
	facade.Config.Set("registry_cli.default.url", "http://fallback.example.test")
	facade.Config.Set("setting.secret", "migration-test")
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "migration.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if err := db.AutoMigrate(&entity.RegistryRepository{}, &entity.RegistryRepositoryDeployRule{}, &entity.RegistryRepositoryDeployRuleMatchLog{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	if err := db.Create(&entity.RegistryRepository{ID: 10, Name: repositoryName, Namespace: namespace, Registry: "actual.example.test", UserID: 7}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&entity.RegistryRepositoryDeployRule{ID: 99, RepositoryID: 10, DeployType: 1, TagName: "latest", K8sNamespace: "default", K8sControllerType: "deployments", K8sAppName: "demo", K8sContainerName: "app"}).Error; err != nil {
		t.Fatal(err)
	}
	if err := (Workflow{}).MigrateWorkflowRules(); err != nil {
		t.Fatal(err)
	}
	saved, err := (Workflow{}).Rule("actual.example.test/" + expectedName)
	if err != nil || saved.ID != 99 || saved.RepositoryName != expectedName {
		t.Fatalf("wrong migrated address: %+v %v", saved, err)
	}
}

func TestWorkflowMigrationKeepsProtocolPath(t *testing.T) {
	t.Run("default", func(t *testing.T) { testWorkflowMigrationUsesRepositoryPath(t, "default", "image", "image") })
	t.Run("nested cache", func(t *testing.T) {
		testWorkflowMigrationUsesRepositoryPath(t, "cache", "oowy/systemd", "cache/oowy/systemd")
	})
}

func TestWorkflowMigrationRepairsAlreadyMigratedAddresses(t *testing.T) {
	t.Run("repository host", func(t *testing.T) {
		testWorkflowMigrationRepairsAlreadyMigratedAddresses(t, "actual.example.test", "old.example.test")
	})
	t.Run("changed external domain", func(t *testing.T) { testWorkflowMigrationRepairsAlreadyMigratedAddresses(t, "", "actual.example.test") })
}
