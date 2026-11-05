// Command x extracts archives and compressed files. See `x --help`.
package main

import (
	"src.panahifar.ir/ahp/archive-utils/internal/cli"
	"src.panahifar.ir/ahp/archive-utils/internal/extract"
)

func main() { cli.Main("x", extract.Run) }
