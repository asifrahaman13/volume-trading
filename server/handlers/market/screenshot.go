package market

import (
	"encoding/base64"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// ScreenshotStore holds pending screenshot requests and results.
type ScreenshotStore struct {
	pending map[string]chan []byte
	mu      sync.RWMutex
}

var screenshotStore = &ScreenshotStore{
	pending: make(map[string]chan []byte),
}

// RequestScreenshot initiates a screenshot request and waits for result.
// Returns the PNG image bytes or error.
func RequestScreenshot(symbol, chartType, timeframe string, timeout time.Duration) ([]byte, error) {
	requestID := generateRequestID(symbol, chartType, timeframe)

	// Create channel for result
	resultChan := make(chan []byte, 1)

	screenshotStore.mu.Lock()
	screenshotStore.pending[requestID] = resultChan
	screenshotStore.mu.Unlock()

	defer func() {
		screenshotStore.mu.Lock()
		delete(screenshotStore.pending, requestID)
		screenshotStore.mu.Unlock()
	}()

	// Wait for result with timeout
	select {
	case data := <-resultChan:
		return data, nil
	case <-time.After(timeout):
		return nil, nil // Timeout - no screenshot available
	}
}

// ReceiveScreenshot handles the callback from frontend with screenshot data.
func ReceiveScreenshot(c *gin.Context) {
	requestID := c.Query("request_id")
	if requestID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "missing request_id"})
		return
	}

	// Read image data
	data, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "failed to read body"})
		return
	}

	// Check if it's base64 encoded
	if c.ContentType() == "application/json" {
		// Decode base64
		decoded, err := base64.StdEncoding.DecodeString(string(data))
		if err == nil {
			data = decoded
		}
	}

	// Send to waiting request
	screenshotStore.mu.RLock()
	ch, ok := screenshotStore.pending[requestID]
	screenshotStore.mu.RUnlock()

	if ok {
		select {
		case ch <- data:
			c.JSON(http.StatusOK, gin.H{"status": "received"})
		default:
			c.JSON(http.StatusOK, gin.H{"status": "no_listener"})
		}
	} else {
		c.JSON(http.StatusOK, gin.H{"status": "expired"})
	}
}

func generateRequestID(symbol, chartType, timeframe string) string {
	return symbol + "_" + chartType + "_" + timeframe + "_" + time.Now().Format("20060102150405")
}
