package logic

import (
	"fmt"
	"testing"
	"time"

	"github.com/w7panel/w7panel-zpk/common/entity"
)

func TestRunsPaginationKeepsTaskRepositoryFiltersAndStableOrder(t *testing.T) {
	db, _ := pushFixture(t)
	now := time.Now()
	for index := 0; index < 23; index++ {
		row := entity.RegistryRepositoryDeployRuleMatchLog{TriggerRepository: "test/image", WorkflowRunID: fmt.Sprintf("run-%d", index), WorkflowTaskKey: "build", CreatedAt: now}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []entity.RegistryRepositoryDeployRuleMatchLog{
		{TriggerRepository: "other/image", WorkflowRunID: "other-repository", WorkflowTaskKey: "build"},
		{TriggerRepository: "test/image", WorkflowRunID: "other-task", WorkflowTaskKey: "deploy"},
		{TriggerRepository: "test/image", WorkflowRunID: "coordinator"},
		{TriggerRepository: "test/image", WorkflowTaskKey: "build"},
	} {
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, scenario := range []struct{ page, size, count, firstID int }{{1, 10, 10, 23}, {2, 10, 10, 13}, {3, 10, 3, 3}, {4, 10, 0, 0}, {2, 20, 3, 3}} {
		rows, total, err := (Workflow{}).Runs("registry.example.test/test/image", "build", scenario.page, scenario.size)
		if err != nil || total != 23 || len(rows) != scenario.count {
			t.Fatalf("page %d size %d: count=%d total=%d error=%v", scenario.page, scenario.size, len(rows), total, err)
		}
		for index, row := range rows {
			if row.ID != int32(scenario.firstID-index) {
				t.Fatalf("unstable pagination: got ID %d", row.ID)
			}
		}
	}
	rows, total, err := (Workflow{}).Runs("registry.example.test/test/image", "", 1, 10)
	if err != nil || total != 1 || len(rows) != 1 || rows[0].WorkflowRunID != "coordinator" {
		t.Fatalf("coordinator filter changed: count=%d total=%d error=%v", len(rows), total, err)
	}
}
