//go:build server

package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// dotenvKeys are the throwaway variable names the loader tests write into
// their files; every test unsets whatever it applied so no state leaks
// between tests.
var dotenvKeys = []string{"BUDDIES_ENVFILE_TEST_ONE", "BUDDIES_ENVFILE_TEST_TWO"}

// unsetAll unsets the given environment variables for the test, restoring
// the prior state (present or absent) at cleanup — t.Setenv cannot unset.
func unsetAll(t *testing.T, keys ...string) {
	t.Helper()
	type saved struct {
		value string
		had   bool
	}
	previous := make(map[string]saved, len(keys))
	for _, key := range keys {
		value, had := os.LookupEnv(key)
		previous[key] = saved{value: value, had: had}
		require.NoError(t, os.Unsetenv(key))
	}
	t.Cleanup(func() {
		for key, was := range previous {
			if !was.had {
				require.NoError(t, os.Unsetenv(key))
				continue
			}
			require.NoError(t, os.Setenv(key, was.value))
		}
	})
}

// writeDotenv writes a dotenv file with the given lines and returns its path.
func writeDotenv(t *testing.T, dir string, lines ...string) string {
	t.Helper()
	path := filepath.Join(dir, ".env")
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600))
	return path
}

// captureLogf returns a logf sink collecting the formatted lines, so the
// assertions can read what the loader logged (values must never be among it).
func captureLogf() (func(string, ...any), *[]string) {
	lines := &[]string{}
	return func(format string, args ...any) {
		*lines = append(*lines, fmt.Sprintf(format, args...))
	}, lines
}

// TestLoadEnvFile_AppliesVariablesTheEnvironmentLacks pins the base apply:
// every file variable the process did not inherit lands in the environment.
func TestLoadEnvFile_AppliesVariablesTheEnvironmentLacks(t *testing.T) {
	unsetAll(t, dotenvKeys...)
	dir := t.TempDir()
	path := writeDotenv(t, dir,
		"BUDDIES_ENVFILE_TEST_ONE=first",
		"BUDDIES_ENVFILE_TEST_TWO=second",
	)

	logf, lines := captureLogf()
	require.NoError(t, loadEnvFile(path, logf))

	assert.Equal(t, "first", os.Getenv("BUDDIES_ENVFILE_TEST_ONE"))
	assert.Equal(t, "second", os.Getenv("BUDDIES_ENVFILE_TEST_TWO"))
	require.Len(t, *lines, 1)
	assert.Contains(t, (*lines)[0], path)
}

// TestLoadEnvFile_InheritedVariablesSurvive pins the precedence contract:
// a variable the process inherited keeps its value; the file only fills
// gaps (spec "Dotenv values never override the real environment").
func TestLoadEnvFile_InheritedVariablesSurvive(t *testing.T) {
	unsetAll(t, dotenvKeys...)
	t.Setenv("BUDDIES_ENVFILE_TEST_ONE", "real")
	path := writeDotenv(t, t.TempDir(),
		"BUDDIES_ENVFILE_TEST_ONE=file",
		"BUDDIES_ENVFILE_TEST_TWO=file",
	)

	logf, _ := captureLogf()
	require.NoError(t, loadEnvFile(path, logf))

	assert.Equal(t, "real", os.Getenv("BUDDIES_ENVFILE_TEST_ONE"), "inherited value must survive")
	assert.Equal(t, "file", os.Getenv("BUDDIES_ENVFILE_TEST_TWO"), "the unset sibling must be applied")
}

// TestLoadEnvFile_MissingDefaultIsSilentNoOp pins the optional default
// (spec "The default dotenv file is optional"): no file, no error, nothing
// logged — the zero-configuration loopback flow stays untouched.
func TestLoadEnvFile_MissingDefaultIsSilentNoOp(t *testing.T) {
	t.Chdir(t.TempDir()) // no .env in here

	logf, lines := captureLogf()
	require.NoError(t, loadEnvFile("", logf))

	assert.Empty(t, *lines, "a missing default must not log")
}

// TestLoadEnvFile_DefaultFileApplies pins the default-location load: a
// .env in the working directory applies when no explicit path is configured.
func TestLoadEnvFile_DefaultFileApplies(t *testing.T) {
	unsetAll(t, dotenvKeys...)
	dir := t.TempDir()
	writeDotenv(t, dir, "BUDDIES_ENVFILE_TEST_ONE=fromdefault")
	t.Chdir(dir)

	logf, lines := captureLogf()
	require.NoError(t, loadEnvFile("", logf))

	assert.Equal(t, "fromdefault", os.Getenv("BUDDIES_ENVFILE_TEST_ONE"))
	require.Len(t, *lines, 1)
	assert.Contains(t, (*lines)[0], defaultEnvFile)
}

