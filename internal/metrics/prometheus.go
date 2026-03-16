// Package metrics provides Prometheus metrics with a clean MetricsService interface.
//
// INTERFACE SEGREGATION: The handler only calls RecordRequest().
// It doesn't need to know about Prometheus internals.

package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// ------------------------------------------------------------------
// MetricsService — interface for recording request metrics
// ------------------------------------------------------------------

type MetricsService interface {
	// RecordRequest updates all metrics after a request completes.
	RecordRequest(provider, model, status string, latencySeconds, costUSD float64, cacheHit bool)

	// IncActiveRequests increments the in-flight request counter.
	IncActiveRequests()

	// DecActiveRequests decrements the in-flight request counter.
	DecActiveRequests()

	// SetCacheHitRatio updates the cache hit ratio gauge.
	SetCacheHitRatio(ratio float64)

	// SetProviderHealth updates the health gauge for a provider.
	SetProviderHealth(provider string, healthy bool)
}

// ------------------------------------------------------------------
// PrometheusMetrics — concrete implementation using Prometheus
// ------------------------------------------------------------------

type PrometheusMetrics struct {
	requestsTotal   *prometheus.CounterVec
	latencySeconds  *prometheus.HistogramVec
	cacheHitRatio   prometheus.Gauge
	cacheHitsTotal  prometheus.Counter
	cacheMissTotal  prometheus.Counter
	costTotal       *prometheus.CounterVec
	activeRequests  prometheus.Gauge
	providerHealthy *prometheus.GaugeVec
}

// NewPrometheusMetrics creates and registers all Prometheus metrics.
func NewPrometheusMetrics() *PrometheusMetrics {
	return &PrometheusMetrics{
		requestsTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name: "llm_gateway_requests_total",
				Help: "Total LLM requests by provider, model, status",
			},
			[]string{"provider", "model", "status"},
		),
		latencySeconds: promauto.NewHistogramVec(
			prometheus.HistogramOpts{
				Name:    "llm_gateway_latency_seconds",
				Help:    "LLM request latency distribution",
				Buckets: []float64{0.1, 0.25, 0.5, 1, 2, 5, 10, 30, 60},
			},
			[]string{"provider", "model"},
		),
		cacheHitRatio: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "llm_gateway_cache_hit_ratio",
			Help: "Current cache hit ratio (0.0 to 1.0)",
		}),
		cacheHitsTotal: promauto.NewCounter(prometheus.CounterOpts{
			Name: "llm_gateway_cache_hits_total",
			Help: "Total cache hits",
		}),
		cacheMissTotal: promauto.NewCounter(prometheus.CounterOpts{
			Name: "llm_gateway_cache_misses_total",
			Help: "Total cache misses",
		}),
		costTotal: promauto.NewCounterVec(
			prometheus.CounterOpts{
				Name: "llm_gateway_cost_usd_total",
				Help: "Total cost in USD",
			},
			[]string{"provider", "model"},
		),
		activeRequests: promauto.NewGauge(prometheus.GaugeOpts{
			Name: "llm_gateway_active_requests",
			Help: "In-flight requests",
		}),
		providerHealthy: promauto.NewGaugeVec(
			prometheus.GaugeOpts{
				Name: "llm_gateway_provider_healthy",
				Help: "Provider health (1=healthy, 0=unhealthy)",
			},
			[]string{"provider"},
		),
	}
}

// RecordRequest updates all metrics after a request completes.
func (m *PrometheusMetrics) RecordRequest(provider, model, status string, latencySeconds, costUSD float64, cacheHit bool) {
	m.requestsTotal.WithLabelValues(provider, model, status).Inc()
	m.latencySeconds.WithLabelValues(provider, model).Observe(latencySeconds)
	m.costTotal.WithLabelValues(provider, model).Add(costUSD)

	if cacheHit {
		m.cacheHitsTotal.Inc()
	} else {
		m.cacheMissTotal.Inc()
	}
}

// IncActiveRequests increments the active request gauge.
func (m *PrometheusMetrics) IncActiveRequests() {
	m.activeRequests.Inc()
}

// DecActiveRequests decrements the active request gauge.
func (m *PrometheusMetrics) DecActiveRequests() {
	m.activeRequests.Dec()
}

// SetCacheHitRatio updates the cache hit ratio gauge.
func (m *PrometheusMetrics) SetCacheHitRatio(ratio float64) {
	m.cacheHitRatio.Set(ratio)
}

// SetProviderHealth updates the provider health gauge.
func (m *PrometheusMetrics) SetProviderHealth(provider string, healthy bool) {
	val := 0.0
	if healthy {
		val = 1.0
	}
	m.providerHealthy.WithLabelValues(provider).Set(val)
}
