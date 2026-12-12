// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s
// Added for dkctl: P2 tests. See PATCHES.md.

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/derailed/k9s/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/klog/v2"
)

func TestLogFileFlagDefaultIsEmpty(t *testing.T) {
	f := rootCmd.Flags().Lookup("logFile")
	require.NotNil(t, f)
	assert.Empty(t, f.DefValue)
}

func TestSetupLoggingWritesToLogFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(config.K9sEnvLogsDir, dir)
	logFile := filepath.Join(dir, "custom.log")
	require.NoError(t, SetupLogging([]string{"-c", "pods", "--logFile=" + logFile}))
	klog.Error("dkctl-p2-marker")
	klog.Flush()
	bb, err := os.ReadFile(logFile)
	require.NoError(t, err)
	assert.True(t, strings.Contains(string(bb), "dkctl-p2-marker"))

}

func TestLogFileFromArgs(t *testing.T) {
	assert.Equal(t, "a.log", logFileFromArgs([]string{"-c", "po", "--logFile", "a.log"}))
	assert.Equal(t, "b.log", logFileFromArgs([]string{"--logFile=b.log"}))
	assert.Empty(t, logFileFromArgs([]string{"--logFile"}))
	assert.Empty(t, logFileFromArgs([]string{"--", "--logFile", "x"}))
	assert.Empty(t, logFileFromArgs(nil))
}