// TestLoadEnvFile_ExplicitMissingFailsNamingPath pins the fail-fast: an
// explicit path that cannot be read errors with the path named (spec "An
// explicit dotenv file must load").
func TestLoadEnvFile_ExplicitMissingFailsNamingPath(t *testing.T) {
	absent := filepath.Join(t.TempDir(), "absent.env")

	logf, _ := captureLogf()
	err := loadEnvFile(absent, logf)

	require.Error(t, err)
	assert.Contains(t, err.Error(), absent)
}

// TestLoadEnvFile_ExplicitDefaultNameStillFails pins the explicit/default
// distinction: an explicit ".env" is not demoted to the optional default —
// with the file missing it still fails startup.
func TestLoadEnvFile_ExplicitDefaultNameStillFails(t *testing.T) {
	t.Chdir(t.TempDir()) // no .env in here

	logf, _ := captureLogf()
	err := loadEnvFile(defaultEnvFile, logf)

	require.Error(t, err)
	assert.Contains(t, err.Error(), defaultEnvFile)
}

// TestLoadEnvFile_ParseSanity pins the parse surface the library owns:
// export prefixes, quoted values, and comment lines all land as expected.
func TestLoadEnvFile_ParseSanity(t *testing.T) {
	unsetAll(t, dotenvKeys...)
	path := writeDotenv(t, t.TempDir(),
		"# a full-line comment",
		"export BUDDIES_ENVFILE_TEST_ONE=bare",
		`BUDDIES_ENVFILE_TEST_TWO="two words"`,
	)

	logf, _ := captureLogf()
	require.NoError(t, loadEnvFile(path, logf))

	assert.Equal(t, "bare", os.Getenv("BUDDIES_ENVFILE_TEST_ONE"))
	assert.Equal(t, "two words", os.Getenv("BUDDIES_ENVFILE_TEST_TWO"))
}

// TestLoadEnvFile_LogNeverCarriesValues pins the secrecy rule (spec
// "Dotenv loading keeps values out of logs"): the success line names the
// path and the variable count, never a value.
func TestLoadEnvFile_LogNeverCarriesValues(t *testing.T) {
	unsetAll(t, dotenvKeys...)
	dir := t.TempDir()
	path := writeDotenv(t, dir, "BUDDIES_ENVFILE_TEST_ONE=s3cret-value")

	logf, lines := captureLogf()
	require.NoError(t, loadEnvFile(path, logf))

	require.Len(t, *lines, 1)
	assert.Contains(t, (*lines)[0], path)
	assert.NotContains(t, (*lines)[0], "s3cret-value")
}

// setTestArgv installs the given argv for the test (ParseServerOptions reads
// the global os.Args), restoring the original at cleanup.
func setTestArgv(t *testing.T, argv ...string) {
	t.Helper()
	original := os.Args
	os.Args = argv
	t.Cleanup(func() { os.Args = original })
}

// parsedEnvFileDir builds a directory holding a .env that sets the test
// address and token, and makes it the working directory, so precedence
// tests can watch opts resolve.
func parsedEnvFileDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeDotenv(t, dir,
		"BUDDIES_ADDR=127.0.0.1:7001",
		"BUDDIES_TOKEN=filetoken",
	)
	t.Chdir(dir)
	return dir
}

// serverArgv is a minimal server invocation (the scan only reads what
// follows the "--" separator).
func serverArgv(extra ...string) []string {
	return append([]string{"buddies-server", "serve", "--"}, extra...)
}

// TestParseServerOptions_DotenvFillsGapsBehindEnvironment pins the two
// lower layers end-to-end: the file's values resolve when nothing else
// supplies them, and the OS environment wins over the file.
func TestParseServerOptions_DotenvFillsGapsBehindEnvironment(t *testing.T) {
	unsetAll(t, "BUDDIES_ADDR", "BUDDIES_TOKEN")
	parsedEnvFileDir(t)

	setTestArgv(t, serverArgv()...)
	opts, err := ParseServerOptions()
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:7001", opts.Addr, "the file supplies the unset address")
	assert.Equal(t, "filetoken", opts.Token, "the file supplies the unset token")

	t.Setenv("BUDDIES_ADDR", "127.0.0.1:7002")
	opts, err = ParseServerOptions()
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:7002", opts.Addr, "the environment beats the file")
	assert.Equal(t, "filetoken", opts.Token, "the file still fills the gap it owns")
}

