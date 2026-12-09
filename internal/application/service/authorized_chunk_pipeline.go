package service

import "github.com/Tencent/WeKnora/internal/searchutil"

// AuthorizedChunkPipeline is the unified single-point post-recall authorization
// and document-lifecycle filter (ACL fail-closed + cancelled/disabled + expiry).
// Re-exported from internal/searchutil so both service and chat_pipeline share
// one implementation without circular imports.
type AuthorizedChunkPipeline = searchutil.AuthorizedChunkPipeline

// NewAuthorizedChunkPipeline constructs an AuthorizedChunkPipeline.
var NewAuthorizedChunkPipeline = searchutil.NewAuthorizedChunkPipeline
