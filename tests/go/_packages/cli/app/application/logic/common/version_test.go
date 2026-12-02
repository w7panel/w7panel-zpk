package common

import "testing"

func TestNextVersionUsesExistingPatchRule(t *testing.T) {
	for _, tt := range []struct {
		tags []string
		want string
	}{
		{nil, "1.0.0"},
		{[]string{"1.0.9", "1.0.10", "1.0.2"}, "1.0.11"},
		{[]string{"v1.2.3", "v1.2.2"}, "v1.2.4"},
		{[]string{"release", "latest", "shared", "2026.11", "1.2.3", "v2.0.9"}, "v2.0.10"},
		{[]string{"release", "2026.11"}, "1.0.0"},
	} {
		got, err := NextVersion(tt.tags)
		if err != nil || got != tt.want {
			t.Fatalf("next version for %v = %q, %v; want %q", tt.tags, got, err, tt.want)
		}
	}
	for _, value := range []string{"2026.11", "release", "1.2.beta", "1.2.-3", "1.2.3.4", "v", "1.2.3-rc1"} {
		if IsVersion(value) {
			t.Fatalf("accepted invalid version %q", value)
		}
	}
}
