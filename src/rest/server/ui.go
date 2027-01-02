package server

import (
	_ "embed" // enables go:embed
	"net/http"

	"github.com/gin-gonic/gin"
)

//go:embed ui/index.html
var indexHTML []byte

// serveUI handles GET / by returning the embedded web UI page.
func (h *Handler) serveUI(c *gin.Context) {
	c.Data(http.StatusOK, "text/html; charset=utf-8", indexHTML)
}
