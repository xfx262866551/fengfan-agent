package observability

import (
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"os"
	"runtime"
	rtmetrics "runtime/metrics"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

// DefaultCollector is the process-wide Prometheus metrics collector (Task 216 / A122).
var DefaultCollector = NewCollector()

var histBuckets = []float64{0.01, 0.05, 0.1, 0.25, 0.5, 1.0, 2.5, 5.0, 15.0, 60.0}

type routeHist struct {
	buckets [10]uint64
	count   uint64
	sumNs   uint64
}

// Collector tracks low-cardinality HTTP, SSE, LLM, and workflow metrics and renders
// standard Prometheus 0.0.4 text exposition format with zero extra external dependencies.
type Collector struct {
	startedAt time.Time

	mu           sync.RWMutex
	httpTotal    map[string]uint64     // key: method|route|statusClass
	httpDuration map[string]*routeHist // key: method|route

	httpInflight      atomic.Int64
	sseActiveStreams  atomic.Int64
	llmCallsTotal     atomic.Uint64
	llmErrorsTotal    atomic.Uint64
	llmInputTokens    atomic.Uint64
	llmOutputTokens   atomic.Uint64
	workflowRunsTotal atomic.Uint64
}

func NewCollector() *Collector {
	return &Collector{
		startedAt:    time.Now(),
		httpTotal:    make(map[string]uint64),
		httpDuration: make(map[string]*routeHist),
	}
}

func (c *Collector) IncSSEStream()    { c.sseActiveStreams.Add(1) }
func (c *Collector) DecSSEStream()    { c.sseActiveStreams.Add(-1) }
func (c *Collector) IncWorkflowRuns() { c.workflowRunsTotal.Add(1) }
func (c *Collector) RecordLLMCall(inTokens, outTokens int64, isErr bool) {
	c.llmCallsTotal.Add(1)
	if isErr {
		c.llmErrorsTotal.Add(1)
	}
	if inTokens > 0 {
		c.llmInputTokens.Add(uint64(inTokens))
	}
	if outTokens > 0 {
		c.llmOutputTokens.Add(uint64(outTokens))
	}
}

const sseTrackedContextKey = "_fengfan_sse_tracked"

// TrackSSEStream increments sseActiveStreams at most once per *gin.Context and returns an idempotent release closure.
func (c *Collector) TrackSSEStream(ctx *gin.Context) func() {
	if c == nil || ctx == nil {
		return func() {}
	}
	if _, already := ctx.Get(sseTrackedContextKey); already {
		return func() {}
	}
	ctx.Set(sseTrackedContextKey, true)
	c.sseActiveStreams.Add(1)
	var once sync.Once
	return func() {
		once.Do(func() {
			c.sseActiveStreams.Add(-1)
		})
	}
}

// Middleware records HTTP request counts, latency histograms, and active SSE stream gauges.
// Uses Gin's route template (`c.FullPath()`) so path IDs never cause label cardinality explosion.
func (c *Collector) Middleware() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if ctx.Request.URL.Path == "/metrics" {
			ctx.Next()
			return
		}
		start := time.Now()
		c.httpInflight.Add(1)
		var releaseSSE func()
		if strings.Contains(ctx.GetHeader("Accept"), "text/event-stream") {
			releaseSSE = c.TrackSSEStream(ctx)
		}
		defer func() {
			c.httpInflight.Add(-1)
			if releaseSSE != nil {
				releaseSSE()
			}
		}()

		ctx.Next()

		route := ctx.FullPath()
		if route == "" {
			route = "unmatched"
		}
		method := normalizeHTTPMethod(ctx.Request.Method)
		status := ctx.Writer.Status()
		statusClass := fmt.Sprintf("%dxx", status/100)
		dur := time.Since(start)
		durSec := dur.Seconds()

		totalKey := method + "|" + route + "|" + statusClass
		durKey := method + "|" + route

		c.mu.Lock()
		c.httpTotal[totalKey]++
		h := c.httpDuration[durKey]
		if h == nil {
			h = &routeHist{}
			c.httpDuration[durKey] = h
		}
		h.count++
		h.sumNs += uint64(dur.Nanoseconds())
		for i, bound := range histBuckets {
			if durSec <= bound {
				h.buckets[i]++
			}
		}
		c.mu.Unlock()
	}
}

