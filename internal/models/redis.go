package models

import "time"

// BulkSetItem represents a single item for bulk set operations.
type BulkSetItem struct {
	Key   string
	Value string
	TTL   time.Duration
}
