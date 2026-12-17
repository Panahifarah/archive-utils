// Command x extracts archives and compressed files. See `x --help`.
package main

import (
	"github.com/Panahifarah/archive-utils/internal/cli"
	"github.com/Panahifarah/archive-utils/internal/extract"
)

func main() { cli.Main("x", extract.Run) }
