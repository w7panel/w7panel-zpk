package service

import (
	"context"
	"errors"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestKubernetesDeploymentQueriesAndPatch(t *testing.T) {
	template := corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app", Image: "original:latest"}}}}
	metadata := metav1.ObjectMeta{Name: "app", Namespace: "target"}
	client := fake.NewSimpleClientset(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "target"}},
		&appsv1.Deployment{ObjectMeta: metadata, Spec: appsv1.DeploymentSpec{Template: template}},
		&appsv1.DaemonSet{ObjectMeta: metadata, Spec: appsv1.DaemonSetSpec{Template: template}},
		&appsv1.StatefulSet{ObjectMeta: metadata, Spec: appsv1.StatefulSetSpec{Template: template}},
	)
	service := Kubernetes{Client: client}
	ctx := context.Background()
	names, err := service.Namespaces(ctx)
	if err != nil || len(names) != 1 || names[0] != "target" {
		t.Fatal("namespace selector failed", names, err)
	}
	for _, kind := range []string{"deployments", "daemonsets", "statefulsets"} {
		t.Run(kind, func(t *testing.T) {
			names, err := service.Applications(ctx, "target", kind)
			if err != nil || len(names) != 1 || names[0] != "app" {
				t.Fatal("application selector failed", names, err)
			}
			containers, err := service.Containers(ctx, "target", kind, "app")
			if err != nil || len(containers) != 1 || containers[0] != "app" {
				t.Fatal("container selector failed", containers, err)
			}
			if _, err := service.PatchImage(ctx, "target", kind, "app", "app", "rebuilt@sha256:test"); err != nil {
				t.Fatal(err)
			}
		})
	}
	deployment, err := client.AppsV1().Deployments("target").Get(ctx, "app", metav1.GetOptions{})
	if err != nil || deployment.Spec.Template.Spec.Containers[0].Image != "rebuilt@sha256:test" {
		t.Fatal("patch did not update deployment image", err)
	}
	expected := errors.New("cluster unavailable")
	client.PrependReactor("list", "namespaces", func(k8stesting.Action) (bool, runtime.Object, error) { return true, nil, expected })
	if _, err := service.Namespaces(ctx); !errors.Is(err, expected) {
		t.Fatal("cluster errors must propagate", err)
	}
}
