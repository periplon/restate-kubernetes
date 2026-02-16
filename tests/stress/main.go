package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"
	"github.com/restatedev/sdk-go/encoding"
	"github.com/restatedev/sdk-go/ingress"
)

// Config holds CLI configuration.
type Config struct {
	IngressURL    string
	PhaseDuration time.Duration
	MaxWorkers    int
	OutputPath    string
}

// PhaseResult captures metrics for one (service, concurrency) phase.
type PhaseResult struct {
	Service     string
	Concurrency int
	TotalReqs   int64
	ErrorCount  int64
	Throughput  float64
	Duration    time.Duration
	P50         time.Duration
	P95         time.Duration
	P99         time.Duration
}

// StressReport is the full test report.
type StressReport struct {
	StartTime time.Time
	EndTime   time.Time
	Config    Config
	Phases    []PhaseResult
}

// SafeHistogram wraps hdrhistogram with a mutex for concurrent access.
type SafeHistogram struct {
	mu   sync.Mutex
	hist *hdrhistogram.Histogram
}

func NewSafeHistogram() *SafeHistogram {
	return &SafeHistogram{
		hist: hdrhistogram.New(1, 60_000_000, 3), // 1µs to 60s, 3 significant digits
	}
}

func (h *SafeHistogram) RecordValue(v int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	_ = h.hist.RecordValue(v)
}

func (h *SafeHistogram) Percentile(p float64) int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hist.ValueAtQuantile(p)
}

// serviceFunc is a function that makes one request and returns an error if it fails.
type serviceFunc func(ctx context.Context, client *ingress.Client, workerID int, seq int64) error

func greeterCall(ctx context.Context, client *ingress.Client, _ int, _ int64) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	svc := ingress.Service[string, string](client, "Greeter", "Greet")
	_, err := svc.Request(ctx, "stress-test")
	return err
}

func counterCall(ctx context.Context, client *ingress.Client, workerID int, seq int64) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	key := fmt.Sprintf("stress-%d-%d", workerID, seq%100)
	svc := ingress.Object[int64, int64](client, "Counter", key, "Add")
	_, err := svc.Request(ctx, int64(1))
	return err
}

func dataProcessingCall(ctx context.Context, client *ingress.Client, workerID int, seq int64) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	jobID := fmt.Sprintf("stress-%d-%d-%d", workerID, seq, time.Now().UnixNano())
	svc := ingress.Workflow[map[string]string, string](client, "DataProcessing", jobID, "Run")
	_, err := svc.Request(ctx, map[string]string{
		"source": "sensor-data",
		"format": "json",
		"action": "aggregate",
	})
	return err
}

var services = []struct {
	name string
	fn   serviceFunc
}{
	{"Greeter", greeterCall},
	{"Counter", counterCall},
	{"DataProcessing", dataProcessingCall},
}

func runPhase(ctx context.Context, client *ingress.Client, svcName string, fn serviceFunc, concurrency int, duration time.Duration) PhaseResult {
	hist := NewSafeHistogram()
	var totalReqs, errorCount atomic.Int64

	phaseCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()

	var wg sync.WaitGroup
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			var seq int64
			for {
				select {
				case <-phaseCtx.Done():
					return
				default:
				}
				start := time.Now()
				err := fn(phaseCtx, client, workerID, seq)
				elapsed := time.Since(start)
				seq++

				// Don't count requests cancelled by phase timeout
				if phaseCtx.Err() != nil {
					return
				}

				totalReqs.Add(1)
				hist.RecordValue(elapsed.Microseconds())
				if err != nil {
					errorCount.Add(1)
				}
			}
		}(w)
	}
	wg.Wait()

	total := totalReqs.Load()
	errors := errorCount.Load()
	throughput := float64(total) / duration.Seconds()

	result := PhaseResult{
		Service:     svcName,
		Concurrency: concurrency,
		TotalReqs:   total,
		ErrorCount:  errors,
		Throughput:  throughput,
		Duration:    duration,
		P50:         time.Duration(hist.Percentile(50)) * time.Microsecond,
		P95:         time.Duration(hist.Percentile(95)) * time.Microsecond,
		P99:         time.Duration(hist.Percentile(99)) * time.Microsecond,
	}

	errPct := float64(0)
	if total > 0 {
		errPct = float64(errors) / float64(total) * 100
	}
	fmt.Printf("[%-16s] %2d workers | %s | %5d reqs | %7.1f req/s | p50=%s p99=%s | %d errors (%.1f%%)\n",
		svcName, concurrency, duration, total, throughput,
		result.P50.Truncate(time.Millisecond), result.P99.Truncate(time.Millisecond),
		errors, errPct)

	return result
}

