package formula

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/w7panel/w7panel-zpk/common/dao"
	"github.com/w7panel/w7panel-zpk/common/entity"
	"github.com/w7panel/w7panel-zpk/common/logic"
	"sigs.k8s.io/yaml"
)

func developmentTypeGroup(kind string) string {
	switch kind {
	case "", "front", logic.HelmApp:
		return logic.Docker_App
	case "environment":
		return logic.TraditionApp
	default:
		return kind
	}
}

func IsDevelopmentType(kind string) bool {
	switch kind {
	case logic.Docker_App, logic.TraditionApp, logic.PluginApp, logic.SystemImageApp,
		logic.CloudDesktopApp, logic.GatewayPluginApp, logic.MetricsPluginApp:
		return true
	}
	return false
}

var (
	ErrUnsupportedDevelopmentType = errors.New("不支持的应用类型")
	ErrFormulaTypeConflict        = errors.New("应用标识已存在，请使用其他标识")
)

func (self *Depot) rootManifestContent(row *entity.Formula) ([]byte, error) {
	f := &Formula{Name: row.Name, VersionId: row.VersionLatestID}
	path := filepath.Join(self.basePath, f.GetFilesRelativeDir(), "manifest.yaml")
	content, err := os.ReadFile(path)
	if !os.IsNotExist(err) {
		return content, err
	}
	if err := self.unPackManifestFilesFromOci(f); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func (self *Depot) developmentType(row *entity.Formula) (string, error) {
	content, err := self.rootManifestContent(row)
	if err != nil {
		return "", err
	}
	var root struct {
		Application struct {
			Type string `json:"type"`
		} `json:"application"`
	}
	if err := yaml.Unmarshal(content, &root); err != nil {
		return "", err
	}
	return developmentTypeGroup(root.Application.Type), nil
}

// ListByDevelopmentType reads only root manifests until the page is known.
// The caller has already scoped and ordered the query by owner, status and search.
func (self *Depot) ListByDevelopmentType(ctx context.Context, query dao.IFormulaDo, kind string, page, limit int) ([]*entity.Formula, int64, error) {
	if page <= 0 || limit <= 0 {
		return nil, 0, errors.New("分页参数无效")
	}
	f := dao.Q.Formula
	rows, err := query.WithContext(ctx).Select(f.ID, f.Name, f.VersionLatestID).Find()
	if err != nil {
		return nil, 0, err
	}
	var ids []int32
	var total int64
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		current, err := self.developmentType(row)
		if err != nil {
			slog.Warn("load formula type failed", "formula", row.Name, "err", err)
			continue
		}
		if current != kind {
			continue
		}
		if total/int64(limit) == int64(page-1) {
			ids = append(ids, row.ID)
		}
		total++
	}
	if len(ids) == 0 {
		return nil, total, nil
	}
	items, err := query.Where(f.ID.In(ids...)).Preload(f.Tag, f.Version).Find()
	return items, total, err
}
