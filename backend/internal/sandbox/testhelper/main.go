// Command testhelper is the sandbox-exec helper on its own, for tests (design 7.3).
package main

import (
	"os"

	"github.com/rnair86/chitragupta/backend/internal/sandbox"
)

func main() {
	os.Exit(sandbox.Main(os.Args[1:], os.Environ(), os.Stderr))
}