// concurrencyLevels returns [1, 2, 4, 8, ..., maxWorkers].
func concurrencyLevels(maxWorkers int) []int {
	var levels []int
	for n := 1; n <= maxWorkers; n *= 2 {
		levels = append(levels, n)
	}
	if len(levels) == 0 || levels[len(levels)-1] != maxWorkers {
		levels = append(levels, maxWorkers)
	}
	return levels
}

func main() {
	cfg := Config{}
	flag.StringVar(&cfg.IngressURL, "url", "http://localhost:8080", "Restate ingress URL")
	flag.DurationVar(&cfg.PhaseDuration, "duration", 10*time.Second, "Duration per phase")
	flag.IntVar(&cfg.MaxWorkers, "max-workers", 32, "Maximum concurrency level")
	flag.StringVar(&cfg.OutputPath, "output", "report.html", "Output HTML report path")
	flag.Parse()

	client := ingress.NewClient(cfg.IngressURL)
	levels := concurrencyLevels(cfg.MaxWorkers)

	totalPhases := len(services) * len(levels)
	estTime := time.Duration(totalPhases) * cfg.PhaseDuration

	fmt.Printf("Stress Test — %d services x %d levels = %d phases (~%s)\n",
		len(services), len(levels), totalPhases, estTime.Truncate(time.Second))
	fmt.Printf("Target: %s | Duration/phase: %s | Max workers: %d\n\n",
		cfg.IngressURL, cfg.PhaseDuration, cfg.MaxWorkers)

	// Handle Ctrl+C: cancel context, generate partial report
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt)
	go func() {
		<-sigCh
		fmt.Println("\nInterrupted — generating partial report...")
		cancel()
	}()

	report := StressReport{
		StartTime: time.Now(),
		Config:    cfg,
	}

	// Warm up with a single request per service
	fmt.Println("Warming up...")
	warmupCtx, warmupCancel := context.WithTimeout(ctx, 30*time.Second)
	for _, svc := range services {
		if err := svc.fn(warmupCtx, client, 0, 0); err != nil {
			log.Printf("WARNING: warmup %s failed: %v", svc.name, err)
		}
	}
	warmupCancel()
	fmt.Println()

outer:
	for _, svc := range services {
		for _, level := range levels {
			select {
			case <-ctx.Done():
				break outer
			default:
			}
			result := runPhase(ctx, client, svc.name, svc.fn, level, cfg.PhaseDuration)
			report.Phases = append(report.Phases, result)
		}
		fmt.Println()
	}

	report.EndTime = time.Now()

	if len(report.Phases) == 0 {
		fmt.Println("No phases completed — skipping report generation.")
		return
	}

	// Generate HTML report
	if err := generateReport(report, cfg.OutputPath); err != nil {
		log.Fatalf("Failed to generate report: %v", err)
	}
	fmt.Printf("Report written to %s\n", cfg.OutputPath)

	// Auto-open on macOS
	if runtime.GOOS == "darwin" {
		_ = exec.Command("open", cfg.OutputPath).Start()
	}

	// Reset Counter keys used during stress test
	fmt.Println("Cleaning up counter keys...")
	cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cleanupCancel()
	for w := 0; w < cfg.MaxWorkers; w++ {
		for i := 0; i < 100; i++ {
			key := fmt.Sprintf("stress-%d-%d", w, i)
			svc := ingress.Object[encoding.Void, encoding.Void](client, "Counter", key, "Reset")
			_, _ = svc.Request(cleanupCtx, encoding.Void{})
		}
	}
}
