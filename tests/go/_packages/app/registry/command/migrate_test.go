package command

import (
	"testing"

	"github.com/spf13/cobra"
)

func TestMigrationCredentialFlags(t *testing.T) {
	for _, side := range []struct{ name, env string }{{"source", "SOURCE_REGISTRY"}, {"destination", "DESTINATION_REGISTRY"}} {
		t.Run(side.name, func(t *testing.T) {
			t.Setenv(side.env+"_USERNAME", "environment-user")
			t.Setenv(side.env+"_PASSWORD", "environment-password")
			cmd := &cobra.Command{}
			Migrate{}.Configure(cmd)
			endpoint := migrationEndpoint(cmd, side.name, side.env)
			if endpoint.Username != "environment-user" || endpoint.Password != "environment-password" {
				t.Fatal("environment fallback failed")
			}
			if err := cmd.ParseFlags([]string{"--" + side.name + "-username", "argument-user", "--" + side.name + "-password", "argument-password"}); err != nil {
				t.Fatal(err)
			}
			endpoint = migrationEndpoint(cmd, side.name, side.env)
			if endpoint.Username != "argument-user" || endpoint.Password != "argument-password" {
				t.Fatal("flags did not override environment")
			}
			if err := cmd.Flags().Set(side.name+"-password", ""); err != nil {
				t.Fatal(err)
			}
			if migrationEndpoint(cmd, side.name, side.env).Password != "" {
				t.Fatal("explicit empty flag must override environment")
			}
			if cmd.Flags().Lookup(side.name+"-password").DefValue != "" {
				t.Fatal("password must not appear in help defaults")
			}
		})
	}
}
