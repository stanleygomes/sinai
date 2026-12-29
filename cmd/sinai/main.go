// Command sinai gives AI agents access to databases, without passwords and
// without letting them change what nobody allowed.
package main

import (
	"os"

	"github.com/stanleygomes/sinai/internal/app"
)

// version is set when building a release.
var version = "2.0.0-dev"

func main() { os.Exit(app.Main(version, os.Args[1:])) }
