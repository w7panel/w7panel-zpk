package controller_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	controller "github.com/w7panel/w7panel-zpk/app/workflow/http/controller"
	workflow "github.com/w7panel/w7panel-zpk/app/workflow/logic"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/w7panel/w7panel-zpk/common/function"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
	"github.com/we7coreteam/w7-rangine-go/v2/src/core/err_handler"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestManualWorkflowUsesImageAndRestrictsRepositoryAccess(t *testing.T) {
	previousQuery, previousConfig, previousHandler := *dao.Q, facade.Config, err_handler.DefaultHandler
	t.Cleanup(func() {
		*dao.Q, facade.Config = previousQuery, previousConfig
		err_handler.SetHandler(previousHandler)
	})
	err_handler.SetHandler(func(error) {})

	facade.Config = viper.New()
	facade.Config.Set("workflow.enabled", true)
	facade.Config.Set("registry_cli.default.username", "workflow-admin")
	facade.Config.Set("registry_cli.default.password", "test-password")
	facade.Config.Set("setting.secret", "manual-test")
	facade.Config.Set("setting.depot.storage.local.path", t.TempDir())
	facade.Config.Set("registry_cli.default.external_domain", "registry.example.test")
	digest := "sha256:" + strings.Repeat("a", 64)
	var manifestRequests atomic.Int32
	registry := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		manifestRequests.Add(1)
		switch r.URL.Path {
		case "/v2/":
			w.WriteHeader(http.StatusOK)
		case "/v2/team/systemd/manifests/ubuntu-24.04":
			if r.Header.Get("Authorization") != "" {
				t.Error("public input received output registry credentials")
			}
			w.Header().Set("Content-Length", "256")
			w.Header().Set("Content-Type", "application/vnd.docker.distribution.manifest.v2+json")
			w.Header().Set("Docker-Content-Digest", digest)
			_, _ = w.Write([]byte(`{"schemaVersion":2,"mediaType":"application/vnd.docker.distribution.manifest.v2+json","config":{"mediaType":"application/vnd.docker.container.image.v1+json","size":2,"digest":"` + digest + `"},"layers":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(registry.Close)
	previousTransport := http.DefaultTransport
	http.DefaultTransport = registry.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = previousTransport })
	sourceName := strings.TrimPrefix(registry.URL, "https://") + "/team/systemd"
	facade.Config.Set("registry_cli.default.url", registry.URL)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "workflow.db")), &gorm.Config{})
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
	repository := entity.RegistryRepository{ID: 1, Name: "systemd", Namespace: "team", UserID: 7}
	if err := dao.Q.RegistryRepository.Create(&repository); err != nil {
		t.Fatal(err)
	}
	config := workflow.Config{Tasks: []workflow.Task{{ID: "build", Name: "安装组件", Stage: 1, Action: workflow.ActionBuild, Source: workflow.SourceOriginal, DeployType: 2, MatchType: 1, TagName: "auto-", Dockerfile: "RUN true", TagSuffix: "-cloud"}}}
	actor := &entity.RegistryUser{ID: 7, Role: "user"}
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(func(ctx *gin.Context) { ctx.Set("user", actor) })
	var repositoryQueries atomic.Int32
	if err := db.Callback().Query().After("gorm:query").Register("count_repository_queries", func(query *gorm.DB) {
		if query.Statement.Table == dao.Q.RegistryRepository.TableName() {
			repositoryQueries.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	workflowController := controller.Workflow{}
	engine.POST("/run", workflowController.Run)
	engine.POST("/runs", workflowController.Runs)
	engine.POST("/save", workflowController.Save)
	engine.POST("/get", workflowController.Get)
	post := func(route string, payload any, status int) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, route, bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		engine.ServeHTTP(response, request)
		if response.Code != status {
			t.Fatalf("%s: got %d, want %d: %s", route, response.Code, status, response.Body.String())
		}
		return response
	}
	post("/save", map[string]any{"image_repository": "registry.example.test/team/systemd", "config": config}, 200)
	if repositoryQueries.Load() != 0 {
		t.Fatalf("initial rule save queried the repository %d times, want 0", repositoryQueries.Load())
	}
	repositoryQueries.Store(0)
	// Subsequent operations must depend solely on saved workflow configuration.
	if err := db.Migrator().DropTable(&entity.RegistryRepository{}); err != nil {
		t.Fatal(err)
	}
	facade.Config.Set("registry_cli.default.external_domain", "changed.example.test")
	config.Repository = workflow.RepositoryConfig{UserID: 8, Name: "forged/repository"}
	post("/save", map[string]any{"image_repository": "registry.example.test/team/systemd", "config": config}, 200)
	post("/get", map[string]any{"image_repository": "registry.example.test/team/systemd"}, 200)
	post("/run", map[string]any{"image_repository": "registry.example.test/team/systemd", "task_id": "build", "image": sourceName + ":ubuntu-24.04"}, 200)
	if repositoryQueries.Load() != 0 {
		t.Fatalf("manual run queried the repository %d times, want 0", repositoryQueries.Load())
	}
	var run entity.RegistryRepositoryDeployRuleMatchLog
	query := dao.Q.RegistryRepositoryDeployRuleMatchLog
	if err := query.Where(query.WorkflowTaskKey.Eq("")).Scan(&run); err != nil || run.TriggerDigest != "" || run.ExecutionStatus != "pending" {
		t.Fatalf("source was not resolved and queued: %+v, %v", run, err)
	}
	if run.ImageName != sourceName+":ubuntu-24.04" || run.TriggerRepository != "team/systemd" || run.TriggerTag != "ubuntu-24.04" {
		t.Fatalf("input and output repository were mixed: image=%s repository=%s tag=%s", run.ImageName, run.TriggerRepository, run.TriggerTag)
	}
	plaintext, err := function.AesDecrypt(run.EncryptedConfigSnapshot, function.GetMd5("manual-test"))
	if err != nil {
		t.Fatal(err)
	}
	var snapshot struct {
		Image workflow.ImageContext `json:"image"`
	}
	if err := json.Unmarshal([]byte(plaintext), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Image.Reference != sourceName+":ubuntu-24.04" || snapshot.Image.Repository != "changed.example.test/team/systemd" || snapshot.Image.Host != "changed.example.test" {
		t.Fatalf("execution ignored the current registry domain: %+v", snapshot.Image)
	}
	post("/run", map[string]any{"image_repository": "registry.example.test/team/systemd", "task_id": "build", "image": sourceName + ":missing"}, 200)
	post("/run", map[string]any{"image_repository": "registry.example.test/team/systemd", "task_id": "build", "image": "../escape"}, 500)
	post("/run", map[string]any{"image_repository": "registry.example.test/team/systemd", "task_id": "build", "image": sourceName + "@" + digest}, 500)
	post("/run", map[string]any{"image_repository": "registry.example.test/team/systemd", "task_id": "build", "image": ""}, 500)
	actor.ID = 8
	post("/get", map[string]any{"image_repository": "registry.example.test/team/systemd"}, 500)
	post("/save", map[string]any{"image_repository": "registry.example.test/team/systemd", "config": config}, 500)
	post("/run", map[string]any{"image_repository": "registry.example.test/team/systemd", "task_id": "build", "image": sourceName + ":ubuntu-24.04"}, 500)
	if manifestRequests.Load() != 0 {
		t.Fatal("run endpoint must not contact the source registry")
	}
	count, err := query.Where(query.WorkflowTaskKey.Eq("")).Count()
	if err != nil || count != 2 {
		t.Fatalf("failed requests left extra runs: %d, %v", count, err)
	}
	actor.ID = 7
	for index := 0; index < 12; index++ {
		row := entity.RegistryRepositoryDeployRuleMatchLog{TriggerRepository: "team/systemd", WorkflowRunID: "history", WorkflowTaskKey: "build"}
		// Every run/task pair has its own unique key.
		row.WorkflowRunID += strings.Repeat("x", index)
		if err := query.Create(&row); err != nil {
			t.Fatal(err)
		}
	}
	for _, scenario := range []struct{ page, size, count int }{{0, 0, 10}, {2, 5, 5}, {3, 5, 4}, {4, 5, 0}} {
		response := post("/runs", map[string]any{"image_repository": "registry.example.test/team/systemd", "task_id": "build", "page": scenario.page, "page_size": scenario.size}, 200)
		var result struct {
			Data struct {
				List  []entity.RegistryRepositoryDeployRuleMatchLog `json:"list"`
				Total int64                                         `json:"total"`
				Page  int                                           `json:"page"`
				Limit int                                           `json:"limit"`
			} `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		expectedPage, expectedSize := scenario.page, scenario.size
		if expectedPage == 0 {
			expectedPage = 1
		}
		if expectedSize == 0 {
			expectedSize = 10
		}
		if result.Data.Total != 14 || len(result.Data.List) != scenario.count || result.Data.Page != expectedPage || result.Data.Limit != expectedSize {
			t.Fatalf("unexpected pagination response: %s", response.Body.String())
		}
	}
	post("/runs", map[string]any{"image_repository": "registry.example.test/team/systemd", "task_id": "build", "page": -1}, 500)
	post("/runs", map[string]any{"image_repository": "registry.example.test/team/systemd", "task_id": "build", "page_size": 101}, 500)
	if repositoryQueries.Load() != 0 {
		t.Fatalf("saved workflow queried repository metadata %d times", repositoryQueries.Load())
	}
	savedRule, err := (workflow.Workflow{}).Rule("registry.example.test/team/systemd")
	saved := workflow.RepositoryConfig{}
	if err == nil {
		saved.UserID = savedRule.UserID
		saved.Name = savedRule.RepositoryName
		config, configErr := (workflow.Workflow{}).Get("registry.example.test/team/systemd")
		if configErr != nil {
			t.Fatal(configErr)
		}
		saved.Image = config.Repository.Image
	}
	if err != nil || saved.UserID != 7 || saved.Name != "team/systemd" || saved.Image.Host != "changed.example.test" {
		t.Fatalf("saved owner or target changed: %+v, %v", saved, err)
	}
}
