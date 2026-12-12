// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Added for dkctl: P1 tests. See PATCHES.md.

package cmd

import (
	"os"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
)

// ExecuteArgs must never fall back to os.Args: with nil or empty args k9s
// runs with no arguments even when os.Args holds flags k9s does not know.
func TestExecuteArgsIgnoresOSArgs(t *testing.T) {
	savedArgs, savedRun, savedUse := os.Args, rootCmd.RunE, rootCmd.Use
	t.Cleanup(func() {
		os.Args, rootCmd.RunE, rootCmd.Use = savedArgs, savedRun, savedUse
		rootCmd.SetArgs(nil)
	})
	os.Args = []string{"dkctl", "tui", "--dkctl-only-flag", "--home", "/x"}

	var got []string
	called := 0
	rootCmd.RunE = func(_ *cobra.Command, args []string) error {
		called++
		got = args
		return nil
	}
	for _, args := range [][]string{nil, {}} {
		got = []string{"sentinel"}
		assert.NoError(t, ExecuteArgs("dkctl tui", args))
		assert.Empty(t, got)
		assert.Equal(t, "dkctl tui", rootCmd.Use)
	}
	assert.Equal(t, 2, called)
}

func TestExecuteArgsReturnsErrors(t *testing.T) {
	savedUse := rootCmd.Use
	t.Cleanup(func() { rootCmd.Use = savedUse; rootCmd.SetArgs(nil) })
	assert.Error(t, ExecuteArgs("dkctl tui", []string{"--definitely-not-a-flag"}))
}

func TestValidateConfig(t *testing.T) {
	assert.NoError(t, ValidateConfig("aliases", []byte("aliases:\n  pp: v1/pods\n")))
	assert.Error(t, ValidateConfig("aliases", []byte("aliases:\n  pp: v1/pods\nbogus: true\n")))
	assert.NoError(t, ValidateConfig("config", []byte("k9s:\n  skipLatestRevCheck: true\n  imageScans:\n    enable: false\n")))
	assert.Error(t, ValidateConfig("config", []byte("k9s:\n  notAKey: 1\n")))
	assert.NoError(t, ValidateConfig("context", []byte("k9s:\n  skin: dkctl-rw\n")))
	assert.NoError(t, ValidateConfig("plugins", []byte("plugins:\n  x:\n    shortCut: Shift-X\n    description: x\n    scopes: [pods]\n    command: kubectl\n    args: [get, pods]\n")))
	assert.Error(t, ValidateConfig("nope", []byte("{}")))
}
