package logic

import (
	"testing"

	"github.com/spf13/viper"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
)

func TestDownloadURLDomain(t *testing.T) {
	previous := facade.Config
	facade.Config = viper.New()
	t.Cleanup(func() { facade.Config = previous })
	for _, test := range []struct{ domain, want string }{
		{"zpk.fan.b2.sz.w7.com", "https://zpk.fan.b2.sz.w7.com/doc/download"},
		{"https://docs.example.com", ""},
		{"http://docs.example.com:8001", ""},
		{"docs.example.com:8001", ""},
		{"docs..example.com", ""},
		{"docs_example.com", ""},
		{"", ""},
		{"%DOMAIN_SSL_URL%", ""},
		{"https://user:password@docs.example.com", ""},
		{"docs.example.com/path", ""},
		{"docs.example.com?token=test", ""},
		{"docs.example.com#test", ""},
		{"ftp://docs.example.com", ""},
	} {
		t.Run(test.domain, func(t *testing.T) {
			facade.Config.Set("document.domain_url", test.domain)
			got, err := (Download{}).URL()
			if test.want == "" {
				if err == nil {
					t.Fatalf("expected invalid domain, got %q", got)
				}
			} else if err != nil || got != test.want {
				t.Fatalf("got %q, %v; want %q", got, err, test.want)
			}
		})
	}
}
