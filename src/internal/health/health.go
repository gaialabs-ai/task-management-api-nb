// Package health provides liveness, readiness and sanitized health endpoints.
package health

import (
	"net/http"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	serviceName    = "task-api-go"
	serviceVersion = "1.1.0"
)

// Checker reports process health. Readiness is a flag that main sets once the
// server is accepting traffic and clears when graceful shutdown begins.
type Checker struct {
	ready     atomic.Bool
	startedAt time.Time
}

// New returns a Checker that is not yet ready.
func New() *Checker {
	return &Checker{startedAt: time.Now()}
}

// SetReady marks the service as ready (or not ready) for traffic.
func (h *Checker) SetReady(ready bool) {
	h.ready.Store(ready)
}

// Ready reports the current readiness flag.
func (h *Checker) Ready() bool {
	return h.ready.Load()
}

// Register installs /healthz, /readyz and /health on the router.
func (h *Checker) Register(router gin.IRoutes) {
	router.GET("/healthz", h.liveness)
	router.GET("/readyz", h.readiness)
	router.GET("/health", h.health)
}

func (h *Checker) liveness(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "alive"})
}

func (h *Checker) readiness(c *gin.Context) {
	if !h.Ready() {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ready"})
}

// health keeps the original status/service/version fields but no longer
// exposes hostname, user or PID.
func (h *Checker) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status":    "healthy",
		"timestamp": time.Now().Format(time.RFC3339),
		"service":   serviceName,
		"version":   serviceVersion,
		"uptime":    time.Since(h.startedAt).Round(time.Second).String(),
	})
}