// Handler serves `GET /metrics` protected by METRICS_BEARER_TOKEN or RFC1918/Loopback source IP guard.
func (c *Collector) Handler() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if strings.EqualFold(strings.TrimSpace(os.Getenv("METRICS_ENABLED")), "false") {
			ctx.Status(http.StatusNotFound)
			return
		}
		if !isMetricsRequestAuthorized(ctx) {
			ctx.AbortWithStatusJSON(http.StatusForbidden, gin.H{
				"success": false,
				"error":   "metrics endpoint requires internal network origin or METRICS_BEARER_TOKEN",
			})
			return
		}
		ctx.Header("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		ctx.String(http.StatusOK, c.RenderPrometheus())
	}
}

func isMetricsRequestAuthorized(ctx *gin.Context) bool {
	expectedToken := strings.TrimSpace(os.Getenv("METRICS_BEARER_TOKEN"))
	if expectedToken != "" {
		auth := strings.TrimSpace(ctx.GetHeader("Authorization"))
		const prefix = "Bearer "
		if !strings.HasPrefix(auth, prefix) {
			return false
		}
		got := strings.TrimSpace(strings.TrimPrefix(auth, prefix))
		return subtle.ConstantTimeCompare([]byte(got), []byte(expectedToken)) == 1
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("METRICS_PUBLIC")), "true") {
		return true
	}
	remoteHost, _, err := net.SplitHostPort(ctx.Request.RemoteAddr)
	if err != nil {
		remoteHost = ctx.Request.RemoteAddr
	}
	if !isPrivateOrLoopbackIP(remoteHost) {
		return false
	}
	// Also reject proxied public traffic when X-Real-IP or X-Forwarded-For carries any non-private client IP.
	if xri := strings.TrimSpace(ctx.GetHeader("X-Real-IP")); xri != "" {
		if !isPrivateOrLoopbackIP(xri) {
			return false
		}
	}
	if xff := strings.TrimSpace(ctx.GetHeader("X-Forwarded-For")); xff != "" {
		for _, part := range strings.Split(xff, ",") {
			if candidate := strings.TrimSpace(part); candidate != "" && !isPrivateOrLoopbackIP(candidate) {
				return false
			}
		}
		if !isPrivateOrLoopbackIP(ctx.ClientIP()) {
			return false
		}
	}
	return true
}

