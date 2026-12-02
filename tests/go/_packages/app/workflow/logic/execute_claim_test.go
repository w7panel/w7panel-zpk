package logic

import (
	"errors"
	"path/filepath"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestExecutorClaimsSameRepositoryRunsIndependently(t *testing.T) {
	previousQuery := *dao.Q
	t.Cleanup(func() { *dao.Q = previousQuery })
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "claims.db")+"?_busy_timeout=5000"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	sqlDB.SetMaxOpenConns(4)
	t.Cleanup(func() { _ = sqlDB.Close() })
	// No registry table: claiming depends only on workflow records.
	if err := db.AutoMigrate(&entity.RegistryRepositoryDeployRuleMatchLog{}); err != nil {
		t.Fatal(err)
	}
	dao.SetDefault(db)
	runs := []entity.RegistryRepositoryDeployRuleMatchLog{
		{TriggerRepository: "test/image", WorkflowRunID: "first", ExecutionStatus: "pending"},
		{TriggerRepository: "test/image", WorkflowRunID: "second", ExecutionStatus: "pending"},
		{TriggerRepository: "test/image", WorkflowRunID: "third", ExecutionStatus: "pending"},
		{TriggerRepository: "test/image", WorkflowRunID: "contended", ExecutionStatus: "pending"},
	}
	if err := db.Create(&runs).Error; err != nil {
		t.Fatal(err)
	}
	for _, run := range runs {
		if err := db.Create(&entity.RegistryRepositoryDeployRuleMatchLog{TriggerRepository: run.TriggerRepository, WorkflowRunID: run.WorkflowRunID, WorkflowTaskKey: "build", ExecutionStatus: "pending"}).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, pending := range runs[:3] {
		claimed, err := (&Executor{}).claimRun(t.Context(), pending.ID)
		if err != nil || claimed.WorkflowRunID != pending.WorkflowRunID || claimed.ExecutionStatus != "running" {
			t.Fatalf("same repository run was blocked: %+v, %v", claimed, err)
		}
		if _, err := (&Executor{}).claimRun(t.Context(), pending.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatal("run was claimed twice", err)
		}
	}
	query := dao.Q.RegistryRepositoryDeployRuleMatchLog
	count, err := query.Where(query.ExecutionStatus.Eq("running")).Count()
	if err != nil || count != 6 {
		t.Fatal("coordinators and their tasks were not claimed together", count, err)
	}
	// Independent workers racing for one execution must still have exactly one winner.
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			_, err := (&Executor{}).claimRun(t.Context(), runs[3].ID)
			results <- err
		}()
	}
	close(start)
	winners := 0
	for i := 0; i < 2; i++ {
		if err := <-results; err == nil {
			winners++
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Error(err)
		}
	}
	if winners != 1 {
		t.Fatal("expected exactly one worker to claim the same run", winners)
	}
}
