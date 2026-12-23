package helm

import (
	"embed"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

//go:embed helm_templates/*.tpl
var helmTemplateFS embed.FS

func loadHelmTemplate(name string) (string, error) {
	content, err := helmTemplateFS.ReadFile(path.Join("helm_templates", name))
	if err != nil {
		return "", fmt.Errorf("读取 Helm 模板失败 %s: %w", name, err)
	}
	return string(content), nil
}

// 网关插件和独立的 MicroApp 子 Chart 没有通用 _helpers.tpl。
// 多种生成模板可以共用同一份定义，不能覆盖自带 Chart 的同名文件。
func ensureAppGroupHelper(dir string) error {
	const name = "_w7panel-appgroup.tpl"
	helper, err := loadHelmTemplate(name)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	current, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return writeFile(path, helper)
	}
	if err != nil {
		return err
	}
	if string(current) != helper {
		return fmt.Errorf("自带 Chart 模板 %s 与 ZPK 分组模板重名", name)
	}
	return nil
}

func writeHelmTemplateFile(rootDir, outputName, templateName string) error {
	content, err := loadHelmTemplate(templateName)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(rootDir, outputName), content)
}

func renderHelmTemplatePlaceholders(content string, values map[string]string) string {
	replacements := make([]string, 0, len(values)*2)
	for placeholder, value := range values {
		replacements = append(replacements, placeholder, value)
	}
	return strings.NewReplacer(replacements...).Replace(content)
}
