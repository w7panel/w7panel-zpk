package formula

import (
	"testing"

	"github.com/spf13/viper"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
)

func TestTicketPreservesDomain(t *testing.T) {
	oldConfig := facade.Config
	config := viper.New()
	config.Set("setting.secret", "test-secret")
	facade.Config = config
	t.Cleanup(func() { facade.Config = oldConfig })

	original := TicketInfo{
		FormulaId:      1,
		ConsoleUid:     2,
		FormulaVersion: "1.0.0",
		OrderSn:        "ORDER-1",
		Reinstall:      true,
		Domain:         "app.example.com",
		AppIdentify:    "app-release",
	}
	ticket, err := CreateTicket(original)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := ParseTicket(ticket)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Domain != original.Domain {
		t.Fatalf("domain = %q, want %q", parsed.Domain, original.Domain)
	}
	if parsed.AppIdentify != original.AppIdentify {
		t.Fatalf("app identify = %q, want %q", parsed.AppIdentify, original.AppIdentify)
	}
	if parsed.Reinstall != original.Reinstall {
		t.Fatalf("reinstall = %v, want %v", parsed.Reinstall, original.Reinstall)
	}
}
