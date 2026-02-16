package chaos_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/restatedev/sdk-go/ingress"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

const (
	restateNamespace = "restate"
	restateLabel     = "app=restate"
	kubeconfigName   = "kubeconfig-restate-dev.yaml"
	ingressURL       = "http://localhost:8080"
	adminURL         = "http://localhost:9070"
)

// findRepoRoot walks up from the current working directory to find the repo root
// (identified by the presence of the kubeconfig file).
func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)

	for {
		if _, err := os.Stat(filepath.Join(dir, kubeconfigName)); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatalf("could not find %s in any parent directory", kubeconfigName)
		}
		dir = parent
	}
}

// newK8sClient builds a Kubernetes clientset from the repo-local kubeconfig.
func newK8sClient(t *testing.T) *kubernetes.Clientset {
	t.Helper()
	root := findRepoRoot(t)
	kubeconfig := filepath.Join(root, kubeconfigName)

	config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	require.NoError(t, err, "failed to build k8s config from %s", kubeconfig)

	cs, err := kubernetes.NewForConfig(config)
	require.NoError(t, err, "failed to create k8s clientset")
	return cs
}

// newRestateClient returns a Restate ingress client pointing at localhost:8080.
func newRestateClient() *ingress.Client {
	return ingress.NewClient(ingressURL)
}

// deletePod force-deletes a pod (GracePeriodSeconds=0) to simulate a hard crash.
func deletePod(t *testing.T, cs *kubernetes.Clientset, ns, name string) {
	t.Helper()
	t.Logf("force-deleting pod %s/%s", ns, name)
	zero := int64(0)
	err := cs.CoreV1().Pods(ns).Delete(context.Background(), name, corev1.DeleteOptions{
		GracePeriodSeconds: &zero,
	})
	require.NoError(t, err, "failed to delete pod %s/%s", ns, name)
}

// waitForAllPodsReady polls until all restate pods are Running and Ready.
func waitForAllPodsReady(t *testing.T, cs *kubernetes.Clientset, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		pods, err := cs.CoreV1().Pods(restateNamespace).List(context.Background(), corev1.ListOptions{
			LabelSelector: restateLabel,
		})
		if err == nil && len(pods.Items) == 3 {
			ready := 0
			for _, pod := range pods.Items {
				if pod.Status.Phase == "Running" {
					for _, c := range pod.Status.Conditions {
						if c.Type == "Ready" && c.Status == "True" {
							ready++
						}
					}
				}
			}
			if ready == 3 {
				t.Log("all 3 restate pods are ready")
				return
			}
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatal("timed out waiting for all restate pods to become ready")
}

// waitForRestateHealthy polls the admin /health endpoint until it returns 200.
func waitForRestateHealthy(t *testing.T, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 2 * time.Second}
	for time.Now().Before(deadline) {
		resp, err := client.Get(adminURL + "/health")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				t.Log("restate admin health check passed")
				return
			}
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatal("timed out waiting for restate to become healthy")
}

// rolloutRestartStatefulSet deletes pods 2→1→0, waiting for recovery after each.
func rolloutRestartStatefulSet(t *testing.T, cs *kubernetes.Clientset) {
	t.Helper()
	for i := 2; i >= 0; i-- {
		podName := fmt.Sprintf("restate-%d", i)
		deletePod(t, cs, restateNamespace, podName)
		t.Logf("waiting for pod %s to recover...", podName)
		waitForAllPodsReady(t, cs, 90*time.Second)
		waitForRestateHealthy(t, 60*time.Second)
	}
}

// uniqueKey generates a test-isolated key with the given prefix.
func uniqueKey(prefix string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s-%s", prefix, hex.EncodeToString(b))
}

// retryCall retries fn until it succeeds or the timeout expires.
func retryCall[T any](t *testing.T, timeout time.Duration, desc string, fn func() (T, error)) T {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		val, err := fn()
		if err == nil {
			return val
		}
		lastErr = err
		time.Sleep(time.Second)
	}
	t.Fatalf("retryCall(%s) timed out after %s: %v", desc, timeout, lastErr)
	var zero T
	return zero // unreachable
}

// sortedPodNames returns the sorted names of pods matching the restate label.
func sortedPodNames(t *testing.T, cs *kubernetes.Clientset) []string {
	t.Helper()
	pods, err := cs.CoreV1().Pods(restateNamespace).List(context.Background(), corev1.ListOptions{
		LabelSelector: restateLabel,
	})
	require.NoError(t, err)
	var names []string
	for _, p := range pods.Items {
		names = append(names, p.Name)
	}
	sort.Strings(names)
	return names
}