func isPrivateOrLoopbackIP(host string) bool {
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func readHeapObjectsBytesLockFree() uint64 {
	samples := []rtmetrics.Sample{
		{Name: "/memory/classes/heap/objects:bytes"},
	}
	rtmetrics.Read(samples)
	if samples[0].Value.Kind() == rtmetrics.KindUint64 {
		return samples[0].Value.Uint64()
	}
	return 0
}

func (c *Collector) RenderPrometheus() string {
	var sb strings.Builder
	sb.Grow(4096)

	allocBytes := readHeapObjectsBytesLockFree()

	sb.WriteString("# HELP fengfan_process_uptime_seconds Seconds since server process start.\n")
	sb.WriteString("# TYPE fengfan_process_uptime_seconds gauge\n")
	fmt.Fprintf(&sb, "fengfan_process_uptime_seconds %.3f\n", time.Since(c.startedAt).Seconds())

	sb.WriteString("# HELP fengfan_go_goroutines Number of active Go goroutines.\n")
	sb.WriteString("# TYPE fengfan_go_goroutines gauge\n")
	fmt.Fprintf(&sb, "fengfan_go_goroutines %d\n", runtime.NumGoroutine())

	sb.WriteString("# HELP fengfan_go_memstats_alloc_bytes Bytes of allocated heap objects.\n")
	sb.WriteString("# TYPE fengfan_go_memstats_alloc_bytes gauge\n")
	fmt.Fprintf(&sb, "fengfan_go_memstats_alloc_bytes %d\n", allocBytes)

	sb.WriteString("# HELP fengfan_http_inflight_requests Current number of in-flight HTTP requests.\n")
	sb.WriteString("# TYPE fengfan_http_inflight_requests gauge\n")
	fmt.Fprintf(&sb, "fengfan_http_inflight_requests %d\n", c.httpInflight.Load())

	sb.WriteString("# HELP fengfan_sse_active_streams Current number of active SSE event streams.\n")
	sb.WriteString("# TYPE fengfan_sse_active_streams gauge\n")
	fmt.Fprintf(&sb, "fengfan_sse_active_streams %d\n", c.sseActiveStreams.Load())

	sb.WriteString("# HELP fengfan_llm_calls_total Total LLM invocations.\n")
	sb.WriteString("# TYPE fengfan_llm_calls_total counter\n")
	fmt.Fprintf(&sb, "fengfan_llm_calls_total %d\n", c.llmCallsTotal.Load())

	sb.WriteString("# HELP fengfan_llm_errors_total Total failed LLM invocations.\n")
	sb.WriteString("# TYPE fengfan_llm_errors_total counter\n")
	fmt.Fprintf(&sb, "fengfan_llm_errors_total %d\n", c.llmErrorsTotal.Load())

	sb.WriteString("# HELP fengfan_llm_tokens_total Total LLM tokens processed by direction.\n")
	sb.WriteString("# TYPE fengfan_llm_tokens_total counter\n")
	fmt.Fprintf(&sb, "fengfan_llm_tokens_total{direction=\"input\"} %d\n", c.llmInputTokens.Load())
	fmt.Fprintf(&sb, "fengfan_llm_tokens_total{direction=\"output\"} %d\n", c.llmOutputTokens.Load())

	sb.WriteString("# HELP fengfan_workflow_runs_total Total S1 workflow runs started.\n")
	sb.WriteString("# TYPE fengfan_workflow_runs_total counter\n")
	fmt.Fprintf(&sb, "fengfan_workflow_runs_total %d\n", c.workflowRunsTotal.Load())

	c.mu.RLock()
	totalKeys := make([]string, 0, len(c.httpTotal))
	for k := range c.httpTotal {
		totalKeys = append(totalKeys, k)
	}
	sort.Strings(totalKeys)
	sb.WriteString("# HELP fengfan_http_requests_total Total HTTP requests partitioned by method, route template, and status class.\n")
	sb.WriteString("# TYPE fengfan_http_requests_total counter\n")
	for _, k := range totalKeys {
		parts := strings.SplitN(k, "|", 3)
		if len(parts) != 3 {
			continue
		}
		fmt.Fprintf(&sb, "fengfan_http_requests_total{method=%q,route=%q,status=%q} %d\n",
			parts[0], parts[1], parts[2], c.httpTotal[k])
	}

	durKeys := make([]string, 0, len(c.httpDuration))
	for k := range c.httpDuration {
		durKeys = append(durKeys, k)
	}
	sort.Strings(durKeys)
	sb.WriteString("# HELP fengfan_http_request_duration_seconds HTTP request latency histogram.\n")
	sb.WriteString("# TYPE fengfan_http_request_duration_seconds histogram\n")
	for _, k := range durKeys {
		parts := strings.SplitN(k, "|", 2)
		if len(parts) != 2 {
			continue
		}
		h := c.httpDuration[k]
		for i, bound := range histBuckets {
			fmt.Fprintf(&sb, "fengfan_http_request_duration_seconds_bucket{method=%q,route=%q,le=\"%g\"} %d\n",
				parts[0], parts[1], bound, h.buckets[i])
		}
		fmt.Fprintf(&sb, "fengfan_http_request_duration_seconds_bucket{method=%q,route=%q,le=\"+Inf\"} %d\n",
			parts[0], parts[1], h.count)
		fmt.Fprintf(&sb, "fengfan_http_request_duration_seconds_sum{method=%q,route=%q} %.6f\n",
			parts[0], parts[1], float64(h.sumNs)/1e9)
		fmt.Fprintf(&sb, "fengfan_http_request_duration_seconds_count{method=%q,route=%q} %d\n",
			parts[0], parts[1], h.count)
	}
	c.mu.RUnlock()

	return sb.String()
}

func normalizeHTTPMethod(m string) string {
	switch strings.ToUpper(strings.TrimSpace(m)) {
	case http.MethodGet:
		return http.MethodGet
	case http.MethodPost:
		return http.MethodPost
	case http.MethodPut:
		return http.MethodPut
	case http.MethodPatch:
		return http.MethodPatch
	case http.MethodDelete:
		return http.MethodDelete
	case http.MethodHead:
		return http.MethodHead
	case http.MethodOptions:
		return http.MethodOptions
	default:
		return "OTHER"
	}
}
