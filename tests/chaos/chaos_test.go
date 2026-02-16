package chaos_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/restatedev/sdk-go/encoding"
	"github.com/restatedev/sdk-go/ingress"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPodKillRecovery verifies that the cluster recovers after a single pod kill
// and can serve requests afterward.
func TestPodKillRecovery(t *testing.T) {
	cs := newK8sClient(t)
	client := newRestateClient()

	// Ensure cluster is healthy before starting.
	waitForAllPodsReady(t, cs, 60*time.Second)
	waitForRestateHealthy(t, 30*time.Second)

	// Baseline call — Greeter must work.
	greeter := ingress.Service[string, string](client, "Greeter", "Greet")
	resp := retryCall(t, 15*time.Second, "baseline Greeter", func() (string, error) {
		return greeter.Request(context.Background(), "chaos-baseline")
	})
	t.Logf("baseline greeting: %s", resp)

	// Kill restate-1.
	deletePod(t, cs, restateNamespace, "restate-1")

	// Wait for full recovery.
	waitForAllPodsReady(t, cs, 90*time.Second)
	waitForRestateHealthy(t, 60*time.Second)

	// Post-recovery call — must succeed.
	resp = retryCall(t, 30*time.Second, "post-kill Greeter", func() (string, error) {
		return greeter.Request(context.Background(), "chaos-recovered")
	})
	t.Logf("recovered greeting: %s", resp)
}

// TestStatefulSetRollingRestart verifies that Counter state survives a full
// rolling restart of all 3 pods.
func TestStatefulSetRollingRestart(t *testing.T) {
	cs := newK8sClient(t)
	client := newRestateClient()

	waitForAllPodsReady(t, cs, 60*time.Second)
	waitForRestateHealthy(t, 30*time.Second)

	key := uniqueKey("counter")
	t.Logf("using counter key: %s", key)

	// Set counter to 42.
	counterAdd := ingress.Object[int64, int64](client, "Counter", key, "Add")
	val := retryCall(t, 15*time.Second, "set counter", func() (int64, error) {
		return counterAdd.Request(context.Background(), int64(42))
	})
	require.Equal(t, int64(42), val)
	t.Log("counter set to 42")

	// Rolling restart: 2 → 1 → 0.
	t.Log("starting rolling restart")
	rolloutRestartStatefulSet(t, cs)
	t.Log("rolling restart complete")

	// Read counter — must still be 42.
	counterGet := ingress.Object[encoding.Void, int64](client, "Counter", key, "Get")
	got := retryCall(t, 30*time.Second, "read counter after restart", func() (int64, error) {
		return counterGet.Request(context.Background(), encoding.Void{})
	})
	require.Equal(t, int64(42), got, "counter value must survive rolling restart")
	t.Logf("counter after restart: %d", got)
}

// TestCounterConsistencyUnderChaos increments a counter 10 times, kills a pod
// mid-way, and verifies the final value matches the number of acknowledged increments.
func TestCounterConsistencyUnderChaos(t *testing.T) {
	cs := newK8sClient(t)
	client := newRestateClient()

	waitForAllPodsReady(t, cs, 60*time.Second)
	waitForRestateHealthy(t, 30*time.Second)

	key := uniqueKey("chaos-ctr")
	t.Logf("using counter key: %s", key)

	counterAdd := ingress.Object[int64, int64](client, "Counter", key, "Add")
	ctx := context.Background()

	var acknowledged int64
	for i := 1; i <= 10; i++ {
		if i == 6 {
			t.Log("killing restate-2 after increment #5")
			deletePod(t, cs, restateNamespace, "restate-2")
			// Brief pause to let the failure propagate.
			time.Sleep(time.Second)
		}

		_, err := counterAdd.Request(ctx, int64(1))
		if err != nil {
			t.Logf("increment #%d failed (expected during chaos): %v", i, err)
			continue
		}
		acknowledged++
		t.Logf("increment #%d acknowledged (total acked: %d)", i, acknowledged)
	}

	t.Logf("acknowledged %d/10 increments", acknowledged)

	// Wait for recovery.
	waitForAllPodsReady(t, cs, 90*time.Second)
	waitForRestateHealthy(t, 60*time.Second)

	// Read the counter value.
	counterGet := ingress.Object[encoding.Void, int64](client, "Counter", key, "Get")
	got := retryCall(t, 30*time.Second, "read counter after chaos", func() (int64, error) {
		return counterGet.Request(ctx, encoding.Void{})
	})

	require.Equal(t, acknowledged, got,
		"counter value (%d) must equal acknowledged increments (%d)", got, acknowledged)
	t.Logf("counter value %d matches %d acknowledged increments", got, acknowledged)
}

