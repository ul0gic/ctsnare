// Does:  Resolves the version string that --version prints.
// Holds: A release build prints its linker-set version; any other build prints its module version, else "dev".

package cmd

import "runtime/debug"

// Why: GoReleaser sets this with the linker's -X flag, so it must stay a variable, not a constant.
var version = "dev"

func resolveVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return version
}
