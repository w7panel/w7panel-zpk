package logic

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	corev1 "k8s.io/api/core/v1"
	"strings"
	"testing"

	"helm.sh/helm/v3/pkg/chartutil"
	"helm.sh/helm/v3/pkg/engine"
	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/yaml"
)

func TestDeployChartRendersShellImageAndCommand(t *testing.T) {
	config := Config{Tasks: []Task{{ID: "deploy", Name: "部署应用", Stage: 1, Action: ActionDeploy, DeployType: 1, TagName: "latest", Source: SourceOriginal, K8sNamespace: "default", K8sControllerType: "deployments", K8sAppName: "php-fpm", K8sContainerName: "php"}}}
	chart, err := (Helm{}).GenerateChart(config)
	if err != nil {
		t.Fatal(err)
	}
	values, err := chartutil.ToRenderValues(chart, map[string]interface{}{"selected": map[string]interface{}{"deploy": true}}, chartutil.ReleaseOptions{Name: "wf-test", Namespace: executionNamespace, IsInstall: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := engine.Render(chart, values)
	if err != nil {
		t.Fatal(err)
	}
	var job string
	for path, content := range rendered {
		if strings.HasSuffix(path, "/job.yaml") {
			job = content
		}
	}
	if !strings.Contains(job, `image: "registry.cdn.w7.cc/alpine/k8s:1.33.0"`) || !strings.Contains(job, `command: ["/bin/sh", "/config/deploy.sh"]`) {
		t.Fatal("deploy chart command/image mismatch", job)
	}
	var renderedJob batchv1.Job
	if err := yaml.Unmarshal([]byte(job), &renderedJob); err != nil {
		t.Fatal(err)
	}
	if renderedJob.Spec.TTLSecondsAfterFinished == nil || *renderedJob.Spec.TTLSecondsAfterFinished != 60 {
		t.Fatal("workflow Job retention must match ZPK's 60 seconds", job)
	}
}

func TestBuildChartUsesOrdinaryDockerAuthenticationWithoutPersistingCredentials(t *testing.T) {
	config := manualConfig()
	config.Repository = RepositoryConfig{Username: "workflow-admin", Password: "test-password"}
	chart, err := (Helm{}).GenerateChart(config)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range chart.Raw {
		if bytes.Contains(file.Data, []byte("test-password")) {
			t.Fatal("reusable Chart contains credentials")
		}
	}
	values, err := chartutil.ToRenderValues(chart, map[string]interface{}{
		"selected":         map[string]interface{}{"base": true},
		"registryUsername": "workflow-admin", "registryPassword": "test-password",
		"run": map[string]interface{}{"host": "registry.example.test"},
	}, chartutil.ReleaseOptions{Name: "wf-auth", Namespace: executionNamespace, IsInstall: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rendered, err := engine.Render(chart, values)
	if err != nil {
		t.Fatal(err)
	}
	for path, content := range rendered {
		if !strings.HasSuffix(path, "/secret.yaml") {
			continue
		}
		var secret corev1.Secret
		if err := yaml.Unmarshal([]byte(content), &secret); err != nil {
			t.Fatal(err)
		}
		var dockerConfig struct {
			Auths map[string]struct {
				Auth string `json:"auth"`
			} `json:"auths"`
		}
		if err := json.Unmarshal(secret.Data["config.json"], &dockerConfig); err != nil {
			t.Fatal(err)
		}
		auth, err := base64.StdEncoding.DecodeString(dockerConfig.Auths["registry.example.test"].Auth)
		if err != nil || string(auth) != "workflow-admin:test-password" {
			t.Fatal("ordinary Docker auth was not rendered")
		}
		return
	}
	t.Fatal("missing registry authentication Secret")
}
