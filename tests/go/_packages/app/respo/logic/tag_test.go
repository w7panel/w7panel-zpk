package logic

import (
	"path/filepath"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/service/w7"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestSaveLocalFormulaCategoryWithoutMarket(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "category.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	oldQ, oldSdk := *dao.Q, w7.ZpkMarketSdk
	dao.SetDefault(db)
	w7.ZpkMarketSdk = nil // Saving locally must work without a market client.
	t.Cleanup(func() { *dao.Q = oldQ; w7.ZpkMarketSdk = oldSdk })
	for _, statement := range []string{
		`CREATE TABLE ims_tag (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL)`,
		`CREATE TABLE ims_tag_formula (id INTEGER PRIMARY KEY AUTOINCREMENT, formula_id INTEGER NOT NULL, tag_id INTEGER NOT NULL)`,
		`INSERT INTO ims_tag VALUES (1, 'old')`,
		`INSERT INTO ims_tag_formula (formula_id, tag_id) VALUES (1, 1), (2, 1)`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		tag, err := (Category{}).SaveLocalFormulaCategory(1, " local-category ")
		if err != nil {
			t.Fatal(err)
		}
		if tag.Name != "local-category" {
			t.Fatalf("unexpected name: %q", tag.Name)
		}
		count, err := dao.Q.TagFormula.Where(dao.Q.TagFormula.FormulaID.Eq(1), dao.Q.TagFormula.TagID.Eq(tag.ID)).Count()
		if err != nil || count != 1 {
			t.Fatalf("association count = %d, err = %v", count, err)
		}
	}
	if _, err := (Category{}).SaveLocalFormulaCategory(1, " "); err != nil {
		t.Fatal(err)
	}
	count, err := dao.Q.TagFormula.Where(dao.Q.TagFormula.FormulaID.Eq(1)).Count()
	if err != nil || count != 0 {
		t.Fatalf("cleared association count = %d, err = %v", count, err)
	}
	count, err = dao.Q.TagFormula.Where(dao.Q.TagFormula.FormulaID.Eq(2)).Count()
	if err != nil || count != 1 {
		t.Fatalf("other formula association count = %d, err = %v", count, err)
	}
	count, err = dao.Q.Tag.Where(dao.Q.Tag.Name.Eq("local-category")).Count()
	if err != nil || count != 1 {
		t.Fatalf("category count = %d, err = %v", count, err)
	}
}
