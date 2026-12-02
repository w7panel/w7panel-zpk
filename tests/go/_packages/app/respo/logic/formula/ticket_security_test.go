package formula

import (
	"testing"

	"github.com/spf13/viper"
	"github.com/we7coreteam/w7-rangine-go/v2/pkg/support/facade"
)

func TestTicketUsesLegacyAESFormat(t *testing.T) {
	oldConfig := facade.Config
	config := viper.New()
	config.Set("setting.secret", "test-ticket-secret")
	facade.Config = config
	t.Cleanup(func() { facade.Config = oldConfig })

	want := TicketInfo{FormulaId: 12, ConsoleUid: 34, FormulaVersion: "1.2.3", OrderSn: "order-1"}
	ticket, err := CreateTicket(want)
	if err != nil {
		t.Fatalf("GetTicket: %v", err)
	}
	got, err := ParseTicket(ticket)
	if err != nil {
		t.Fatalf("ParseTicket: %v", err)
	}
	if got.FormulaId != want.FormulaId || got.ConsoleUid != want.ConsoleUid || got.FormulaVersion != want.FormulaVersion || got.OrderSn != want.OrderSn {
		t.Fatalf("unexpected ticket info: %#v", got)
	}
	if len(ticket) > 3 && ticket[:3] == "v2." {
		t.Fatalf("ticket must not contain a version prefix: %s", ticket)
	}

	legacyBase64, err := decodeURLSafeTicket(ticket)
	if err != nil {
		t.Fatalf("decode URL-safe ticket: %v", err)
	}
	if _, err := ParseTicket(legacyBase64); err != nil {
		t.Fatalf("legacy standard Base64 ticket should remain valid: %v", err)
	}
}
