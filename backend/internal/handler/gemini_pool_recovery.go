package handler

import (
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// Only set retry headers once retries are exhausted: otherwise a recovered
// request could leak Retry-After on its successful response.
func geminiPoolFailureHeaders(c *gin.Context, e *service.UpstreamFailoverError) {
	if e.UpstreamRetryAfter > 0 && !c.Writer.Written() {
		seconds := int((e.UpstreamRetryAfter-1)/time.Second) + 1
		c.Header("Retry-After", strconv.Itoa(seconds))
	}
}
