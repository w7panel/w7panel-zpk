package zpk

import "testing"

func TestRemoteFormulaVersionInfoURL(t *testing.T) {
	got, err := RemoteFormulaVersionInfoURL(
		"https://zpk.example/zpk",
		"demo-chart",
		"1.2.3",
	)
	if err != nil {
		t.Fatal(err)
	}
	if got != "https://zpk.example/zpk/respo/v2/info/demo-chart/1.2.3" {
		t.Fatalf("versioned info URL = %q", got)
	}
}
