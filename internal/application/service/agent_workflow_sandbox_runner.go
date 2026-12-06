package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/sandbox"
	"github.com/Tencent/WeKnora/internal/types"
)

const workflowCodeSandboxTimeout = 30 * time.Second

// TenantSandboxWorkflowCodeRunner bridges WeKnora's isolated per-tenant sandbox infrastructure
// (Docker / Cube / E2B; or Lite OS-restricted HostSandboxManager) onto WorkflowCodeRunner.
type TenantSandboxWorkflowCodeRunner struct {
	resolver   sandbox.TenantSandboxResolver
	configRepo repository.TenantSandboxConfigRepository
	policy     WorkspaceSandboxPolicy
	hostMgr    HostSandboxManager
	now        func() time.Time
}

// NewTenantSandboxWorkflowCodeRunner constructs a production WorkflowCodeRunner backed by isolated tenant sandboxes.
func NewTenantSandboxWorkflowCodeRunner(
	resolver sandbox.TenantSandboxResolver,
	configRepo repository.TenantSandboxConfigRepository,
	policy WorkspaceSandboxPolicy,
	hostMgr HostSandboxManager,
) *TenantSandboxWorkflowCodeRunner {
	return &TenantSandboxWorkflowCodeRunner{
		resolver:   resolver,
		configRepo: configRepo,
		policy:     policy,
		hostMgr:    hostMgr,
		now:        time.Now,
	}
}

// ExecuteWorkflowCode executes a workflow code node inside an ephemeral isolated tenant sandbox.
func (r *TenantSandboxWorkflowCodeRunner) ExecuteWorkflowCode(
	ctx context.Context, tenantID uint64, language, code string, inputs map[string]any,
) (map[string]any, error) {
	if r == nil {
		return nil, errors.New("code node requires an isolated sandbox runner; host execution is forbidden")
	}
	if r.policy != nil {
		disabled, err := r.policy.WorkspaceScriptsDisabled(ctx, tenantID)
		if err != nil {
			return nil, fmt.Errorf("check workspace sandbox policy: %w", err)
		}
		if disabled {
			return nil, errors.New("workspace script execution is disabled by administrator policy")
		}
	}

	mgr, err := r.resolveActiveManager(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if mgr == nil || mgr.GetType() == sandbox.SandboxTypeDisabled {
		return nil, errors.New("no active isolated sandbox is configured for this workspace; host execution is forbidden")
	}

	scriptName, wrappedCode, err := buildSandboxWorkflowScript(language, code)
	if err != nil {
		return nil, err
	}

	if inputs == nil {
		inputs = map[string]any{}
	}
	rawInputs, err := json.Marshal(inputs)
	if err != nil {
		return nil, fmt.Errorf("marshal workflow code inputs: %w", err)
	}
	b64Inputs := base64.StdEncoding.EncodeToString(rawInputs)

	execRes, err := mgr.Execute(ctx, &sandbox.ExecuteConfig{
		Script:        scriptName,
		ScriptContent: wrappedCode,
		Timeout:       workflowCodeSandboxTimeout,
		AllowNetwork:  false,
		SessionID:     "", // Ephemeral one-shot container/MicroVM
		Env: map[string]string{
			"WORKFLOW_INPUTS_B64": b64Inputs,
		},
	})
	if err != nil {
		return nil, err
	}
	if execRes == nil {
		return nil, errors.New("sandbox returned empty execution result")
	}
	if !execRes.IsSuccess() {
		errDetail := strings.TrimSpace(execRes.Error)
		if errDetail == "" {
			errDetail = strings.TrimSpace(execRes.Stderr)
		}
		if execRes.Killed && errDetail == "" {
			errDetail = "execution timed out or killed by sandbox resource limit"
		}
		if errDetail == "" {
			errDetail = fmt.Sprintf("process exited with code %d", execRes.ExitCode)
		}
		return nil, errors.New(errDetail)
	}

	stdout := strings.TrimSpace(execRes.Stdout)
	out := map[string]any{
		"language":  normalizeWorkflowCodeLang(language),
		"stdout":    stdout,
		"stderr":    strings.TrimSpace(execRes.Stderr),
		"exit_code": execRes.ExitCode,
	}
	var parsed map[string]any
	if stdout != "" && json.Unmarshal([]byte(stdout), &parsed) == nil && parsed != nil {
		for k, v := range parsed {
			if _, reserved := out[k]; !reserved {
				out[k] = v
			}
		}
		out["json"] = parsed
	}
	return out, nil
}

func (r *TenantSandboxWorkflowCodeRunner) resolveActiveManager(
	ctx context.Context, tenantID uint64,
) (sandbox.Manager, error) {
	if r.resolver != nil && r.configRepo != nil && tenantID > 0 {
		configs, err := r.configRepo.ListByTenant(ctx, tenantID)
		if err != nil {
			return nil, fmt.Errorf("list workspace sandbox configs: %w", err)
		}
		now := r.now()
		for _, cfg := range configs {
			if cfg == nil || types.IsSandboxWorkspacePolicyRow(cfg) {
				continue
			}
			if !sandbox.IsNamedSandboxBackendType(cfg.SandboxType) {
				continue
			}
			if cfg.IsCordoned(now, types.SandboxCordonLease) {
				continue
			}
			mgr, resErr := r.resolver.Resolve(ctx, tenantID, cfg.ID)
			if resErr == nil && mgr != nil && mgr.GetType() != sandbox.SandboxTypeDisabled {
				return mgr, nil
			}
		}
	}
	if r.hostMgr.Desktop && r.hostMgr.Manager != nil && r.hostMgr.Manager.GetType() != sandbox.SandboxTypeDisabled {
		return r.hostMgr.Manager, nil
	}
	return nil, nil
}

func normalizeWorkflowCodeLang(language string) string {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "", "python", "py", "python3":
		return "python"
	case "javascript", "js", "node", "nodejs":
		return "javascript"
	case "bash", "sh", "shell":
		return "bash"
	default:
		return strings.ToLower(strings.TrimSpace(language))
	}
}

func buildSandboxWorkflowScript(language, code string) (string, string, error) {
	switch normalizeWorkflowCodeLang(language) {
	case "python":
		preamble := "import base64 as _wf_b64, json as _wf_json, os as _wf_os\n" +
			"INPUTS = _wf_json.loads(_wf_b64.b64decode(_wf_os.environ.get('WORKFLOW_INPUTS_B64', 'e30=')).decode('utf-8'))\n"
		return "workflow_code.py", preamble + code, nil
	case "javascript":
		preamble := "const INPUTS = JSON.parse(Buffer.from(process.env.WORKFLOW_INPUTS_B64 || 'e30=', 'base64').toString('utf8'));\n"
		return "workflow_code.js", preamble + code, nil
	case "bash":
		preamble := "WORKFLOW_INPUTS_JSON=\"$(printf '%s' \"${WORKFLOW_INPUTS_B64:-e30=}\" | base64 -d 2>/dev/null || printf '{}')\"\nexport WORKFLOW_INPUTS_JSON\n"
		return "workflow_code.sh", preamble + code, nil
	default:
		return "", "", fmt.Errorf("unsupported code node language %q (supported: python, javascript, bash)", language)
	}
}
