package docparser

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/infrastructure/docparser/anydoc"

	appruntime "github.com/Tencent/WeKnora/internal/runtime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClassifyParserTier(t *testing.T) {
	cases := []struct {
		name     string
		engine   string
		fileType string
		isURL    bool
		want     ParserTier
	}{
		{name: "default markdown is light Go", fileType: "md", want: ParserTierLightGo},
		{name: "default csv stays light Go despite anydoc support", fileType: ".CSV", want: ParserTierLightGo},
		{name: "default docx is medium FFI", fileType: "docx", want: ParserTierMediumFFI},
		{name: "default pptx is medium FFI", fileType: ".pptx", want: ParserTierMediumFFI},
		{name: "default pdf stays heavy remote for OCR/layout", fileType: "pdf", want: ParserTierHeavyRemote},
		{name: "default html is heavy remote", fileType: "html", want: ParserTierHeavyRemote},
		{name: "url is always heavy remote when engine empty", fileType: "md", isURL: true, want: ParserTierHeavyRemote},
		{name: "explicit simple is light Go", engine: "simple", fileType: "txt", want: ParserTierLightGo},
		{name: "explicit anydoc is medium FFI", engine: "anydoc", fileType: "pdf", want: ParserTierMediumFFI},
		{name: "explicit builtin is heavy remote", engine: "builtin", fileType: "txt", want: ParserTierHeavyRemote},
		{name: "explicit mineru is heavy remote", engine: "mineru", fileType: "pdf", want: ParserTierHeavyRemote},
		{name: "explicit remote-only markitdown is heavy remote", engine: "markitdown",
			fileType: "pptx", want: ParserTierHeavyRemote},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, ClassifyParserTier(tc.engine, tc.fileType, tc.isURL))
		})
	}
}

func TestResolveCanonicalParserRoute_RoleIsolationAndFallbacks(t *testing.T) {
	t.Setenv("WEKNORA_API_ALLOW_INPROC_ANYDOC", "")

	t.Run("RoleWorker runs linked anydoc in-process for office docs", func(t *testing.T) {
		got, err := ResolveCanonicalParserRoute(appruntime.RoleWorker, "", "docx", false, true, true)
		require.NoError(t, err)
		assert.Equal(t, ParserRouteDecision{
			Tier:      ParserTierMediumFFI,
			Engine:    AnydocEngineName,
			InProcess: true,
		}, got)
	})

	t.Run("RoleAll runs linked anydoc in-process for office docs", func(t *testing.T) {
		got, err := ResolveCanonicalParserRoute(appruntime.RoleAll, AnydocEngineName, "xlsx", false, true, false)
		require.NoError(t, err)
		assert.Equal(t, ParserRouteDecision{
			Tier:      ParserTierMediumFFI,
			Engine:    AnydocEngineName,
			InProcess: true,
		}, got)
	})

	t.Run("RoleAPI isolates office docs to remote builtin DocReader", func(t *testing.T) {
		got, err := ResolveCanonicalParserRoute(appruntime.RoleAPI, "", "docx", false, true, true)
		require.NoError(t, err)
		assert.Equal(t, ParserRouteDecision{
			Tier:           ParserTierHeavyRemote,
			Engine:         BuiltinEngineName,
			InProcess:      false,
			IsolatedReason: "api_role_isolation",
		}, got)
	})

	t.Run("RoleAPI fails closed when remote DocReader disconnected", func(t *testing.T) {
		_, err := ResolveCanonicalParserRoute(appruntime.RoleAPI, AnydocEngineName, "docx", false, true, false)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "api role")
	})

	t.Run("RoleAPI honors explicit WEKNORA_API_ALLOW_INPROC_ANYDOC opt-in", func(t *testing.T) {
		t.Setenv("WEKNORA_API_ALLOW_INPROC_ANYDOC", "true")
		got, err := ResolveCanonicalParserRoute(appruntime.RoleAPI, "", "docx", false, true, false)
		require.NoError(t, err)
		assert.Equal(t, ParserRouteDecision{
			Tier:      ParserTierMediumFFI,
			Engine:    AnydocEngineName,
			InProcess: true,
		}, got)
	})

	t.Run("explicit anydoc rejects unsupported file type on worker", func(t *testing.T) {
		_, err := ResolveCanonicalParserRoute(appruntime.RoleWorker, AnydocEngineName, "html", false, true, true)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "does not support file type")
	})

	t.Run("RoleWorker falls back to remote DocReader when anydoc not linked", func(t *testing.T) {
		got, err := ResolveCanonicalParserRoute(appruntime.RoleWorker, "", "docx", false, false, true)
		require.NoError(t, err)
		assert.Equal(t, ParserRouteDecision{
			Tier:           ParserTierHeavyRemote,
			Engine:         BuiltinEngineName,
			InProcess:      false,
			IsolatedReason: "anydoc_not_linked",
		}, got)
	})

	t.Run("explicit anydoc fails when not linked on worker", func(t *testing.T) {
		_, err := ResolveCanonicalParserRoute(appruntime.RoleWorker, AnydocEngineName, "docx", false, false, true)
		require.Error(t, err)
	})

	t.Run("RoleAPI keeps simple Go formats in-process without remote DocReader", func(t *testing.T) {
		got, err := ResolveCanonicalParserRoute(appruntime.RoleAPI, "", "markdown", false, false, false)
		require.NoError(t, err)
		assert.Equal(t, ParserRouteDecision{
			Tier:      ParserTierLightGo,
			Engine:    SimpleEngineName,
			InProcess: true,
		}, got)
	})

	t.Run("direct external engines do not require gRPC DocReader", func(t *testing.T) {
		for _, eng := range []string{
			WeKnoraCloudEngineName,
			MinerUEngineName,
			MinerUCloudEngineName,
			PaddleOCRVLEngineName,
			PaddleOCRVLCloudEngineName,
		} {
			got, err := ResolveCanonicalParserRoute(appruntime.RoleAPI, eng, "pdf", false, false, false)
			require.NoError(t, err, "engine=%s", eng)
			assert.Equal(t, ParserTierHeavyRemote, got.Tier)
			assert.Equal(t, eng, got.Engine)
			assert.False(t, got.InProcess)
		}
	})

	t.Run("URLs and PDFs route to remote DocReader and error when disconnected", func(t *testing.T) {
		got, err := ResolveCanonicalParserRoute(appruntime.RoleWorker, "", "pdf", false, true, true)
		require.NoError(t, err)
		assert.Equal(t, BuiltinEngineName, got.Engine)
		assert.Equal(t, ParserTierHeavyRemote, got.Tier)

		_, err = ResolveCanonicalParserRoute(appruntime.RoleWorker, "", "md", true, true, false)
		require.ErrorIs(t, err, errNotConnected)

		// Explicit simple always uses the in-process Go reader (production: simpleEngine.NewReader).
		got, err = ResolveCanonicalParserRoute(appruntime.RoleWorker, SimpleEngineName, "txt", true, true, true)
		require.NoError(t, err)
		assert.Equal(t, SimpleEngineName, got.Engine)

		_, err = ResolveCanonicalParserRoute(appruntime.RoleWorker, AnydocEngineName, "docx", true, true, true)
		require.Error(t, err)
	})

	t.Run("RoleAPI default office route without DocReader is errNotConnected", func(t *testing.T) {
		_, err := ResolveCanonicalParserRoute(appruntime.RoleAPI, "", "docx", false, true, false)
		require.ErrorIs(t, err, errNotConnected)
	})

	t.Run("engine names are case-sensitive like lookupEngine", func(t *testing.T) {
		assert.Equal(t, ParserTierHeavyRemote, ClassifyParserTier("Anydoc", "docx", false))
		got, err := ResolveCanonicalParserRoute(appruntime.RoleWorker, "MinerU", "pdf", false, true, true)
		require.NoError(t, err)
		assert.Equal(t, "MinerU", got.Engine, "unknown casing routes to remote DocReader unchanged")
	})
}

