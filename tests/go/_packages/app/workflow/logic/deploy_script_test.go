package logic

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"helm.sh/helm/v3/pkg/chartutil"
	"helm.sh/helm/v3/pkg/engine"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
)

func renderDeployScript(t *testing.T) string {
	t.Helper()
	config := Config{Tasks: []Task{{ID: "deploy", Name: "部署应用", Stage: 1, Action: ActionDeploy, DeployType: 1, TagName: "latest", Source: SourceOriginal, K8sNamespace: "default", K8sControllerType: "deployments", K8sAppName: "php-fpm", K8sContainerName: "php"}}}
	chart, err := (Helm{}).GenerateChart(config)
	if err != nil {
		t.Fatal(err)
	}
	values, err := chartutil.ToRenderValues(chart, map[string]interface{}{"selected": map[string]interface{}{"deploy": true}}, chartutil.ReleaseOptions{Name: "wf-test", Namespace: executionNamespace, IsInstall: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	resources, err := engine.Render(chart, values)
	if err != nil {
		t.Fatal(err)
	}
	for path, content := range resources {
		if !strings.HasSuffix(path, "/configmap.yaml") {
			continue
		}
		for _, document := range strings.Split(content, "\n---\n") {
			var configmap corev1.ConfigMap
			if err := yaml.Unmarshal([]byte(document), &configmap); err != nil {
				t.Fatal(err)
			}
			if script := configmap.Data["deploy.sh"]; script != "" {
				return script
			}
		}
	}
	t.Fatal("deployment script missing from rendered chart")
	return ""
}

func TestDeployScriptUsesExplicitClusterCredentials(t *testing.T) {
	for _, scenario := range []struct {
		name, source, host, expectedHost string
		remote                           bool
	}{
		{name: "current cluster original image", source: "original", host: "10.96.0.1", expectedHost: "10.96.0.1"},
		{name: "remote cluster build output", source: "task", host: "10.96.0.1", expectedHost: "10.96.0.1", remote: true},
		{name: "current cluster IPv6", source: "original", host: "fd00::1", expectedHost: "[fd00::1]"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			directory := t.TempDir()
			credentials := filepath.Join(directory, "serviceaccount")
			if err := os.Mkdir(credentials, 0700); err != nil {
				t.Fatal(err)
			}
			for name, content := range map[string]string{"token": "test-serviceaccount-token", "ca.crt": "test-ca"} {
				if err := os.WriteFile(filepath.Join(credentials, name), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			targetConfig := filepath.Join(directory, "target-config")
			if scenario.remote {
				if err := os.WriteFile(targetConfig, []byte("test-remote-kubeconfig"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			script := strings.ReplaceAll(renderDeployScript(t), "/var/run/secrets/kubernetes.io/serviceaccount", credentials)
			script = strings.ReplaceAll(script, "/target/config", targetConfig)
			scriptPath, callsPath := filepath.Join(directory, "deploy.sh"), filepath.Join(directory, "calls")
			if err := os.WriteFile(scriptPath, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			// Capture synthetic CLI arguments without contacting a real Kubernetes cluster.
			kubectl := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TEST_KUBECTL_CALLS\"\ncase \" $* \" in *' get configmap '*) printf '%s' 'registry.test/php@sha256:built';; esac\n"
			if err := os.WriteFile(filepath.Join(directory, "kubectl"), []byte(kubectl), 0700); err != nil {
				t.Fatal(err)
			}
			command := exec.Command("/bin/sh", scriptPath)
			command.Env = append(os.Environ(), "PATH="+directory+":"+os.Getenv("PATH"), "TEST_KUBECTL_CALLS="+callsPath, "KUBECONFIG=/does-not-exist/default-config", "KUBERNETES_MASTER=http://localhost:8080", "KUBERNETES_SERVICE_HOST="+scenario.host, "KUBERNETES_SERVICE_PORT_HTTPS=443", "ORIGINAL_IMAGE=registry.test/php@sha256:original", "SOURCE_TYPE="+scenario.source, "SOURCE_TASK=build", "RUN_NAMESPACE=default", "RESULTS_NAME=wf-test-results", "TARGET_NAMESPACE=production", "TARGET_KIND=deployments", "TARGET_NAME=php-fpm", "TARGET_CONTAINERS=php,worker")
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, output)
			}
			content, err := os.ReadFile(callsPath)
			if err != nil {
				t.Fatal(err)
			}
			calls := strings.Split(strings.TrimSpace(string(content)), "\n")
			expectedCalls := 1
			if scenario.source == "task" {
				expectedCalls = 2
			}
			if len(calls) != expectedCalls {
				t.Fatalf("unexpected kubectl calls: %s", content)
			}
			for index, call := range calls {
				if scenario.remote && index == len(calls)-1 {
					if !strings.Contains(call, "--kubeconfig="+targetConfig) || strings.Contains(call, "--token=") {
						t.Fatalf("remote deployment must use only its target kubeconfig: %s", call)
					}
				} else if !strings.Contains(call, "--server=https://"+scenario.expectedHost+":443") || !strings.Contains(call, "--kubeconfig=/dev/null") || !strings.Contains(call, "--token=test-serviceaccount-token") || !strings.Contains(call, "--certificate-authority="+credentials+"/ca.crt") {
					t.Fatalf("current cluster authentication missing: %s", call)
				}
			}
			lastCall := calls[len(calls)-1]
			expectedImage := "registry.test/php@sha256:original"
			if scenario.source == "task" {
				expectedImage = "registry.test/php@sha256:built"
			}
			if !strings.Contains(lastCall, "php="+expectedImage+" worker="+expectedImage) {
				t.Fatalf("wrong deployment image: %s", lastCall)
			}
		})
	}
}