// TestParseServerOptions_FlagOverridesBothLayers pins the top layer: an
// explicit flag beats the environment and the file alike.
func TestParseServerOptions_FlagOverridesBothLayers(t *testing.T) {
	unsetAll(t, "BUDDIES_ADDR", "BUDDIES_TOKEN")
	parsedEnvFileDir(t)
	t.Setenv("BUDDIES_ADDR", "127.0.0.1:7002")

	setTestArgv(t, serverArgv("--addr", "127.0.0.1:7003")...)
	opts, err := ParseServerOptions()
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:7003", opts.Addr, "the flag beats environment and file")
	assert.Equal(t, "filetoken", opts.Token, "untouched layers resolve normally")
}

// TestParseServerOptions_EnvFileFlagSelectsFile pins the explicit path:
// the named file loads (both argv forms) and replaces the default location.
func TestParseServerOptions_EnvFileFlagSelectsFile(t *testing.T) {
	unsetAll(t, "BUDDIES_ADDR", "BUDDIES_TOKEN")
	defaultDir := t.TempDir()
	writeDotenv(t, defaultDir, "BUDDIES_TOKEN=fromdefault")
	t.Chdir(defaultDir)
	explicit := filepath.Join(t.TempDir(), "prod.env")
	require.NoError(t, os.WriteFile(explicit, []byte("BUDDIES_ADDR=127.0.0.1:7004\n"), 0o600))

	setTestArgv(t, serverArgv("--env-file", explicit)...)
	opts, err := ParseServerOptions()
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:7004", opts.Addr, "the explicit file's value resolves")
	assert.Empty(t, opts.Token, "the default location is ignored, not merged")

	attached := serverArgv("--env-file=" + explicit)
	setTestArgv(t, attached...)
	opts, err = ParseServerOptions()
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:7004", opts.Addr, "the --env-file=path form selects the same file")
}

// TestParseServerOptions_EnvFileEnvVarForm pins the environment form:
// BUDDIES_ENV_FILE selects the file, and an explicit flag overrides it.
func TestParseServerOptions_EnvFileEnvVarForm(t *testing.T) {
	unsetAll(t, "BUDDIES_ADDR", "BUDDIES_TOKEN")
	t.Chdir(t.TempDir())
	envSelected := filepath.Join(t.TempDir(), "a.env")
	require.NoError(t, os.WriteFile(envSelected, []byte("BUDDIES_ADDR=127.0.0.1:7005\n"), 0o600))
	flagSelected := filepath.Join(t.TempDir(), "b.env")
	require.NoError(t, os.WriteFile(flagSelected, []byte("BUDDIES_ADDR=127.0.0.1:7006\n"), 0o600))

	t.Setenv("BUDDIES_ENV_FILE", envSelected)
	setTestArgv(t, serverArgv()...)
	opts, err := ParseServerOptions()
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:7005", opts.Addr, "the environment form selects the file")

	setTestArgv(t, serverArgv("--env-file="+flagSelected)...)
	unsetAll(t, "BUDDIES_ADDR") // the first leg's file value must not read as inherited here
	opts, err = ParseServerOptions()
	require.NoError(t, err)
	assert.Equal(t, "127.0.0.1:7006", opts.Addr, "the flag beats the BUDDIES_ENV_FILE form")
}

// TestParseServerOptions_ExplicitMissingFailsStartup pins the startup
// failure: a missing explicit file errors naming the path and the options
// come back zero (the runner propagates the error, so nothing serves).
func TestParseServerOptions_ExplicitMissingFailsStartup(t *testing.T) {
	unsetAll(t, "BUDDIES_ADDR", "BUDDIES_TOKEN")
	t.Chdir(t.TempDir())
	absent := filepath.Join(t.TempDir(), "absent.env")

	setTestArgv(t, serverArgv("--env-file", absent)...)
	opts, err := ParseServerOptions()
	require.Error(t, err)
	assert.Contains(t, err.Error(), absent)
	assert.Empty(t, opts.Addr)
	assert.Empty(t, opts.Token)
}
