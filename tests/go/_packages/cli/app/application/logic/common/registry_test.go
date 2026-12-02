package common

import "testing"

func TestResolveTargetPreservesDomainNaming(t *testing.T) {
	for _, tt := range []struct {
		reference string
		namespace string
		want      Target
	}{
		{"guide-name:1.2.3", "docs", Target{Registry: "default.test", Repository: "docs/guide-name", Identifie: "guide-name", Version: "1.2.3"}},
		{"team/web-image:latest", "", Target{Registry: "default.test", Repository: "team/web-image", Identifie: "web-image", Version: "latest"}},
		{"remote.test/team/guide-name:latest", "docs", Target{Registry: "remote.test", Repository: "team/guide-name", Identifie: "guide-name", Version: "latest"}},
		{"http://localhost:5000/team/guide-name:1.0.0", "docs", Target{Registry: "localhost:5000", Repository: "team/guide-name", Identifie: "guide-name", Version: "1.0.0", PlainHTTP: true}},
	} {
		t.Run(tt.reference, func(t *testing.T) {
			got, err := ResolveTarget(tt.reference, "default.test", tt.namespace, false)
			if err != nil || got != tt.want {
				t.Fatalf("resolve = %#v, %v; want %#v", got, err, tt.want)
			}
		})
	}
}
