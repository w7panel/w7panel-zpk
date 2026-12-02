package logic

import (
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

func TestWorkflowDomainChangesPreserveRulesCredentialsRunsAndTriggering(t *testing.T) {
	previousQuery, previousConfig := *dao.Q, facade.Config
	t.Cleanup(func() { *dao.Q, facade.Config = previousQuery, previousConfig })
	facade.Config = viper.New()
	facade.Config.Set("registry_cli.default.external_domain", "new.example.test")
	facade.Config.Set("registry_cli.default.url", "http://registry.internal:5000")
	facade.Config.Set("setting.secret", "domain-test")
	facade.Config.Set("workflow.enabled", true)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "domain.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	// No registry table: already-migrated workflows must resolve their own data.
	if err := db.AutoMigrate(&entity.RegistryRepositoryDeployRule{}, &entity.RegistryRepositoryDeployRuleMatchLog{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	workflow := Workflow{}
	password, err := workflow.encryptConfigSnapshot("saved-password")
	if err != nil {
		t.Fatal(err)
	}
	rule := entity.RegistryRepositoryDeployRule{ID: 7, UserID: 170, RepositoryName: "cache/oowy/systemd", RegistryUsername: "saved-user", RegistryPassword: password, WorkflowTaskKey: "build", TaskName: "build", TaskAction: ActionBuild, ImageSource: SourceOriginal, ExecutionOrder: 1, DeployType: 2, MatchType: 1, TagName: "oraclelinux", DockerfileInstructions: "RUN true", OutputTagSuffix: "-cloud"}
	if err := db.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	oldLogs := []entity.RegistryRepositoryDeployRuleMatchLog{
		{ID: 101, WorkflowRunID: "old-run", TriggerRepository: "old.example.test/cache/oowy/systemd", EncryptedConfigSnapshot: "original-snapshot", ExecutionStatus: "succeeded"},
		{ID: 102, WorkflowRunID: "old-run", WorkflowTaskKey: rule.WorkflowTaskKey, RuleID: 7, TriggerRepository: "old.example.test/cache/oowy/systemd", K8sLog: "original-log", ExecutionStatus: "succeeded"},
	}
	if err := db.Create(&oldLogs).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := workflow.MigrateWorkflowRules(); err != nil {
			t.Fatal(err)
		}
	}
	config, err := workflow.Get("new.example.test/cache/oowy/systemd")
	if err != nil {
		t.Fatal(err)
	}
	if len(config.Tasks) != 1 || config.Repository.UserID != 170 || config.Repository.Image.Host != "new.example.test" || config.Repository.Username != "saved-user" || config.Repository.Password != "saved-password" {
		t.Fatal("rule or saved credentials lost after domain change")
	}
	logs, total, err := workflow.Runs("new.example.test/cache/oowy/systemd", "build", 1, 10)
	if err != nil || total != 1 || logs[0].ID != 102 || logs[0].K8sLog != "original-log" {
		t.Fatal("historical logs lost", err)
	}
	run, err := workflow.Status("new.example.test/cache/oowy/systemd", "old-run")
	if err != nil || run.EncryptedConfigSnapshot != "original-snapshot" {
		t.Fatal("historical snapshot changed", err)
	}
	digest := "sha256:" + strings.Repeat("a", 64)
	if _, err := workflow.OnImagePushed(ImagePushed{Repository: "cache/oowy/systemd", Tag: "oraclelinux-9", Digest: digest, EventID: "event-1", EventType: 2}); err != nil {
		t.Fatal(err)
	}
	var queued entity.RegistryRepositoryDeployRuleMatchLog
	if err := db.Where("workflow_task_key = ? AND execution_status = ?", "", "pending").First(&queued).Error; err != nil {
		t.Fatal(err)
	}
	snapshot, err := workflow.decodeExecutionSnapshot(queued.EncryptedConfigSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.RegistryUsername != "saved-user" || snapshot.RegistryPassword != "saved-password" || queued.TriggerRepository != "cache/oowy/systemd" {
		t.Fatal("trigger did not retain saved credentials or stable key")
	}
	facade.Config.Set("registry_cli.default.external_domain", "latest.example.test")
	local := snapshot.runtimeImage()
	if local.Repository != "latest.example.test/cache/oowy/systemd" || local.Reference != local.Repository+"@"+digest {
		t.Fatalf("queued run used old domain: %+v", local)
	}
	externalRef := "docker.io/oowy/systemd@" + digest
	snapshot.Image.Reference = externalRef
	if image := snapshot.runtimeImage(); image.Reference != externalRef || image.Host != "latest.example.test" {
		t.Fatalf("external source or dynamic target changed incorrectly: %+v", image)
	}
	newID, err := (ImagePushed{Image: local, EventID: "event-1"}).RunID()
	if err != nil || newID != queued.WorkflowRunID {
		t.Fatal("domain change changed push deduplication", err)
	}
	manualID, err := workflow.TriggerManual(ImagePushed{Repository: "cache/oowy/systemd", Tag: "manual", Digest: digest, EventID: "manual-1", Image: ImageContext{Repository: local.Repository, Host: local.Host, Reference: externalRef}}, "build", true)
	if err != nil {
		t.Fatal(err)
	}
	manualRun, err := workflow.Status(local.Repository, manualID)
	if err != nil {
		t.Fatal(err)
	}
	manualSnapshot, err := workflow.decodeExecutionSnapshot(manualRun.EncryptedConfigSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	if manualSnapshot.Image.Reference != externalRef || manualSnapshot.Image.Repository != local.Repository || manualSnapshot.RegistryPassword != "saved-password" {
		t.Fatal("manual run did not preserve external source, current target or saved credentials")
	}
	saved, err := workflow.Rule("latest.example.test/cache/oowy/systemd")
	if err != nil || saved.ID != 7 {
		t.Fatal("domain change hid original rule", err)
	}
}
