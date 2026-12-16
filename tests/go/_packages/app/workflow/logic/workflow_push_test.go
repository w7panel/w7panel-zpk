package logic

import (
	"encoding/json"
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

func pushFixture(t *testing.T) (*gorm.DB, ImagePushed) {
	t.Helper()
	previous := facade.Config
	facade.Config = viper.New()
	facade.Config.Set("setting.secret", "workflow-push-test")
	facade.Config.Set("registry_cli.default.username", "workflow-admin")
	facade.Config.Set("registry_cli.default.password", "test-password")
	facade.Config.Set("registry_cli.default.url", "http://registry.example.test")
	facade.Config.Set("registry_cli.default.external_domain", "registry.example.test")
	facade.Config.Set("setting.depot.storage.local.path", t.TempDir())
	t.Cleanup(func() { facade.Config = previous })
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "workflow.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	previousQuery := *dao.Q
	dao.SetDefault(db)
	t.Cleanup(func() { *dao.Q = previousQuery })
	// No registry metadata tables: workflow must not read or update caller-owned image state.
	if err := db.AutoMigrate(&entity.RegistryRepositoryDeployRule{}, &entity.RegistryRepositoryDeployRuleMatchLog{}); err != nil {
		t.Fatal(err)
	}
	digest := "sha256:" + strings.Repeat("a", 64)
	return db, ImagePushed{Repository: "test/image", Tag: "latest", Digest: digest, EventID: "push-1", EventType: 1,
		Image: ImageContext{Host: "registry.example.test", Repository: "registry.example.test/test/image", Reference: "registry.example.test/test/image@" + digest, PlainHTTP: true}}
}

func TestWorkflowPushReceivesImageWithoutAccessingRegistryMetadata(t *testing.T) {
	db, event := pushFixture(t)
	rule := entity.RegistryRepositoryDeployRule{RepositoryName: "test/image", WorkflowTaskKey: "build", TaskName: "build", TaskAction: ActionBuild, ExecutionOrder: 1, ImageSource: SourceOriginal, DeployType: 1, MatchType: 1, TagName: "latest", DockerfileInstructions: "RUN true"}
	rule.RegistryUsername = "workflow-admin"
	rule.RegistryPassword, _ = (Workflow{}).encryptConfigSnapshot("test-password")
	if err := db.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	workflowLogic := Workflow{}

	result, err := workflowLogic.OnImagePushed(event)
	if result.Rebuilt {
		t.Fatal("external upload identified as build result")
	}
	if err != nil {
		t.Fatal(err)
	}
	query := dao.Q.RegistryRepositoryDeployRuleMatchLog
	run, err := query.Where(query.WorkflowTaskKey.Eq("")).First()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := workflowLogic.decodeExecutionSnapshot(run.EncryptedConfigSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Image != event.Image {
		t.Fatalf("source image input not preserved: %#v", snapshot.Image)
	}
	if snapshot.RegistryUsername != "workflow-admin" || snapshot.RegistryPassword != "test-password" {
		t.Fatal("caller token was not preserved")
	}
	if strings.Contains(run.EncryptedConfigSnapshot, "test-token") {
		t.Fatal("token stored in plaintext")
	}
	// A later change to registry configuration cannot rewrite the queued source reference.
	facade.Config.Set("registry_cli.default.external_domain", "changed.example.test")
	if snapshot.Image.Reference != event.Image.Reference {
		t.Fatal("source reference changed")
	}
}

func TestWorkflowPushUsesSavedTargetAndEventSource(t *testing.T) {
	_, event := pushFixture(t)
	config := manualConfig()
	config.Repository = RepositoryConfig{UserID: 7, Name: event.Repository,
		Image: ImageContext{Host: "registry.example.test", Repository: "registry.example.test/" + event.Repository, PlainHTTP: true}}
	workflow := Workflow{}
	if err := workflow.Save(event.Image.Repository, config); err != nil {
		t.Fatal(err)
	}
	event.Tag, event.EventType = "auto-latest", 2
	if _, err := workflow.OnImagePushed(event); err != nil {
		t.Fatal(err)
	}
	runID, err := event.RunID()
	if err != nil {
		t.Fatal(err)
	}
	run, err := workflow.Status(event.Image.Repository, runID)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := workflow.decodeExecutionSnapshot(run.EncryptedConfigSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Image.Reference != event.Image.Reference || snapshot.Image.Repository != config.Repository.Image.Repository || snapshot.Image.Host != config.Repository.Image.Host || !snapshot.Image.PlainHTTP {
		t.Fatalf("saved target or pushed source was lost: %+v", snapshot.Image)
	}
}

func TestWorkflowPushReturnsRebuiltAndRecordsBuildOutput(t *testing.T) {
	db, event := pushFixture(t)
	runID := strings.Repeat("a", 32)
	config := Config{Tasks: []Task{{ID: "build", Action: ActionBuild, TagSuffix: "-built"}}}
	body, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	var snapshotData map[string]any
	_ = json.Unmarshal(body, &snapshotData)
	snapshotData["registry_username"] = "workflow-admin"
	snapshotData["registry_password"] = "test-password"
	body, _ = json.Marshal(snapshotData)
	snapshot, err := (Workflow{}).encryptConfigSnapshot(string(body))
	if err != nil {
		t.Fatal(err)
	}
	coordinator := entity.RegistryRepositoryDeployRuleMatchLog{TriggerRepository: event.Repository, WorkflowRunID: runID, ExecutionStatus: "running", TriggerTag: "latest", EncryptedConfigSnapshot: snapshot}
	task := entity.RegistryRepositoryDeployRuleMatchLog{TriggerRepository: "test/image", WorkflowRunID: runID, WorkflowTaskKey: "build", ExecutionStatus: "running"}
	if err := db.Create(&coordinator).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	event.Tag = "latest-built"
	event.Actor = "workflow-admin"
	result, err := (Workflow{}).OnImagePushed(event)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Rebuilt {
		t.Fatal("build push was not identified")
	}
	query := dao.Q.RegistryRepositoryDeployRuleMatchLog
	var stored *entity.RegistryRepositoryDeployRuleMatchLog
	stored, err = query.Where(query.ID.Eq(task.ID)).First()
	if err != nil || stored.BuildOutputDigest != event.Digest || stored.BuildOutputTag != event.Tag {
		t.Fatal(stored, err)
	}
}

func TestWorkflowPushRejectsInconsistentSource(t *testing.T) {
	_, event := pushFixture(t)
	event.Image.Reference = "different"
	if _, err := (Workflow{}).OnImagePushed(event); err == nil {
		t.Fatal("inconsistent source accepted")
	}
}

func TestWorkflowPushRequiresSavedBuildCredentials(t *testing.T) {
	db, event := pushFixture(t)
	rule := entity.RegistryRepositoryDeployRule{RepositoryName: "test/image", WorkflowTaskKey: "build", TaskName: "build", TaskAction: ActionBuild, ExecutionOrder: 1, ImageSource: SourceOriginal, DeployType: 1, MatchType: 1, TagName: "latest", DockerfileInstructions: "RUN true"}
	rule.RegistryUsername = "workflow-admin"
	rule.RegistryPassword, _ = (Workflow{}).encryptConfigSnapshot("test-password")
	if err := db.Create(&rule).Error; err != nil {
		t.Fatal(err)
	}
	queryRule := dao.Q.RegistryRepositoryDeployRule
	_, _ = queryRule.Where(queryRule.ID.Eq(rule.ID)).Update(queryRule.RegistryPassword, "")
	workflowLogic := Workflow{}
	if _, err := workflowLogic.OnImagePushed(event); err == nil || !strings.Contains(err.Error(), "账号密码") {
		t.Fatal("missing saved credentials accepted", err)
	}
	count, err := dao.Q.RegistryRepositoryDeployRuleMatchLog.Count()
	if err != nil || count != 0 {
		t.Fatal("failed enqueue left execution records", count, err)
	}
}

func TestSaveReplacesUnreadableOldCredentialsAndKubeconfig(t *testing.T) {
	_, event := pushFixture(t)
	config := manualConfig()
	config.Repository = RepositoryConfig{UserID: 7, Name: event.Repository, Image: event.Image}
	workflow := Workflow{}
	if err := workflow.Save(event.Image.Repository, config); err != nil {
		t.Fatal(err)
	}
	query := dao.Q.RegistryRepositoryDeployRule
	before, err := query.Order(query.ID).First()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := query.Where(query.RepositoryName.Eq(event.Repository)).UpdateSimple(query.RegistryPassword.Value("invalid-ciphertext"), query.K8sConfig.Value("aes:invalid-ciphertext")); err != nil {
		t.Fatal(err)
	}
	config.Tasks[0].Dockerfile = "RUN echo updated"
	if err := workflow.Save(event.Image.Repository, config); err != nil {
		t.Fatal(err)
	}
	saved, err := workflow.Get(event.Image.Repository)
	if err != nil {
		t.Fatal(err)
	}
	after, err := query.Where(query.WorkflowTaskKey.Eq(config.Tasks[0].ID)).First()
	if err != nil {
		t.Fatal(err)
	}
	if before.ID != after.ID || saved.Repository.UserID != 7 || saved.Repository.Password != "test-password" || saved.Tasks[0].Dockerfile != "RUN echo updated" {
		t.Fatal("saving did not replace damaged configuration while retaining identity")
	}
}
