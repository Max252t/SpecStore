package handler

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/Max252t/SpecStore/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func New(logger *slog.Logger, ping func(context.Context) error, registry *service.Registry) *gin.Engine {
	metrics := prometheus.NewRegistry()
	labels := []string{"method", "route", "status"}
	requests := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "specstore_http_requests_total",
		Help: "Number of HTTP requests handled.",
	}, labels)
	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "specstore_http_request_duration_seconds",
		Help: "HTTP request duration in seconds.",
	}, labels)
	metrics.MustRegister(requests, duration)

	router := gin.New()
	router.HandleMethodNotAllowed = true
	router.Use(func(c *gin.Context) {
		start := time.Now()
		c.Next()

		route := c.FullPath()
		method := c.Request.Method
		if route == "" {
			route, method = "unmatched", "other"
		}
		elapsed := time.Since(start)
		status := c.Writer.Status()
		requests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
		duration.WithLabelValues(method, route, strconv.Itoa(status)).Observe(elapsed.Seconds())
		logger.Info("HTTP request", "method", c.Request.Method, "route", route,
			"status", status, "duration", elapsed)
	}, gin.CustomRecoveryWithWriter(nil, func(c *gin.Context, recovered any) {
		logger.Error("HTTP handler panic", "route", c.FullPath(), "panic", recovered)
		writeError(c, http.StatusInternalServerError, "internal_error", "internal server error")
	}))

	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})
	router.GET("/readyz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := ping(ctx); err != nil {
			logger.Warn("PostgreSQL readiness check failed", "error", err)
			writeError(c, http.StatusServiceUnavailable, "database_unavailable", "database is unavailable")
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "ready"})
	})
	router.GET("/metrics", gin.WrapH(promhttp.HandlerFor(metrics, promhttp.HandlerOpts{})))
	registerRegistry(router, logger, registry)
	router.NoRoute(func(c *gin.Context) {
		writeError(c, http.StatusNotFound, "not_found", "route not found")
	})
	router.NoMethod(func(c *gin.Context) {
		writeError(c, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed")
	})
	return router
}

func writeError(c *gin.Context, status int, code, message string) {
	c.AbortWithStatusJSON(status, gin.H{"error": gin.H{"code": code, "message": message}})
}
