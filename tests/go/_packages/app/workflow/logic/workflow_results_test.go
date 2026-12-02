package logic

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"gorm.io/gorm"
	"helm.sh/helm/v3/pkg/release"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func resultFixture(t *testing.T) (*gorm.DB, entity.RegistryRepositoryDeployRuleMatchLog) {
	t.Helper()
	db, _ := pushFixture(t)
	config := Config{Tasks: []Task{{ID: "build", Name: "关闭上传进度", Action: ActionBuild, Stage: 1}, {ID: "deploy", Name: "更新 PHP", Action: ActionDeploy, Stage: 2}, {ID: "later", Name: "后续部署", Action: ActionDeploy, Stage: 3}}}
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := (Workflow{}).encryptConfigSnapshot(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	run := entity.RegistryRepositoryDeployRuleMatchLog{TriggerRepository: "registry.example.test/test/image", WorkflowRunID: "test-run", TriggerTag: "latest", ExecutionStatus: "failed", EncryptedConfigSnapshot: snapshot}
	if err := db.Create(&run).Error; err != nil {
		t.Fatal(err)
	}
	for _, task := range config.Tasks {
		row := entity.RegistryRepositoryDeployRuleMatchLog{TriggerRepository: "registry.example.test/test/image", WorkflowRunID: run.WorkflowRunID, WorkflowTaskKey: task.ID, ExecutionStatus: "running"}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	return db, run
}

func resultPod(name, task string, code int32, message string) *corev1.Pod {
	return &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: executionNamespace, Labels: map[string]string{"w7.cc/workflow-run": "wf-test-run"}}, Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: task}}}, Status: corev1.PodStatus{ContainerStatuses: []corev1.ContainerStatus{{Name: task, State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: code, Reason: "StartError", Message: message}}}}}}
}

func TestTaskResultsKeepEarlierSuccessWhenLaterTaskFails(t *testing.T) {
	_, run := resultFixture(t)
	digest := "sha256:" + strings.Repeat("a", 64)
	client := fake.NewSimpleClientset(resultPod("first", "build", 0, "registry.test/php@"+digest), resultPod("second", "deploy", 128, "/bin/sh: no such file or directory"))
	if err := (&Executor{}).persistTaskResults(client, run, nil, true); err != nil {
		t.Fatal(err)
	}
	q := dao.Q.RegistryRepositoryDeployRuleMatchLog
	rows, err := q.Where(q.WorkflowRunID.Eq(run.WorkflowRunID), q.WorkflowTaskKey.Neq("")).Order(q.ID).Find()
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].ExecutionStatus != "succeeded" || rows[0].FailureReason != "" || rows[0].BuildOutputDigest != digest {
		t.Fatalf("successful build changed: %+v", rows[0])
	}
	if rows[1].ExecutionStatus != "failed" || !strings.Contains(rows[1].FailureReason, "/bin/sh") {
		t.Fatalf("failure missing: %+v", rows[1])
	}
	if rows[2].ExecutionStatus != "skipped" {
		t.Fatalf("unstarted task: %+v", rows[2])
	}
}

func TestHelmHookPreservesSuccessWhenPodCollectionFails(t *testing.T) {
	_, run := resultFixture(t)
	client := fake.NewSimpleClientset()
	client.PrependReactor("list", "pods", func(ktesting.Action) (bool, runtime.Object, error) { return true, nil, errors.New("pods forbidden") })
	installed := &release.Release{Hooks: []*release.Hook{{Kind: "Job", Manifest: "apiVersion: batch/v1\nkind: Job\nspec:\n  template:\n    spec:\n      containers:\n        - name: build\n", LastRun: release.HookExecution{Phase: release.HookPhaseSucceeded}}}}
	if err := (&Executor{}).persistTaskResults(client, run, installed, true); err == nil {
		t.Fatal("collection failure hidden")
	}
	q := dao.Q.RegistryRepositoryDeployRuleMatchLog
	rows, err := q.Where(q.WorkflowRunID.Eq(run.WorkflowRunID), q.WorkflowTaskKey.Neq("")).Order(q.ID).Find()
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].ExecutionStatus != "succeeded" {
		t.Fatalf("hook success lost: %+v", rows[0])
	}
	if rows[1].ExecutionStatus != "unknown" {
		t.Fatalf("missing results must not be skipped: %+v", rows[1])
	}
}

