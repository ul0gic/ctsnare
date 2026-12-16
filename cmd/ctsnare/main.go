// Does:  Runs the ctsnare command tree as the process entry point.
// Holds: A returned command error becomes exit status 1 and is not printed a second time here.

package main

import (
	"os"

	"github.com/ul0gic/ctsnare/internal/cmd"
)

func main() {
	if err := cmd.Execute(); err != nil {
		os.Exit(1)
	}
}