// TestResolveCanonicalParserRoute_ParityWithProductionHooks drives the real
// production entry points (preferAnydocWhenAvailable and NewReader) over the
// same matrix as the contract so the declarative model cannot silently drift.
func TestResolveCanonicalParserRoute_ParityWithProductionHooks(t *testing.T) {
	prev := appruntime.ActiveProcessRole()
	t.Cleanup(func() { appruntime.SetActiveProcessRole(prev) })
	t.Setenv("WEKNORA_API_ALLOW_INPROC_ANYDOC", "")

	linked := anydoc.Available()
	roles := []appruntime.ProcessRole{
		appruntime.RoleAll, appruntime.RoleAPI, appruntime.RoleWorker, appruntime.RoleScheduler,
	}
	fileTypes := []string{
		"md", "txt", "csv", "json", "png", "docx", ".PPTX", "xlsx", "rtf", "epub", "pdf", "html", "mhtml", "",
	}
	engines := []string{
		"", SimpleEngineName, AnydocEngineName, BuiltinEngineName, "markitdown", "Anydoc",
		MinerUEngineName, MinerUCloudEngineName, PaddleOCRVLEngineName, PaddleOCRVLCloudEngineName,
	}

	for _, role := range roles {
		appruntime.SetActiveProcessRole(role)
		for _, ft := range fileTypes {
			// 1) Default-engine preference parity.
			decision, err := ResolveCanonicalParserRoute(role, "", ft, false, linked, true)
			require.NoError(t, err, "role=%s ft=%q", role, ft)
			wantAnydoc := preferAnydocWhenAvailable(ft) == AnydocEngineName
			assert.Equal(t, wantAnydoc, decision.Engine == AnydocEngineName,
				"role=%s ft=%q prefer hook vs contract", role, ft)

			// 2) NewReader error parity when the DocReader is not connected.
			for _, eng := range engines {
				for _, isURL := range []bool{false, true} {
					effective := eng
					if effective == "" && !isURL {
						effective = preferAnydocWhenAvailable(ft)
					}
					_, prodErr := NewReader(context.Background(), effective, normalizeParserFileType(ft), isURL, ReaderDeps{})
					_, contractErr := ResolveCanonicalParserRoute(role, eng, ft, isURL, linked, false)
					if eng == AnydocEngineName && (isURL || (linked && !anydoc.Supports(normalizeParserFileType(ft), ""))) {
						// Production rejects anydoc URLs / unsupported types at Read time;
						// the contract rejects them up front.
						continue
					}
					assert.Equal(t, prodErr != nil, contractErr != nil,
						"role=%s eng=%q ft=%q url=%v prodErr=%v contractErr=%v", role, eng, ft, isURL, prodErr, contractErr)
				}
			}
		}
	}
}