func TestStageResultsSurviveJobTTLAndFinalCollection(t *testing.T) {
	_, run := resultFixture(t)
	run.ExecutionStatus = "running"
	digest := "sha256:" + strings.Repeat("b", 64)
	first := resultPod("first", "build", 0, "registry.test/php@"+digest)
	second := resultPod("second", "deploy", 0, "")
	second.Status.ContainerStatuses[0].State = corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}
	client := fake.NewSimpleClientset(first, second)
	executor := &Executor{}
	if err := executor.persistTaskResults(client, run, nil, false); err != nil {
		t.Fatal(err)
	}
	query := dao.Q.RegistryRepositoryDeployRuleMatchLog
	build, err := query.Where(query.WorkflowTaskKey.Eq("build")).First()
	if err != nil || build.ExecutionStatus != "succeeded" || build.BuildOutputDigest != digest || !strings.Contains(build.K8sLog, "first / build") {
		t.Fatalf("completed stage was not archived: %+v, %v", build, err)
	}
	unfinished, err := query.Where(query.WorkflowTaskKey.In("deploy", "later")).Find()
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range unfinished {
		if task.ExecutionStatus != "running" || task.FailureReason != "" {
			t.Fatalf("stage collection classified unfinished task: %+v", task)
		}
	}
	if err := client.CoreV1().Pods(executionNamespace).Delete(context.Background(), first.Name, metav1.DeleteOptions{}); err != nil {
		t.Fatal(err)
	}
	logs, err := (Workflow{}).readLogs(context.Background(), client, run, 100, "build")
	if err != nil || !logs.Archived || !strings.Contains(logs.Log, build.K8sLog) {
		t.Fatalf("expired stage logs unavailable while later stage runs: %+v, %v", logs, err)
	}
	second.Status.ContainerStatuses[0].State = corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Reason: "Error", Message: "deploy failed"}}
	if _, err := client.CoreV1().Pods(executionNamespace).UpdateStatus(context.Background(), second, metav1.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	installed := &release.Release{Hooks: []*release.Hook{{Kind: "Job", Manifest: "apiVersion: batch/v1\nkind: Job\nspec:\n  template:\n    spec:\n      containers:\n        - name: build\n", LastRun: release.HookExecution{Phase: release.HookPhaseSucceeded}}}}
	if err := executor.persistTaskResults(client, run, installed, true); err != nil {
		t.Fatal(err)
	}
	archived, err := query.Where(query.WorkflowTaskKey.Eq("build")).First()
	if err != nil || archived.ExecutionStatus != "succeeded" || archived.K8sLog != build.K8sLog || archived.BuildOutputDigest != digest {
		t.Fatalf("final collection overwrote archived stage: %+v, %v", archived, err)
	}
	failed, err := query.Where(query.WorkflowTaskKey.Eq("deploy")).First()
	if err != nil || failed.ExecutionStatus != "failed" || !strings.Contains(failed.FailureReason, "deploy failed") {
		t.Fatalf("later stage failure missing: %+v, %v", failed, err)
	}
	skipped, err := query.Where(query.WorkflowTaskKey.Eq("later")).First()
	if err != nil || skipped.ExecutionStatus != "skipped" {
		t.Fatalf("unstarted stage was not classified at workflow end: %+v, %v", skipped, err)
	}
}

func TestStageCollectionFailureDoesNotClassifyUnfinishedTasks(t *testing.T) {
	_, run := resultFixture(t)
	client := fake.NewSimpleClientset()
	client.PrependReactor("list", "pods", func(ktesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("pods forbidden")
	})
	if err := (&Executor{}).persistTaskResults(client, run, nil, false); err == nil {
		t.Fatal("collection failure hidden")
	}
	query := dao.Q.RegistryRepositoryDeployRuleMatchLog
	count, err := query.Where(query.WorkflowTaskKey.Neq(""), query.ExecutionStatus.Eq("running")).Count()
	if err != nil || count != 3 {
		t.Fatalf("failed stage collection changed unfinished tasks: %d, %v", count, err)
	}
}

func TestLogsAreRestrictedToTheSelectedTask(t *testing.T) {
	_, run := resultFixture(t)
	q := dao.Q.RegistryRepositoryDeployRuleMatchLog
	if _, err := q.Where(q.WorkflowTaskKey.Eq("build")).UpdateSimple(q.ExecutionStatus.Value("succeeded"), q.K8sLog.Value("saved build log")); err != nil {
		t.Fatal(err)
	}
	client := fake.NewSimpleClientset(resultPod("second", "deploy", 128, "/bin/sh missing"))
	result, err := (Workflow{}).readLogs(context.Background(), client, run, 100, "build")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Archived || !strings.Contains(result.Log, "saved build log") {
		t.Fatalf("archived task lost: %+v", result)
	}
	if strings.Contains(result.Log, "更新 PHP") {
		t.Fatal("another task leaked into selected task logs")
	}
	result, err = (Workflow{}).readLogs(context.Background(), client, run, 100, "deploy")
	if err != nil {
		t.Fatal(err)
	}
	if result.Archived || result.Status != "failed" || !strings.Contains(result.Log, "/bin/sh missing") {
		t.Fatalf("live task result missing: %+v", result)
	}
	if strings.Contains(result.Log, "saved build log") {
		t.Fatal("another task log leaked")
	}
}

func TestArchivedLogsDoNotRequireKubernetes(t *testing.T) {
	_, run := resultFixture(t)
	query := dao.Q.RegistryRepositoryDeployRuleMatchLog
	if _, err := query.Where(query.WorkflowTaskKey.Eq("build")).UpdateSimple(query.ExecutionStatus.Value("succeeded"), query.K8sLog.Value("first\nsecond\nthird\n")); err != nil {
		t.Fatal(err)
	}
	result, err := (Workflow{}).Logs(context.Background(), run, 2, "build")
	if err != nil {
		t.Fatal(err)
	}
	if !result.Archived || result.Status != "succeeded" || result.Log != "second\nthird" {
		t.Fatalf("unexpected archive: %+v", result)
	}
	client := fake.NewSimpleClientset()
	client.PrependReactor("list", "pods", func(ktesting.Action) (bool, runtime.Object, error) {
		t.Fatal("archived logs queried Kubernetes")
		return true, nil, errors.New("unavailable")
	})
	if _, err := (Workflow{}).readLogs(context.Background(), client, run, 2, "build"); err != nil {
		t.Fatal(err)
	}
}
