package logic

import (
	"reflect"
	"strings"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
)

func manualConfig() Config {
	return Config{Tasks: []Task{
		{ID: "base", Name: "基础构建", Action: ActionBuild, Stage: 1, Source: SourceOriginal, DeployType: 2, MatchType: 1, TagName: "auto-", Dockerfile: "RUN true", TagSuffix: "-base"},
		{ID: "cloud", Name: "cloud-init", Action: ActionBuild, Stage: 2, Source: SourceTask, SourceTask: "base", DeployType: 2, MatchType: 1, TagName: "auto-", Dockerfile: "RUN true", TagSuffix: "-cloud"},
		{ID: "unrelated", Name: "其他构建", Action: ActionBuild, Stage: 2, Source: SourceOriginal, DeployType: 2, MatchType: 1, TagName: "auto-", Dockerfile: "RUN true", TagSuffix: "-other"},
		{ID: "deploy", Name: "部署", Action: ActionDeploy, Stage: 3, Source: SourceTask, SourceTask: "cloud", DeployType: 2, MatchType: 1, TagName: "auto-", K8sNamespace: "default", K8sControllerType: "deployments", K8sAppName: "demo", K8sContainerName: "app"},
	}}
}

func TestManualSelectionIncludesWholeTriggerGroupWithoutAutomaticMatching(t *testing.T) {
	config := manualConfig()
	config.Tasks = append(config.Tasks, Task{ID: "other-group", Action: ActionBuild, Stage: 1, Source: SourceOriginal, DeployType: 1, TagName: "latest"})
	tasks, err := config.SelectManualTasks("ubuntu-24.04", "cloud")
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}
	if !reflect.DeepEqual(ids, []string{"base", "cloud", "unrelated", "deploy"}) {
		t.Fatalf("unexpected selected tasks: %v", ids)
	}
	matched, err := config.SelectMatchingTasks("ubuntu-24.04", 2)
	if err != nil || len(matched) != 0 {
		t.Fatalf("automatic matching changed: %v, %v", matched, err)
	}
	if _, err := config.SelectManualTasks("ubuntu-24.04", "missing"); err == nil {
		t.Fatal("missing task accepted")
	}
	config.Tasks[1].SourceTask = "missing"
	if _, err := config.SelectManualTasks("ubuntu-24.04", "cloud"); err == nil {
		t.Fatal("missing source accepted")
	}
	if _, err := manualConfig().SelectManualTasks(strings.Repeat("a", 128), "cloud"); err == nil {
		t.Fatal("invalid output tag accepted")
	}
}

func TestManualRunPreservesSnapshotsAndBuildPushIdentification(t *testing.T) {
	_, event := pushFixture(t)
	facade.Config.Set("workflow.enabled", true)
	config := manualConfig()
	l := Workflow{}
	if err := l.Save(event.Image.Repository, config); err != nil {
		t.Fatal(err)
	}
	event.Tag, event.EventID = "ubuntu-24.04", "manual-first"
	runID, err := l.TriggerManual(event, "cloud", true)
	if err != nil {
		t.Fatal(err)
	}
	run, err := l.Status(event.Image.Repository, runID)
	if err != nil || run.ExecutionStatus != "pending" || run.TriggerDigest != event.Digest {
		t.Fatalf("unexpected run: %+v, %v", run, err)
	}
	selected, err := l.selectedTaskIDs(t.Context(), run)
	if err != nil || !reflect.DeepEqual(selected, map[string]bool{"base": true, "cloud": true, "unrelated": true, "deploy": true}) {
		t.Fatalf("unexpected selection: %v, %v", selected, err)
	}
	snapshot, err := l.decodeExecutionSnapshot(run.EncryptedConfigSnapshot)
	if err != nil || snapshot.Image != event.Image || snapshot.RegistryUsername != "workflow-admin" || snapshot.RegistryPassword != "test-password" {
		t.Fatalf("snapshot lost source or credentials: %+v, %v", snapshot.Image, err)
	}
	config.Tasks[1].Dockerfile = "RUN echo changed"
	if err := l.Save(event.Image.Repository, config); err != nil {
		t.Fatal(err)
	}
	after, err := l.Status(event.Image.Repository, runID)
	if err != nil || after.EncryptedConfigSnapshot != run.EncryptedConfigSnapshot {
		t.Fatal("editing rules changed the queued snapshot", err)
	}
	chart, err := (Helm{}).GenerateChart(snapshot.Config)
	if err != nil || chart == nil {
		t.Fatal("snapshot chart generation failed", err)
	}
	buildPush := event
	buildPush.Tag += "-cloud"
	buildPush.Actor = "workflow-admin"
	queryLog := dao.Q.RegistryRepositoryDeployRuleMatchLog
	_, _ = queryLog.Where(queryLog.WorkflowRunID.Eq(runID)).Update(queryLog.ExecutionStatus, "running")
	result, err := l.OnImagePushed(buildPush)
	if err != nil || !result.Rebuilt {
		t.Fatalf("manual build push was not identified: %+v, %v", result, err)
	}
	query := dao.Q.RegistryRepositoryDeployRuleMatchLog
	count, err := query.Where(query.WorkflowTaskKey.Eq("")).Count()
	if err != nil || count != 1 {
		t.Fatalf("internal build push enqueued another run: %d, %v", count, err)
	}
}

