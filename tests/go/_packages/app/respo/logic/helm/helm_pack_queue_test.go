package helm

import (
	"path/filepath"
	"testing"

	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestFormulaHelmPackQueueDeduplicatesAndRecovers(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "queue.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	oldQ := *dao.Q
	dao.SetDefault(db)
	t.Cleanup(func() { *dao.Q = oldQ; _ = sqlDB.Close() })
	if err := db.AutoMigrate(&entity.Formula{}, &entity.Version{}); err != nil {
		t.Fatal(err)
	}
	for _, value := range []any{
		&entity.Formula{ID: 1, Name: "demo", Title: "Demo"},
		&entity.Version{ID: 1, FormulaID: 1, Name: "1.0.0", PublishStatus: formulalogic.FormulaPublishStatusFail, PublishFailReason: "old failure"},
		&entity.Version{ID: 2, FormulaID: 1, Name: "1.0.1", PublishStatus: formulalogic.FormulaPublishStatusPending},
	} {
		if err := db.Create(value).Error; err != nil {
			t.Fatal(err)
		}
	}
	queue := &FormulaHelmPackQueue{queues: makeFormulaHelmPackQueues()}
	for i := 0; i < 2; i++ {
		if err := queue.Add("demo", "1.0.0", 1); err != nil {
			t.Fatal(err)
		}
	}
	task := formulaHelmPackTask{formulaIdentify: "demo", VersionName: "1.0.0", VersionId: 1}
	if got := len(queue.queueFor(task)); got != 1 {
		t.Fatalf("duplicate task queued %d times, want 1", got)
	}
	stored, err := dao.Q.Version.Where(dao.Q.Version.ID.Eq(1)).First()
	if err != nil || stored.PublishStatus != formulalogic.FormulaPublishStatusPending || stored.PublishFailReason != "" {
		t.Fatalf("retry did not clear failure: %+v, %v", stored, err)
	}
	recovered := &FormulaHelmPackQueue{queues: makeFormulaHelmPackQueues()}
	if err := recovered.Recover(); err != nil {
		t.Fatal(err)
	}
	if err := recovered.Recover(); err != nil {
		t.Fatal(err)
	}
	if got := len(recovered.queueFor(task)); got != 2 {
		t.Fatalf("recovered %d tasks, want 2 without duplicates", got)
	}
	for _, name := range []string{"1.0.0", "1.0.1"} {
		if _, ok := recovered.pending.Load("demo:" + name); !ok {
			t.Fatalf("missing recovered task demo:%s", name)
		}
	}
	first, second := <-recovered.queueFor(task), <-recovered.queueFor(task)
	if first.VersionId == second.VersionId || recovered.queueFor(first) != recovered.queueFor(second) {
		t.Fatalf("versions were not restored into the same application queue: %+v, %+v", first, second)
	}
}
