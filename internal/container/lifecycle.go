package container

import (
	"fmt"
	"sort"
	"strings"
)

// LifecyclePhase orders the container's startup modules. Phases run strictly
// in ascending order; a module may depend only on modules in the same or an
// earlier phase. Shutdown ordering of the resources these modules create is
// handled by ResourceCleaner (LIFO) plus orderProductionCleanups.
type LifecyclePhase int

const (
	// PhaseInfra covers the resource cleaner, config, DB, Redis, pools, the
	// retrieval registry and external clients.
	PhaseInfra LifecyclePhase = iota + 1
	// PhaseStorage covers repositories, the MCP manager and the sandbox runtime.
	PhaseStorage
	// PhaseServices covers core business services, extractors, web search and the
	// store registry.
	PhaseServices
	// PhaseAgent covers agent and session services, the task enqueuer and Asynq
	// servers.
	PhaseAgent
	// PhaseGovernance covers data sources, governance, workflow, budget, approval
	// and outbox wiring.
	PhaseGovernance
	// PhaseTransport covers HTTP handlers and IM integration.
	PhaseTransport
	// PhaseBackground covers the router, worker pools, late invokes and cleanup
	// ordering.
	PhaseBackground
)

var lifecyclePhaseNames = map[LifecyclePhase]string{
	PhaseInfra:      "infra",
	PhaseStorage:    "storage",
	PhaseServices:   "services",
	PhaseAgent:      "agent",
	PhaseGovernance: "governance",
	PhaseTransport:  "transport",
	PhaseBackground: "background",
}

func (p LifecyclePhase) String() string {
	if name, ok := lifecyclePhaseNames[p]; ok {
		return name
	}
	return fmt.Sprintf("phase(%d)", int(p))
}

// LifecycleModule is one unit of container wiring.
type LifecycleModule struct {
	Name      string
	Phase     LifecyclePhase
	DependsOn []string
	Register  func() error
}

// LifecycleDAG validates and runs container modules in a deterministic
// topological order: ascending phase, then dependencies, then registration order.
type LifecycleDAG struct {
	modules map[string]*LifecycleModule
	order   []string // registration order
	ran     bool
}

// NewLifecycleDAG returns an empty DAG.
func NewLifecycleDAG() *LifecycleDAG {
	return &LifecycleDAG{modules: make(map[string]*LifecycleModule)}
}

// Add registers a module. Names must be unique and non-empty, the phase must
// be known and Register must be non-nil.
func (d *LifecycleDAG) Add(m LifecycleModule) error {
	name := strings.TrimSpace(m.Name)
	if name == "" {
		return fmt.Errorf("lifecycle: module name is required")
	}
	if _, ok := lifecyclePhaseNames[m.Phase]; !ok {
		return fmt.Errorf("lifecycle: module %q has unknown phase %d", name, int(m.Phase))
	}
	if m.Register == nil {
		return fmt.Errorf("lifecycle: module %q has nil Register", name)
	}
	if _, dup := d.modules[name]; dup {
		return fmt.Errorf("lifecycle: duplicate module %q", name)
	}
	if d.ran {
		return fmt.Errorf("lifecycle: cannot add module %q after Run", name)
	}
	m.Name = name
	m.DependsOn = append([]string(nil), m.DependsOn...)
	d.modules[name] = &m
	d.order = append(d.order, name)
	return nil
}

// Order validates the graph and returns the startup order without running it.
func (d *LifecycleDAG) Order() ([]string, error) {
	regIndex := make(map[string]int, len(d.order))
	for i, name := range d.order {
		regIndex[name] = i
	}
	indegree := make(map[string]int, len(d.modules))
	dependents := make(map[string][]string, len(d.modules))
	for _, name := range d.order {
		m := d.modules[name]
		indegree[name] += 0
		for _, dep := range m.DependsOn {
			depMod, ok := d.modules[dep]
			if !ok {
				return nil, fmt.Errorf("lifecycle: module %q depends on unknown module %q", name, dep)
			}
			if dep == name {
				return nil, fmt.Errorf("lifecycle: module %q depends on itself", name)
			}
			if depMod.Phase > m.Phase {
				return nil, fmt.Errorf("lifecycle: module %q (phase %s) depends on %q in later phase %s",
					name, m.Phase, dep, depMod.Phase)
			}
			indegree[name]++
			dependents[dep] = append(dependents[dep], name)
		}
	}

	less := func(a, b string) bool {
		ma, mb := d.modules[a], d.modules[b]
		if ma.Phase != mb.Phase {
			return ma.Phase < mb.Phase
		}
		return regIndex[a] < regIndex[b]
	}
	var ready []string
	for _, name := range d.order {
		if indegree[name] == 0 {
			ready = append(ready, name)
		}
	}
	result := make([]string, 0, len(d.order))
	for len(ready) > 0 {
		sort.SliceStable(ready, func(i, j int) bool { return less(ready[i], ready[j]) })
		next := ready[0]
		ready = ready[1:]
		result = append(result, next)
		for _, child := range dependents[next] {
			indegree[child]--
			if indegree[child] == 0 {
				ready = append(ready, child)
			}
		}
	}
	if len(result) != len(d.order) {
		var stuck []string
		for _, name := range d.order {
			if indegree[name] > 0 {
				stuck = append(stuck, name)
			}
		}
		sort.Strings(stuck)
		return nil, fmt.Errorf("lifecycle: dependency cycle among modules %v", stuck)
	}
	// Phases must be non-decreasing: a dependency edge can never pull a
	// later-phase module ahead of an earlier one because edges only point
	// backwards in phase, so this is an invariant check.
	for i := 1; i < len(result); i++ {
		if d.modules[result[i]].Phase < d.modules[result[i-1]].Phase {
			return nil, fmt.Errorf("lifecycle: internal ordering error at %q", result[i])
		}
	}
	return result, nil
}

// Run validates the graph and invokes every module's Register in order. It
// stops at the first error. Run may be called once.
func (d *LifecycleDAG) Run() ([]string, error) {
	if d.ran {
		return nil, fmt.Errorf("lifecycle: Run called twice")
	}
	order, err := d.Order()
	if err != nil {
		return nil, err
	}
	d.ran = true
	for i, name := range order {
		if err := d.modules[name].Register(); err != nil {
			return order[:i], fmt.Errorf("lifecycle: module %q (phase %s) failed: %w", name, d.modules[name].Phase, err)
		}
	}
	return order, nil
}
