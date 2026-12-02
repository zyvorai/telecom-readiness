// Command telecom-readiness assesses a telco estate for migration to Zyvor
// open infrastructure.
package main

import (
	"os"

	"github.com/zyvorai/telecom-readiness/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
