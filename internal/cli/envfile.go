//go:build server

package cli

import (
	"fmt"
	"os"

	"github.com/joho/godotenv"
)

// defaultEnvFile is the dotenv file the server looks for in its working
// directory when neither BUDDIES_ENV_FILE nor --env-file names one
// (add-server-env-file spec "The default dotenv file is optional").
const defaultEnvFile = ".env"

// loadEnvFile applies a dotenv file to the process environment behind the
// real environment (add-server-env-file design D1/D4): godotenv owns the
// parsing (quotes, export prefixes, comments); application is a
// precedence-guarded Setenv loop — a variable the process already inherited
// keeps its value, the file only fills gaps (spec "Dotenv values never
// override the real environment").
//
// An empty path means the optional default (defaultEnvFile in the working
// directory): a missing default is a silent no-op — the zero-configuration
// loopback flow stays untouched and nothing is logged. A non-empty path is
// explicit: it MUST load, and a missing or unparsable file fails startup
// with an error naming the path (spec "An explicit dotenv file must load").
//
// Success logs the file path and the variable count through logf — never
// the values (spec "Dotenv loading keeps values out of logs": the file is
// expected to carry secrets).
func loadEnvFile(path string, logf func(format string, args ...any)) error {
	explicit := path != ""
	if !explicit {
		path = defaultEnvFile
		if _, err := os.Stat(path); err != nil {
			return nil // the optional default: absent means nothing to load
		}
	}
	vars, err := godotenv.Read(path)
	if err != nil {
		return fmt.Errorf("serve: env file %s: %w", path, err)
	}
	for key, value := range vars {
		if _, inherited := os.LookupEnv(key); inherited {
			continue
		}
		if err := os.Setenv(key, value); err != nil {
			return fmt.Errorf("serve: env file %s: set %s: %w", path, key, err)
		}
	}
	logf("serve: loaded env file %s (%d variables)", path, len(vars))
	return nil
}