func TestManualRunRejectsUnauthorizedOrUnconfiguredExecution(t *testing.T) {
	for _, scenario := range []string{"disabled", "current-cluster", "missing-credentials"} {
		t.Run(scenario, func(t *testing.T) {
			_, event := pushFixture(t)
			facade.Config.Set("workflow.enabled", scenario != "disabled")
			l := Workflow{}
			if err := l.Save(event.Image.Repository, manualConfig()); err != nil {
				t.Fatal(err)
			}
			taskID := "cloud"
			if scenario == "current-cluster" {
				taskID = "deploy"
			}
			if scenario == "missing-credentials" {
				query := dao.Q.RegistryRepositoryDeployRule
				_, _ = query.Where(query.RepositoryName.Eq(event.Repository)).Update(query.RegistryPassword, "")
			}

			if _, err := l.TriggerManual(event, taskID, scenario != "current-cluster"); err == nil {
				t.Fatal("invalid execution accepted")
			}
			count, err := dao.Q.RegistryRepositoryDeployRuleMatchLog.Count()
			if err != nil || count != 0 {
				t.Fatalf("failed enqueue left records: %d, %v", count, err)
			}
		})
	}
}

func TestManualRunAllowsAdminCurrentClusterDeployment(t *testing.T) {
	_, event := pushFixture(t)
	facade.Config.Set("workflow.enabled", true)
	l := Workflow{}
	if err := l.Save(event.Image.Repository, manualConfig()); err != nil {
		t.Fatal(err)
	}
	runID, err := l.TriggerManual(event, "deploy", true)
	if err != nil {
		t.Fatal(err)
	}
	var tasks []entity.RegistryRepositoryDeployRuleMatchLog
	query := dao.Q.RegistryRepositoryDeployRuleMatchLog
	if err := query.Where(query.WorkflowRunID.Eq(runID), query.WorkflowTaskKey.Neq("")).Scan(&tasks); err != nil || len(tasks) != 4 {
		t.Fatalf("unexpected deploy trigger group: %+v, %v", tasks, err)
	}
}

func TestManualRunUsesSavedCredentialsAndCurrentAddress(t *testing.T) {
	_, event := pushFixture(t)
	facade.Config.Set("workflow.enabled", true)
	config := manualConfig()
	config.Repository = RepositoryConfig{UserID: 7, Name: event.Repository, Image: event.Image}
	logic := Workflow{}
	if err := logic.Save(event.Image.Repository, config); err != nil {
		t.Fatal(err)
	}
	rule, err := logic.Rule(event.Image.Repository)
	if err != nil {
		t.Fatal(err)
	}
	if rule.RegistryPassword == "" || rule.RegistryPassword == "test-password" {
		t.Fatal("password must be encrypted")
	}
	facade.Config.Set("registry_cli.default.username", "")
	facade.Config.Set("registry_cli.default.password", "")
	facade.Config.Set("registry_cli.default.url", "https://changed.example.test")
	facade.Config.Set("registry_cli.default.external_domain", "changed.example.test")
	event.Image = ImageContext{}
	event.Tag, event.EventType = "auto-base", 2
	if _, err := logic.OnImagePushed(event); err != nil {
		t.Fatal(err)
	}
	query := dao.Q.RegistryRepositoryDeployRuleMatchLog
	run, err := query.Where(query.WorkflowTaskKey.Eq("")).First()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := logic.decodeExecutionSnapshot(run.EncryptedConfigSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.RegistryUsername != "workflow-admin" || snapshot.RegistryPassword != "test-password" || snapshot.Image.Repository != "changed.example.test/test/image" || snapshot.Image.PlainHTTP {
		t.Fatal("execution did not use saved credentials and current image settings")
	}
	config.Tasks = []Task{config.Tasks[2]}
	// Returning credentials to the current defaults is required only when saving again.
	facade.Config.Set("registry_cli.default.username", "workflow-admin")
	facade.Config.Set("registry_cli.default.password", "test-password")
	if err := logic.Save(snapshot.Image.Repository, config); err != nil {
		t.Fatal(err)
	}
	if _, err := logic.TriggerManual(ImagePushed{Repository: event.Repository, Tag: "next", Digest: event.Digest, EventID: "after-first-task-removal", Image: snapshot.Image}, "unrelated", true); err != nil {
		t.Fatal(err)
	}
}
