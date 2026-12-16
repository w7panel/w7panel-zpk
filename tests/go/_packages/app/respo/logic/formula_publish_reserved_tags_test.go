package logic

import (
	"testing"

	"github.com/spf13/viper"
	"github.com/w7panel/w7panel-zpk/common/types/registry"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
)

func TestRepositoryPushReservedTagsDoNotSyncVersions(t *testing.T) {
	previous := facade.Config
	facade.Config = viper.New()
	facade.Config.Set("setting.depot.oci_namespace", "zpk_oci")
	t.Cleanup(func() { facade.Config = previous })

	// Reserved tags must return before resolving Depot or accessing the database.
	for _, tag := range []string{"", "shared", "latest"} {
		t.Run(tag, func(t *testing.T) {
			FormulaPublish{}.OnRepositoryPushed(registry.RegistryRepositoryWebHookPayLoad{
				Event: registry.Event{Target: registry.Target{Repository: "zpk_oci/demo", Tag: tag}},
			})
		})
	}
}