// TestWorkflowResilience starts a DataProcessing workflow, kills a pod mid-flight,
// and verifies the workflow completes (either the original invocation or an idempotent retry).
func TestWorkflowResilience(t *testing.T) {
	cs := newK8sClient(t)
	client := newRestateClient()

	waitForAllPodsReady(t, cs, 60*time.Second)
	waitForRestateHealthy(t, 30*time.Second)

	jobID := uniqueKey("chaos-wf")
	t.Logf("using workflow job ID: %s", jobID)

	input := map[string]string{
		"source": "chaos-test",
		"format": "json",
		"action": "aggregate",
	}

	workflow := ingress.Workflow[map[string]string, string](client, "DataProcessing", jobID, "Run")

	type workflowResult struct {
		result string
		err    error
	}
	ch := make(chan workflowResult, 1)

	// Start workflow in a goroutine.
	go func() {
		res, err := workflow.Request(context.Background(), input)
		ch <- workflowResult{res, err}
	}()

	// Kill restate-0 after 500ms.
	time.Sleep(500 * time.Millisecond)
	t.Log("killing restate-0 during workflow execution")
	deletePod(t, cs, restateNamespace, "restate-0")

	// Wait for the first attempt to finish (may fail).
	var firstResult workflowResult
	select {
	case firstResult = <-ch:
	case <-time.After(30 * time.Second):
		firstResult = workflowResult{err: context.DeadlineExceeded}
	}

	if firstResult.err == nil {
		t.Logf("workflow completed on first attempt: %s", firstResult.result)
		return
	}
	t.Logf("first attempt failed (expected): %v", firstResult.err)

	// Wait for cluster recovery.
	waitForAllPodsReady(t, cs, 90*time.Second)
	waitForRestateHealthy(t, 60*time.Second)

	// Idempotent retry with the same job ID.
	result := retryCall(t, 60*time.Second, "workflow retry", func() (string, error) {
		return workflow.Request(context.Background(), input)
	})
	t.Logf("workflow completed after retry: %s", result)
}

// TestConcurrentRequestsDuringFailure fires concurrent requests while killing a pod,
// and verifies graceful degradation (>=50% success during chaos, 100% after recovery).
func TestConcurrentRequestsDuringFailure(t *testing.T) {
	cs := newK8sClient(t)
	client := newRestateClient()

	waitForAllPodsReady(t, cs, 60*time.Second)
	waitForRestateHealthy(t, 30*time.Second)

	greeter := ingress.Service[string, string](client, "Greeter", "Greet")

	var (
		totalSent  atomic.Int64
		totalOK    atomic.Int64
		wg         sync.WaitGroup
		sem        = make(chan struct{}, 5) // concurrency limit
	)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Schedule pod kill after 1 second.
	go func() {
		time.Sleep(time.Second)
		t.Log("killing restate-1 during concurrent requests")
		deletePod(t, cs, restateNamespace, "restate-1")
	}()

	// Fire 20 requests spread over ~3 seconds.
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			// Stagger requests over 3 seconds.
			time.Sleep(time.Duration(n) * 150 * time.Millisecond)

			totalSent.Add(1)
			_, err := greeter.Request(ctx, "concurrent-chaos")
			if err == nil {
				totalOK.Add(1)
			}
		}(i)
	}

	wg.Wait()

	sent := totalSent.Load()
	ok := totalOK.Load()
	t.Logf("during chaos: %d/%d requests succeeded", ok, sent)
	assert.GreaterOrEqual(t, ok, sent/2,
		"at least 50%% of requests should succeed during chaos (got %d/%d)", ok, sent)

	// Wait for recovery.
	waitForAllPodsReady(t, cs, 90*time.Second)
	waitForRestateHealthy(t, 60*time.Second)

	// Post-recovery: all requests must succeed.
	for i := 0; i < 5; i++ {
		resp := retryCall(t, 15*time.Second, "post-recovery Greeter", func() (string, error) {
			return greeter.Request(context.Background(), "post-chaos")
		})
		assert.NotEmpty(t, resp)
	}
	t.Log("post-recovery: all 5 requests succeeded")
}
