package container

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func noop() error { return nil }

func TestLifecycleDAG_OrdersByPhaseThenDepsThenRegistration(t *testing.T) {
	d := NewLifecycleDAG()
	var ran []string
	rec := func(name string) func() error { return func() error { ran = append(ran, name); return nil } }

	require.NoError(t, d.Add(LifecycleModule{Name: "handlers", Phase: PhaseTransport, DependsOn: []string{"services"}, Register: rec("handlers")}))
	require.NoError(t, d.Add(LifecycleModule{Name: "services", Phase: PhaseServices, DependsOn: []string{"repos"}, Register: rec("services")}))
	require.NoError(t, d.Add(LifecycleModule{Name: "repos-late", Phase: PhaseStorage, DependsOn: []string{"repos"}, Register: rec("repos-late")}))
	require.NoError(t, d.Add(LifecycleModule{Name: "repos", Phase: PhaseStorage, Register: rec("repos")}))
	require.NoError(t, d.Add(LifecycleModule{Name: "infra", Phase: PhaseInfra, Register: rec("infra")}))

	order, err := d.Run()
	require.NoError(t, err)
	assert.Equal(t, []string{"infra", "repos", "repos-late", "services", "handlers"}, order)
	assert.Equal(t, order, ran)

	_, err = d.Run()
	require.Error(t, err, "Run must be single-shot")
	require.Error(t, d.Add(LifecycleModule{Name: "late", Phase: PhaseBackground, Register: noop}))
}

func TestLifecycleDAG_RejectsInvalidGraphs(t *testing.T) {
	t.Run("unknown dependency", func(t *testing.T) {
		d := NewLifecycleDAG()
		require.NoError(t, d.Add(LifecycleModule{Name: "a", Phase: PhaseInfra, DependsOn: []string{"ghost"}, Register: noop}))
		_, err := d.Order()
		require.ErrorContains(t, err, "unknown module")
	})
	t.Run("dependency on later phase", func(t *testing.T) {
		d := NewLifecycleDAG()
		require.NoError(t, d.Add(LifecycleModule{Name: "infra", Phase: PhaseInfra, DependsOn: []string{"bg"}, Register: noop}))
		require.NoError(t, d.Add(LifecycleModule{Name: "bg", Phase: PhaseBackground, Register: noop}))
		_, err := d.Order()
		require.ErrorContains(t, err, "later phase")
	})
	t.Run("cycle within a phase", func(t *testing.T) {
		d := NewLifecycleDAG()
		require.NoError(t, d.Add(LifecycleModule{Name: "a", Phase: PhaseAgent, DependsOn: []string{"b"}, Register: noop}))
		require.NoError(t, d.Add(LifecycleModule{Name: "b", Phase: PhaseAgent, DependsOn: []string{"a"}, Register: noop}))
		_, err := d.Order()
		require.ErrorContains(t, err, "cycle")
	})
	t.Run("self dependency, duplicate, nil register, bad phase", func(t *testing.T) {
		d := NewLifecycleDAG()
		require.NoError(t, d.Add(LifecycleModule{Name: "self", Phase: PhaseInfra, DependsOn: []string{"self"}, Register: noop}))
		_, err := d.Order()
		require.ErrorContains(t, err, "itself")
		require.Error(t, d.Add(LifecycleModule{Name: "self", Phase: PhaseInfra, Register: noop}))
		require.Error(t, d.Add(LifecycleModule{Name: "nil", Phase: PhaseInfra}))
		require.Error(t, d.Add(LifecycleModule{Name: "bad", Phase: LifecyclePhase(99), Register: noop}))
		require.Error(t, d.Add(LifecycleModule{Name: " ", Phase: PhaseInfra, Register: noop}))
	})
}

func TestLifecycleDAG_StopsAtFirstFailure(t *testing.T) {
	d := NewLifecycleDAG()
	boom := errors.New("boom")
	ranSecond := false
	require.NoError(t, d.Add(LifecycleModule{Name: "a", Phase: PhaseInfra, Register: func() error { return boom }}))
	require.NoError(t, d.Add(LifecycleModule{Name: "b", Phase: PhaseStorage, Register: func() error { ranSecond = true; return nil }}))
	done, err := d.Run()
	require.ErrorIs(t, err, boom)
	assert.Empty(t, done)
	assert.False(t, ranSecond)
}

// TestBuildContainerModulesFormValidDAG locks the production module graph.
func TestBuildContainerModulesFormValidDAG(t *testing.T) {
	d := NewLifecycleDAG()
	for _, m := range containerModules(nil, nil) {
		require.NoError(t, d.Add(m))
	}
	order, err := d.Order()
	require.NoError(t, err)
	assert.Equal(t, []string{"infra", "storage", "services", "agent", "governance", "transport", "background"}, order)
}
