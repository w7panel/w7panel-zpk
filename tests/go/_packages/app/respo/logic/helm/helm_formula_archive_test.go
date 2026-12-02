package helm

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/golobby/container/v3/pkg/container"
	"github.com/spf13/viper"
	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	commonlogic "github.com/w7panel/w7panel-zpk/common/logic"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
)

func TestFormulaArchiveCacheRepackAndFailureCleanup(t *testing.T) {
	previousContainer, previousConfig := facade.Container, facade.Config
	t.Cleanup(func() { facade.Container, facade.Config = previousContainer, previousConfig })
	facade.Container, facade.Config = container.New(), viper.New()
	base := t.TempDir()
	facade.Config.Set("setting.depot.storage.local.path", base)
	if err := formulalogic.RegisterDepot(); err != nil {
		t.Fatal(err)
	}
	manifest := contractManifest()
	formula := formulalogic.Formula{Manifest: &manifest, VersionId: 42}
	archive, err := PackFormulaToHelmAndPack(formula, false)
	if err != nil {
		t.Fatal(err)
	}
	if archive != filepath.Join(base, "Helm", "contract_app-42.tgz") {
		t.Fatalf("archive path = %q", archive)
	}
	if len(contractObjectsOfKind(renderContractChart(t, archive, nil), "Deployment")) != 1 {
		t.Fatal("archive missing workload")
	}
	original, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Platform.ContainerV2s[0].Image = "example.invalid/web:2.0.0"
	cached, err := PackFormulaToHelmAndPack(formula, false)
	if err != nil || cached != archive {
		t.Fatalf("cached = %q, %v", cached, err)
	}
	content, err := os.ReadFile(cached)
	if err != nil || !bytes.Equal(original, content) {
		t.Fatalf("cache unexpectedly rebuilt: %v", err)
	}
	if _, err := PackFormulaToHelmAndPack(formula, true); err != nil {
		t.Fatal(err)
	}
	deployment := contractObjectsOfKind(renderContractChart(t, archive, nil), "Deployment")[0]
	pod := deployment.Object["spec"].(map[string]interface{})["template"].(map[string]interface{})["spec"].(map[string]interface{})
	if image := pod["containers"].([]interface{})[0].(map[string]interface{})["image"]; image != "example.invalid/web:2.0.0" {
		t.Fatalf("repack image = %v", image)
	}
	valid, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Application.Type = commonlogic.HelmApp
	manifest.Platform.Helm.ChartName = filepath.Join(base, "missing.tgz")
	if path, err := PackFormulaToHelmAndPack(formula, true); err == nil || path != "" {
		t.Fatalf("failed repack = %q, %v", path, err)
	}
	content, err = os.ReadFile(archive)
	if err != nil || !bytes.Equal(valid, content) {
		t.Fatalf("failed generation damaged cached archive: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(archive))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("build directories leaked: %v", entries)
	}
}
