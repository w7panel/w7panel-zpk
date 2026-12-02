package formula

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/w7panel/w7panel-zpk/common/accessor"
	"github.com/w7panel/w7panel-zpk/common/entity"
)

func TestFormulaInstallOnlyOnceUsesStoredBaseInfo(t *testing.T) {
	depot := &Depot{basePath: t.TempDir()}
	row := &entity.Formula{Setting: &accessor.FormulaSettingOption{
		BaseInfo: &accessor.FormulaBaseInfoOption{
			Description:     "stored description",
			Annotation:      map[string]interface{}{"channel": "stable"},
			InstallOnlyOnce: true,
		},
	}}

	installOnlyOnce, err := depot.FormulaInstallOnlyOnce(row)
	if err != nil {
		t.Fatal(err)
	}
	if !installOnlyOnce {
		t.Fatal("stored base info was not recognized as install-only-once")
	}
}

func TestFormulaInstallOnlyOnceReadsOnlyLegacyRootManifest(t *testing.T) {
	depot := &Depot{basePath: t.TempDir()}
	row := &entity.Formula{
		ID:              7,
		Name:            "legacy-app",
		Title:           "Legacy App",
		VersionLatestID: 42,
	}
	manifestDir := filepath.Join(depot.basePath, GetFormulaRelativeDir(row.Name, row.VersionLatestID), "files")
	if err := os.MkdirAll(manifestDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := []byte("application:\n  name: Legacy App\n  identifie: legacy-app\n  description: legacy description\n  once: true\n")
	if err := os.WriteFile(filepath.Join(manifestDir, "manifest.yaml"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}

	installOnlyOnce, err := depot.FormulaInstallOnlyOnce(row)
	if err != nil {
		t.Fatal(err)
	}
	if !installOnlyOnce {
		t.Fatal("legacy manifest was not recognized as install-only-once")
	}
}
