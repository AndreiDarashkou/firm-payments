// Package domain holds the entities and errors shared by all layers.
// It imports nothing from the project.
package domain

// Firm is an accounting firm with a balance on the platform.
type Firm struct {
	ID           int64  // internal id, never exposed via the API
	UUID         string // public identifier, canonical lowercase form
	Name         string
	BalanceCents int64
	Version      int64 // incremented on every balance change; used for optimistic locking
}
