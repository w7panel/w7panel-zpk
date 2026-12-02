package controller

import (
	logic "github.com/w7panel/w7panel-zpk/common/logic"
	v1 "k8s.io/api/core/v1"
	"testing"
)

func TestInstallFormulaPorts(t *testing.T) {
	parent := logic.Platform{ContainerV2s: []logic.ContainerV2{{Name: "parent", Ports: []v1.ContainerPort{{ContainerPort: 9000}}}}}
	child := logic.Platform{ContainerV2s: []logic.ContainerV2{
		{Name: "init", IsInitContainer: true, Ports: []v1.ContainerPort{{ContainerPort: 1234}}},
		{Name: "worker", Ports: []v1.ContainerPort{{Name: "http", ContainerPort: 9573, Protocol: v1.ProtocolTCP}}},
		{Name: "metrics", Ports: []v1.ContainerPort{{ContainerPort: 9090}}},
	}}
	p, c := installFormulaPorts(parent), installFormulaPorts(child)
	if len(p) != 1 || p[0].ContainerPort != 9000 {
		t.Fatal(p)
	}
	if len(c) != 2 || c[0].ContainerPort != 9573 || c[1].ContainerPort != 9090 || c[0].Name != "http" || c[0].Protocol != v1.ProtocolTCP {
		t.Fatal(c)
	}
	c[0].ContainerPort = 80
	if child.ContainerV2s[1].Ports[0].ContainerPort != 9573 {
		t.Fatal("manifest mutated")
	}
	if got := installFormulaPorts(logic.Platform{}); got == nil || len(got) != 0 {
		t.Fatal(got)
	}
}
