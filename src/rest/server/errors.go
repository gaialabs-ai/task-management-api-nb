package server

import (
	"errors"
	"log"
	"net/http"

	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/models"
	"github.com/cloudstreet-dev/REST-gRPC-in-33-Languages/code/go/internal/services"
	"github.com/gin-gonic/gin"
)

// writeServiceError maps typed service errors to HTTP responses. Raw error
// text is never sent to clients; unexpected errors are logged and reported as
// a generic INTERNAL_ERROR.
func writeServiceError(c *gin.Context, err error) {
	var (
		nf *services.NotFoundError
		ve *services.ValidationError
	)
	switch {
	case errors.As(err, &nf):
		c.JSON(http.StatusNotFound, models.ErrorResponse{
			Error: models.ErrorDetail{Code: "NOT_FOUND", Message: nf.Resource + " not found"},
		})
	case errors.As(err, &ve):
		writeValidationError(c, http.StatusBadRequest,
			models.ValidationDetail{Field: ve.Field, Message: ve.Message})
	default:
		log.Printf("internal error: %v", err)
		c.JSON(http.StatusInternalServerError, models.ErrorResponse{
			Error: models.ErrorDetail{Code: "INTERNAL_ERROR", Message: "An internal error occurred"},
		})
	}
}
