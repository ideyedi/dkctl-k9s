// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Added for dkctl: P3 injectable kubectl executable. See PATCHES.md.

package view

import (
	"os/exec"
	"sync"
)

// KubectlResolver returns the kubectl executable and arguments to prepend
// to every kubectl invocation (e.g. a host binary that embeds kubectl as a
// subcommand: bin=/path/dkctl, prefix=[kubectl]).
type KubectlResolver func() (bin string, prefix []string, err error)

var (
	kubectlMx       sync.RWMutex
	kubectlResolver KubectlResolver = lookPathKubectl
	kubectlCustom   bool
)

// lookPathKubectl is the upstream behaviour: kubectl from PATH. An ErrDot
// error (kubectl found relative to the current directory) is returned as-is
// so that callers keep rejecting it.
func lookPathKubectl() (string, []string, error) {
	bin, err := exec.LookPath("kubectl")
	return bin, nil, err
}

// SetKubectlResolver overrides how k9s locates kubectl. nil restores the
// default PATH lookup.
func SetKubectlResolver(f KubectlResolver) {
	kubectlMx.Lock()
	defer kubectlMx.Unlock()
	if f == nil {
		kubectlResolver, kubectlCustom = lookPathKubectl, false
		return
	}
	kubectlResolver, kubectlCustom = f, true
}

// resolveKubectl returns the kubectl binary, its prefix arguments and
// whether a custom resolver is installed.
func resolveKubectl() (string, []string, bool, error) {
	kubectlMx.RLock()
	f, custom := kubectlResolver, kubectlCustom
	kubectlMx.RUnlock()
	bin, prefix, err := f()
	return bin, append([]string(nil), prefix...), custom, err
}

// pluginCommand maps a plugin command: "kubectl" is replaced by the custom
// resolver's binary with its prefix arguments when a resolver is installed.
// Any other command, or kubectl without a custom resolver, is unchanged.
func pluginCommand(command string, args []string) (string, []string) {
	if command != "kubectl" {
		return command, args
	}
	bin, prefix, custom, err := resolveKubectl()
	if !custom || err != nil || bin == "" {
		return command, args
	}
	return bin, append(prefix, args...)
}
