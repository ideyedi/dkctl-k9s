// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Added for dkctl: P3/P4 tests. See PATCHES.md.

package view

import (
	"errors"
	"os/exec"
	"testing"

	"github.com/derailed/k9s/internal/client"
	"github.com/derailed/k9s/internal/config/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/cli-runtime/pkg/genericclioptions"
)

type cfgConn struct {
	client.Connection
	cfg *client.Config
}

func (c cfgConn) Config() *client.Config { return c.cfg }

func testApp(t *testing.T) *App {
	t.Helper()
	cfg := mock.NewMockConfig(t)
	flags := genericclioptions.NewConfigFlags(false)
	cfg.SetConnection(cfgConn{Connection: mock.NewMockConnection(), cfg: client.NewConfig(flags)})
	return NewApp(cfg)
}

func withResolver(t *testing.T, f KubectlResolver) {
	t.Helper()
	SetKubectlResolver(f)
	t.Cleanup(func() { SetKubectlResolver(nil) })
}

func TestPrepKubectlCustomResolver(t *testing.T) {
	withResolver(t, func() (string, []string, error) { return "/opt/dkctl", []string{"kubectl"}, nil })
	a := testApp(t)
	ctx := a.Config.K9s.ActiveContextName()

	opts := shellOpts{args: []string{"edit", "po/x", "-n", "ns"}}
	require.NoError(t, prepKubectl(a, &opts))
	assert.Equal(t, "/opt/dkctl", opts.binary)
	assert.Equal(t, []string{"kubectl", "edit", "--context", ctx, "po/x", "-n", "ns"}, opts.args)

	opts = shellOpts{args: []string{"apply", "-f", "x.yaml"}, background: true}
	require.NoError(t, prepKubectlOneShot(a, &opts))
	assert.Equal(t, "/opt/dkctl", opts.binary)
	assert.False(t, opts.background)
	assert.Equal(t, []string{"kubectl", "--context", ctx, "apply", "-f", "x.yaml"}, opts.args)
}

func TestPrepKubectlDefaultIsUpstream(t *testing.T) {
	SetKubectlResolver(nil)
	a := testApp(t)
	ctx := a.Config.K9s.ActiveContextName()
	want, err := exec.LookPath("kubectl")

	opts := shellOpts{args: []string{"edit", "po/x"}}
	perr := prepKubectl(a, &opts)
	if err != nil {
		require.Error(t, perr)
		return
	}
	require.NoError(t, perr)
	assert.Equal(t, want, opts.binary)
	assert.Equal(t, []string{"edit", "--context", ctx, "po/x"}, opts.args)
}

func TestPrepKubectlErrDotRejected(t *testing.T) {
	withResolver(t, func() (string, []string, error) { return "./kubectl", nil, exec.ErrDot })
	a := testApp(t)
	err := prepKubectl(a, &shellOpts{args: []string{"edit"}})
	require.Error(t, err)
	assert.True(t, errors.Is(err, exec.ErrDot))
	err = prepKubectlOneShot(a, &shellOpts{args: []string{"apply"}})
	assert.True(t, errors.Is(err, exec.ErrDot))
}

func TestPluginCommandMapping(t *testing.T) {
	SetKubectlResolver(nil)
	bin, args := pluginCommand("kubectl", []string{"get", "po"})
	assert.Equal(t, "kubectl", bin)
	assert.Equal(t, []string{"get", "po"}, args)

	withResolver(t, func() (string, []string, error) { return "/opt/dkctl", []string{"kubectl"}, nil })
	bin, args = pluginCommand("kubectl", []string{"get", "po"})
	assert.Equal(t, "/opt/dkctl", bin)
	assert.Equal(t, []string{"kubectl", "get", "po"}, args)

	bin, args = pluginCommand("bash", []string{"-c", "kubectl get po"})
	assert.Equal(t, "bash", bin)
	assert.Equal(t, []string{"-c", "kubectl get po"}, args)

	// The resolver's prefix slice must not be shared between calls.
	_, a1 := pluginCommand("kubectl", []string{"a"})
	_, a2 := pluginCommand("kubectl", []string{"b"})
	assert.Equal(t, []string{"kubectl", "a"}, a1)
	assert.Equal(t, []string{"kubectl", "b"}, a2)
}
