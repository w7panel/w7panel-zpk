package helm

import (
	"os"
	"path/filepath"
	"strings"
)

// WithPanelAPIGroupMigration 在下载副本中切换 ZPK 生成的 MicroApp、Site 及其 AppGroup 引用。
// 需在动态菜单之后执行，市场和资源售卖的 MicroApp 也位于一级子 Chart。
func WithPanelAPIGroupMigration() DynamicHelmPackageOption {
	return func(options *dynamicHelmPackageOptions) error {
		return options.addTransform("panel-api-group-v1", func(chartDir string) error {
			templates := filepath.Join(chartDir, "templates")
			paths := []string{
				filepath.Join(templates, "microapp.yaml"),
				filepath.Join(templates, "site-register-site.yaml"),
			}
			charts := filepath.Join(chartDir, "charts")
			entries, err := os.ReadDir(charts)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			for _, entry := range entries {
				if entry.IsDir() {
					paths = append(paths, filepath.Join(charts, entry.Name(), "templates", "microapp.yaml"))
				}
			}
			for _, path := range paths {
				if err := migratePanelAPIGroupTemplate(path); err != nil {
					return err
				}
			}
			return nil
		})
	}
}

func migratePanelAPIGroupTemplate(path string) error {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	// 自带 Chart 可能有同名文件。只匹配生成模板的资源头和 Site 目标，保留用户文本。
	const old = "apiVersion: w7panel.w7.com/v1alpha1"
	const current = "apiVersion: w7panel.com/v1alpha1"
	text := string(raw)
	updated := text
	switch filepath.Base(path) {
	case "microapp.yaml":
		if strings.Contains(text, `{{- $applicationIdentify := "`) && strings.Contains(text, "\n  frontendUrl: /ui/microapp/") {
			const kind = "\nkind: MicroApp\nmetadata:"
			updated = strings.Replace(text, "\n"+old+kind, "\n"+current+kind, 1)
		}
	case "site-register-site.yaml":
		if strings.Contains(text, "\n  host: {{ .Values.DOMAIN_URL }}\n") && strings.Contains(text, "\n  siteIdentifier: ") {
			const kind = "\nkind: Site\nmetadata:"
			const target = "\n  target:\n    "
			const group = "\n    kind: AppGroup\n"
			updated = strings.Replace(text, old+kind, current+kind, 1)
			updated = strings.Replace(updated, target+old+group, target+current+group, 1)
		}
	}
	if updated == text {
		return nil
	}
	return os.WriteFile(path, []byte(updated), 0600)
}
