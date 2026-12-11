package docparser

import (
	"fmt"
	"strings"

	"github.com/Tencent/WeKnora/internal/infrastructure/docparser/anydoc"
	appruntime "github.com/Tencent/WeKnora/internal/runtime"
)

// ParserTier classifies document parsing workloads into the three canonical
// execution tiers defined in ADR-0001 (Architecture #2 / P3-02):
//
//   - ParserTierLightGo: pure-Go native readers (md/txt/csv/json/media) with zero FFI/subprocess.
//   - ParserTierMediumFFI: in-process Rust anydoc cgo office conversion, allowed on worker/all roles
//     and isolated off stateless api pods unless explicitly opted in.
//   - ParserTierHeavyRemote: out-of-process Python DocReader (Playwright/OCR/PDF layout/MarkItDown)
//     or direct remote/cloud parser APIs (MinerU, PaddleOCR-VL, WeKnoraCloud).
//
// The production path is preferAnydocWhenAvailable + engine_registry.NewReader +
// AnydocReader. ResolveCanonicalParserRoute is the declarative model of that
// path; routing_contract_test.go asserts parity against the production hooks.
type ParserTier string

// Parser tiers, from cheapest to most expensive. The names are the values the
// routing contract exposes to configuration.
const (
	ParserTierLightGo     ParserTier = "light_go"
	ParserTierMediumFFI   ParserTier = "medium_ffi"
	ParserTierHeavyRemote ParserTier = "heavy_remote"
)

// ParserRouteDecision is the canonical, deterministic routing outcome for a
// document parsing request under a specific ProcessRole and runtime capability set.
type ParserRouteDecision struct {
	Tier           ParserTier
	Engine         string
	InProcess      bool
	IsolatedReason string
}

// isDirectExternalEngine reports whether engine talks directly from Go to an
// external HTTP/cloud parser API without requiring a connected gRPC DocReader.
// Engine names are case-sensitive, matching lookupEngine.
func isDirectExternalEngine(engine string) bool {
	switch engine {
	case WeKnoraCloudEngineName,
		MinerUEngineName,
		MinerUCloudEngineName,
		PaddleOCRVLEngineName,
		PaddleOCRVLCloudEngineName:
		return true
	default:
		return false
	}
}

func normalizeParserFileType(fileType string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(fileType)), ".")
}

// ClassifyParserTier returns the canonical execution tier for the requested
// engine, file type, and URL flag before role-based isolation or linkage
// fallbacks. Engine names are matched case-sensitively, exactly like the
// engine registry; an unknown name (including different casing) is remote.
func ClassifyParserTier(engine, fileType string, isURL bool) ParserTier {
	switch engine {
	case SimpleEngineName:
		return ParserTierLightGo
	case AnydocEngineName:
		return ParserTierMediumFFI
	case "":
	default:
		return ParserTierHeavyRemote
	}
	if isURL {
		return ParserTierHeavyRemote
	}
	ft := normalizeParserFileType(fileType)
	if IsSimpleFormat(ft) {
		return ParserTierLightGo
	}
	// PDF is intentionally excluded from default MediumFFI so page-level OCR
	// and layout classification stay on DocReader / specialized OCR engines.
	if ft == "pdf" {
		return ParserTierHeavyRemote
	}
	if anydoc.Supports(ft, "") {
		return ParserTierMediumFFI
	}
	return ParserTierHeavyRemote
}

// ResolveCanonicalParserRoute computes the deterministic execution route for a
// parse request across ProcessRoles, mirroring production semantics:
//   - engine "" + MediumFFI type: preferAnydocWhenAvailable picks anydoc only when
//     the role allows in-process FFI and anydoc is linked; otherwise the default
//     remote DocReader is used (errNotConnected when it is absent).
//   - explicit "anydoc": anydocEngine.NewReader semantics (RoleAPI delegates to a
//     connected DocReader; unlinked builds fail with errEngineUnavailable).
//   - explicit "simple": always the in-process Go reader.
//   - direct external engines never require the gRPC DocReader.
func ResolveCanonicalParserRoute(
	role appruntime.ProcessRole,
	engine, fileType string,
	isURL, anydocLinked, remoteConnected bool,
) (ParserRouteDecision, error) {
	tier := ClassifyParserTier(engine, fileType, isURL)

	switch {
	case tier == ParserTierLightGo:
		return ParserRouteDecision{Tier: ParserTierLightGo, Engine: SimpleEngineName, InProcess: true}, nil

	case engine == AnydocEngineName:
		if isURL {
			return ParserRouteDecision{}, fmt.Errorf("anydoc engine reads uploaded documents, not URLs")
		}
		if !role.AllowInProcessFFIParser() {
			if !remoteConnected {
				return ParserRouteDecision{}, errEngineUnavailable(
					AnydocEngineName,
					"in-process anydoc FFI is disabled on api role and remote DocReader is not connected",
				)
			}
			return ParserRouteDecision{
				Tier:           ParserTierHeavyRemote,
				Engine:         BuiltinEngineName,
				IsolatedReason: "api_role_isolation",
			}, nil
		}
		if !anydocLinked {
			return ParserRouteDecision{}, errEngineUnavailable(AnydocEngineName, anydoc.UnavailableReason())
		}
		if ft := normalizeParserFileType(fileType); ft != "" && !anydoc.Supports(ft, "") {
			return ParserRouteDecision{}, fmt.Errorf("anydoc engine does not support file type %q", ft)
		}
		return ParserRouteDecision{Tier: ParserTierMediumFFI, Engine: AnydocEngineName, InProcess: true}, nil

	case tier == ParserTierMediumFFI: // engine == "" and an anydoc-capable office type
		if role.AllowInProcessFFIParser() && anydocLinked {
			return ParserRouteDecision{Tier: ParserTierMediumFFI, Engine: AnydocEngineName, InProcess: true}, nil
		}
		if !remoteConnected {
			return ParserRouteDecision{}, errNotConnected
		}
		reason := "anydoc_not_linked"
		if !role.AllowInProcessFFIParser() {
			reason = "api_role_isolation"
		}
		return ParserRouteDecision{Tier: ParserTierHeavyRemote, Engine: BuiltinEngineName, IsolatedReason: reason}, nil

	default:
		target := engine
		if target == "" {
			target = BuiltinEngineName
		}
		if isDirectExternalEngine(target) {
			return ParserRouteDecision{Tier: ParserTierHeavyRemote, Engine: target}, nil
		}
		if !remoteConnected {
			return ParserRouteDecision{}, errNotConnected
		}
		return ParserRouteDecision{Tier: ParserTierHeavyRemote, Engine: target}, nil
	}
}
