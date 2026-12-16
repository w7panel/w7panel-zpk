package logic

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"helm.sh/helm/v3/pkg/kube"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/cli-runtime/pkg/resource"
	"k8s.io/client-go/rest"
)

func TestWorkflowCollectsEachFinishedHookWithoutChangingItsOutcome(t *testing.T) {
	for _, scenario := range []struct {
		name       string
		condition  batchv1.JobConditionType
		collectErr error
	}{
		{name: "success", condition: batchv1.JobComplete},
		{name: "failure", condition: batchv1.JobFailed},
		{name: "archive failure preserves job success", condition: batchv1.JobComplete, collectErr: errors.New("database unavailable")},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			job := batchv1.Job{
				TypeMeta:   metav1.TypeMeta{APIVersion: "batch/v1", Kind: "Job"},
				ObjectMeta: metav1.ObjectMeta{Name: "wf-test-stage-1", Namespace: executionNamespace, ResourceVersion: "1"},
				Status:     batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: scenario.condition, Status: corev1.ConditionTrue, Reason: "test-result"}}},
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Query().Get("watch") == "true" {
					_ = json.NewEncoder(w).Encode(map[string]interface{}{"type": "ADDED", "object": job})
					if r.URL.Query().Get("sendInitialEvents") == "true" {
						bookmark := job.DeepCopy()
						bookmark.Annotations = map[string]string{"k8s.io/initial-events-end": "true"}
						_ = json.NewEncoder(w).Encode(map[string]interface{}{"type": "BOOKMARK", "object": bookmark})
					}
					return
				}
				_ = json.NewEncoder(w).Encode(batchv1.JobList{TypeMeta: metav1.TypeMeta{APIVersion: "batch/v1", Kind: "JobList"}, ListMeta: metav1.ListMeta{ResourceVersion: "1"}, Items: []batchv1.Job{job}})
			}))
			defer server.Close()
			restConfig := &rest.Config{
				Host: server.URL, APIPath: "/apis",
				ContentConfig: resource.UnstructuredPlusDefaultContentConfig(),
			}
			restConfig.GroupVersion = &batchv1.SchemeGroupVersion
			restClient, err := rest.RESTClientFor(restConfig)
			if err != nil {
				t.Fatal(err)
			}
			collections := 0
			client := &workflowKubeClient{
				Client: &kube.Client{Log: func(string, ...interface{}) {}},
				collectTaskResults: func() error {
					collections++
					return scenario.collectErr
				},
			}
			resources := kube.ResourceList{&resource.Info{
				Client: restClient, Namespace: executionNamespace, Name: job.Name, Object: &job,
				Mapping: &meta.RESTMapping{Resource: batchv1.SchemeGroupVersion.WithResource("jobs"), GroupVersionKind: batchv1.SchemeGroupVersion.WithKind("Job")},
			}}
			err = client.WatchUntilReady(resources, 5*time.Second)
			if collections != 1 {
				t.Fatalf("stage collected %d times", collections)
			}
			if scenario.condition == batchv1.JobFailed {
				if err == nil || !strings.Contains(err.Error(), "test-result") {
					t.Fatalf("job failure lost: %v", err)
				}
			} else if err != nil {
				t.Fatalf("successful job changed to failure: %v", err)
			}
		})
	}
}
