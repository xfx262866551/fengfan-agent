package types

import "fmt"

// StorageQuotaExceededError represents the storage quota exceeded error.
// UsedBytes/QuotaBytes are populated for the per-user personal quota so the
// upload handler can tell the user their current usage and cap (A36④).
// Scope is "personal" or "tenant" (empty for legacy callers).
type StorageQuotaExceededError struct {
	Message    string
	UsedBytes  int64
	QuotaBytes int64
	Scope      string
}

// Error implements the error interface
func (e *StorageQuotaExceededError) Error() string {
	return e.Message
}

// NewStorageQuotaExceededError creates a storage quota exceeded error
func NewStorageQuotaExceededError() *StorageQuotaExceededError {
	return &StorageQuotaExceededError{
		Message: "Storage quota exceeded",
	}
}

// NewPersonalStorageQuotaExceededError carries the personal ledger numbers.
func NewPersonalStorageQuotaExceededError(usedBytes, quotaBytes int64) *StorageQuotaExceededError {
	return &StorageQuotaExceededError{
		Message:    "Personal storage quota exceeded",
		UsedBytes:  usedBytes,
		QuotaBytes: quotaBytes,
		Scope:      "personal",
	}
}

// DuplicateKnowledgeError duplicate knowledge error, contains the existing knowledge object
type DuplicateKnowledgeError struct {
	Message   string
	Knowledge *Knowledge
}

func (e *DuplicateKnowledgeError) Error() string {
	return e.Message
}

// NewDuplicateFileError creates a duplicate file error
func NewDuplicateFileError(knowledge *Knowledge) *DuplicateKnowledgeError {
	return &DuplicateKnowledgeError{
		Message:   fmt.Sprintf("File already exists: %s", knowledge.FileName),
		Knowledge: knowledge,
	}
}

// NewDuplicateURLError creates a duplicate URL error
func NewDuplicateURLError(knowledge *Knowledge) *DuplicateKnowledgeError {
	return &DuplicateKnowledgeError{
		Message:   fmt.Sprintf("URL already exists: %s", knowledge.Source),
		Knowledge: knowledge,
	}
}
