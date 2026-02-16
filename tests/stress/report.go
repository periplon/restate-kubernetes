package main

import (
	"fmt"
	"os"

	"github.com/go-echarts/go-echarts/v2/charts"
	"github.com/go-echarts/go-echarts/v2/components"
	"github.com/go-echarts/go-echarts/v2/opts"
)

func generateReport(report StressReport, outputPath string) error {
	page := components.NewPage()
	page.PageTitle = "Restate Stress Test Report"

	page.AddCharts(
		throughputChart(report),
		latencyChart(report, "Greeter"),
		latencyChart(report, "Counter"),
		latencyChart(report, "DataProcessing"),
		errorRateChart(report),
		peakComparisonChart(report),
	)

	f, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("create output file: %w", err)
	}
	defer f.Close()

	return page.Render(f)
}

// phasesForService filters phases by service name.
func phasesForService(report StressReport, service string) []PhaseResult {
	var out []PhaseResult
	for _, p := range report.Phases {
		if p.Service == service {
			out = append(out, p)
		}
	}
	return out
}

// xAxisLabels returns concurrency level labels for X axis.
func xAxisLabels(phases []PhaseResult) []string {
	labels := make([]string, len(phases))
	for i, p := range phases {
		labels[i] = fmt.Sprintf("%d", p.Concurrency)
	}
	return labels
}

// allServiceNames returns unique service names in order.
func allServiceNames(report StressReport) []string {
	seen := map[string]bool{}
	var names []string
	for _, p := range report.Phases {
		if !seen[p.Service] {
			seen[p.Service] = true
			names = append(names, p.Service)
		}
	}
	return names
}

func throughputChart(report StressReport) *charts.Line {
	line := charts.NewLine()
	line.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{Title: "Throughput vs Concurrency", Subtitle: "req/s per service"}),
		charts.WithTooltipOpts(opts.Tooltip{Show: opts.Bool(true), Trigger: "axis"}),
		charts.WithLegendOpts(opts.Legend{Show: opts.Bool(true)}),
		charts.WithXAxisOpts(opts.XAxis{Name: "Workers"}),
		charts.WithYAxisOpts(opts.YAxis{Name: "req/s"}),
		charts.WithInitializationOpts(opts.Initialization{Width: "900px", Height: "400px"}),
	)

	svcNames := allServiceNames(report)
	if len(svcNames) > 0 {
		line.SetXAxis(xAxisLabels(phasesForService(report, svcNames[0])))
	}

	for _, svcName := range svcNames {
		phases := phasesForService(report, svcName)
		data := make([]opts.LineData, len(phases))
		for i, p := range phases {
			data[i] = opts.LineData{Value: fmt.Sprintf("%.1f", p.Throughput)}
		}
		line.AddSeries(svcName, data)
	}

	return line
}

func latencyChart(report StressReport, service string) *charts.Line {
	phases := phasesForService(report, service)
	if len(phases) == 0 {
		return charts.NewLine()
	}

	line := charts.NewLine()
	line.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{Title: fmt.Sprintf("Latency — %s", service), Subtitle: "milliseconds"}),
		charts.WithTooltipOpts(opts.Tooltip{Show: opts.Bool(true), Trigger: "axis"}),
		charts.WithLegendOpts(opts.Legend{Show: opts.Bool(true)}),
		charts.WithXAxisOpts(opts.XAxis{Name: "Workers"}),
		charts.WithYAxisOpts(opts.YAxis{Name: "ms"}),
		charts.WithInitializationOpts(opts.Initialization{Width: "900px", Height: "400px"}),
	)

	line.SetXAxis(xAxisLabels(phases))

	p50Data := make([]opts.LineData, len(phases))
	p95Data := make([]opts.LineData, len(phases))
	p99Data := make([]opts.LineData, len(phases))
	for i, p := range phases {
		p50Data[i] = opts.LineData{Value: p.P50.Milliseconds()}
		p95Data[i] = opts.LineData{Value: p.P95.Milliseconds()}
		p99Data[i] = opts.LineData{Value: p.P99.Milliseconds()}
	}

	line.AddSeries("p50", p50Data)
	line.AddSeries("p95", p95Data)
	line.AddSeries("p99", p99Data)

	return line
}

func errorRateChart(report StressReport) *charts.Bar {
	bar := charts.NewBar()
	bar.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{Title: "Error Rate vs Concurrency", Subtitle: "% of requests that failed"}),
		charts.WithTooltipOpts(opts.Tooltip{Show: opts.Bool(true), Trigger: "axis"}),
		charts.WithLegendOpts(opts.Legend{Show: opts.Bool(true)}),
		charts.WithXAxisOpts(opts.XAxis{Name: "Workers"}),
		charts.WithYAxisOpts(opts.YAxis{Name: "Error %"}),
		charts.WithInitializationOpts(opts.Initialization{Width: "900px", Height: "400px"}),
	)

	// Use the concurrency levels from the first service as X axis
	svcNames := allServiceNames(report)
	if len(svcNames) == 0 {
		return bar
	}
	firstPhases := phasesForService(report, svcNames[0])
	bar.SetXAxis(xAxisLabels(firstPhases))

	for _, svcName := range svcNames {
		phases := phasesForService(report, svcName)
		data := make([]opts.BarData, len(phases))
		for i, p := range phases {
			errPct := float64(0)
			if p.TotalReqs > 0 {
				errPct = float64(p.ErrorCount) / float64(p.TotalReqs) * 100
			}
			data[i] = opts.BarData{Value: fmt.Sprintf("%.2f", errPct)}
		}
		bar.AddSeries(svcName, data)
	}

	return bar
}

func peakComparisonChart(report StressReport) *charts.Bar {
	bar := charts.NewBar()
	bar.SetGlobalOptions(
		charts.WithTitleOpts(opts.Title{Title: "Service Comparison at Peak Concurrency", Subtitle: "throughput and latency at max workers"}),
		charts.WithTooltipOpts(opts.Tooltip{Show: opts.Bool(true), Trigger: "axis"}),
		charts.WithLegendOpts(opts.Legend{Show: opts.Bool(true)}),
		charts.WithInitializationOpts(opts.Initialization{Width: "900px", Height: "400px"}),
	)

	svcNames := allServiceNames(report)

	// Find the peak (highest concurrency) phase for each service
	type peak struct {
		throughput float64
		p50ms      int64
		p99ms      int64
	}
	peaks := make(map[string]peak)
	for _, svcName := range svcNames {
		phases := phasesForService(report, svcName)
		if len(phases) == 0 {
			continue
		}
		last := phases[len(phases)-1]
		peaks[svcName] = peak{
			throughput: last.Throughput,
			p50ms:      last.P50.Milliseconds(),
			p99ms:      last.P99.Milliseconds(),
		}
	}

	bar.SetXAxis(svcNames)

	throughputData := make([]opts.BarData, len(svcNames))
	p50Data := make([]opts.BarData, len(svcNames))
	p99Data := make([]opts.BarData, len(svcNames))
	for i, name := range svcNames {
		p := peaks[name]
		throughputData[i] = opts.BarData{Value: fmt.Sprintf("%.1f", p.throughput)}
		p50Data[i] = opts.BarData{Value: p.p50ms}
		p99Data[i] = opts.BarData{Value: p.p99ms}
	}

	bar.AddSeries("Throughput (req/s)", throughputData)
	bar.AddSeries("p50 (ms)", p50Data)
	bar.AddSeries("p99 (ms)", p99Data)

	return bar
}
