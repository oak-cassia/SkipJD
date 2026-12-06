package cmdutil

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadEnvFilesFallsBackToSkipjdHomeAndRespectsPrecedence(t *testing.T) {
	workDir := t.TempDir()
	homeDir := t.TempDir()

	require.NoError(t, os.WriteFile(filepath.Join(homeDir, ".env"), []byte(
		"SKIPJD_TEST_HOME_ONLY=from-home\nSKIPJD_TEST_SHARED=from-home\nSKIPJD_TEST_PROC=from-home\n",
	), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(workDir, ".env"), []byte(
		"SKIPJD_TEST_SHARED=from-cwd\nSKIPJD_TEST_PROC=from-cwd\n",
	), 0o600))

	t.Setenv("SKIPJD_HOME", homeDir)
	t.Setenv("SKIPJD_TEST_PROC", "from-proc")
	t.Cleanup(func() {
		_ = os.Unsetenv("SKIPJD_TEST_HOME_ONLY")
		_ = os.Unsetenv("SKIPJD_TEST_SHARED")
	})

	origWD, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(workDir))
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	LoadEnvFiles()

	assert.Equal(t, "from-home", os.Getenv("SKIPJD_TEST_HOME_ONLY"))
	assert.Equal(t, "from-cwd", os.Getenv("SKIPJD_TEST_SHARED"))
	assert.Equal(t, "from-proc", os.Getenv("SKIPJD_TEST_PROC"))
}
