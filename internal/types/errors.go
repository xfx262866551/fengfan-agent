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
	// Subject 是被拦的对象名（知识库名 / 部门名），用于前端提示。
	Subject string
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

// NewKnowledgeBaseStorageQuotaExceededError 单知识库容量上限（任务129/A36）。
func NewKnowledgeBaseStorageQuotaExceededError(
	kbName string, usedBytes, quotaBytes int64,
) *StorageQuotaExceededError {
	return &StorageQuotaExceededError{
		Message:    fmt.Sprintf("该知识库存储空间已达上限（已用 %s / 上限 %s），请联系管理员扩容或清理文档", humanBytes(usedBytes), humanBytes(quotaBytes)),
		UsedBytes:  usedBytes,
		QuotaBytes: quotaBytes,
		Scope:      "knowledge_base",
		Subject:    kbName,
	}
}

// NewDepartmentStorageQuotaExceededError 部门级存储额度（任务129/A36）。
func NewDepartmentStorageQuotaExceededError(
	deptName string, usedBytes, quotaBytes int64,
) *StorageQuotaExceededError {
	return &StorageQuotaExceededError{
		Message:    fmt.Sprintf("本部门存储额度已满（已用 %s / 上限 %s），请联系总公司管理员扩容", humanBytes(usedBytes), humanBytes(quotaBytes)),
		UsedBytes:  usedBytes,
		QuotaBytes: quotaBytes,
		Scope:      "department",
		Subject:    deptName,
	}
}

// humanBytes 把字节数格式化成可读单位（提示文案用）。
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	value := float64(n)
	idx := -1
	for value >= unit && idx < len(units)-1 {
		value /= unit
		idx++
	}
	return fmt.Sprintf("%.1f %s", value, units[idx])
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
