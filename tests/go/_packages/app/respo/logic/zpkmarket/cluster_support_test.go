package zpkmarket

import (
	"context"
	"errors"
	"testing"
	"time"

	formulalogic "github.com/w7panel/w7panel-zpk/app/respo/logic/formula"
	"github.com/w7panel/w7panel-zpk/common/entity"
	zpk_market "github.com/w7panel/w7panel-zpk/common/service/w7/zpk-market"
)

func TestFormulaClusterSupport(t *testing.T) {
	categories := []zpk_market.FormulaCategory{
		{Name: "通用", Setting: zpk_market.FormulaCategorySetting{SupportCluster: "all"}},
		{Name: "主集群应用", Setting: zpk_market.FormulaCategorySetting{SupportCluster: "main"}},
		{Name: "子集群应用", Setting: zpk_market.FormulaCategorySetting{SupportCluster: "sub"}},
		{Name: "禁用", Setting: zpk_market.FormulaCategorySetting{SupportCluster: "none"}},
	}
	tests := []struct {
		name string
		tags []entity.Tag
		want string
	}{
		{name: "没有分类", want: ClusterSupportAll},
		{name: "通用分类", tags: []entity.Tag{{Name: "通用"}}, want: ClusterSupportAll},
		{name: "主集群分类", tags: []entity.Tag{{Name: "主集群应用"}}, want: ClusterLevelMain},
		{name: "主子分类取交集", tags: []entity.Tag{{Name: "主集群应用"}, {Name: "子集群应用"}}, want: ClusterSupportNone},
		{name: "多个分类取交集", tags: []entity.Tag{{Name: "通用"}, {Name: "禁用"}}, want: ClusterSupportNone},
		{name: "未知分类保持兼容", tags: []entity.Tag{{Name: "本地分类"}}, want: ClusterSupportAll},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			formula := formulalogic.Formula{Tags: tt.tags}
			if got := FormulaClusterSupport(formula, categories); got != tt.want {
				t.Fatalf("FormulaClusterSupport() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestFormulaCategoryRequestTimeout(t *testing.T) {
	if formulaCategoryRequestTimeout != 10*time.Second {
		t.Fatalf("formula category request timeout = %s, want 10s", formulaCategoryRequestTimeout)
	}
}

func TestGetFormulaClusterSupportReturnsEmptyOnTimeout(t *testing.T) {
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	formula := formulalogic.Formula{Tags: []entity.Tag{{Name: "主集群应用"}}}
	supportCluster, err := getFormulaClusterSupport(ctx, formula, func(ctx context.Context, _ int) ([]zpk_market.FormulaCategory, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if supportCluster != "" {
		t.Fatalf("support cluster = %q, want empty", supportCluster)
	}
}

func TestGetFormulaClusterSupportKeepsNonTimeoutErrors(t *testing.T) {
	wantErr := errors.New("market unavailable")
	formula := formulalogic.Formula{Tags: []entity.Tag{{Name: "主集群应用"}}}
	_, err := getFormulaClusterSupport(context.Background(), formula, func(context.Context, int) ([]zpk_market.FormulaCategory, error) {
		return nil, wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("error = %v, want %v", err, wantErr)
	}
}
