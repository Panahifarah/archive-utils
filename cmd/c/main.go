// Command c creates archives. See `c --help`.
package main

import (
	"src.panahifar.ir/ahp/archive-utils/internal/cli"
	"src.panahifar.ir/ahp/archive-utils/internal/create"
)

func main() { cli.Main("c", create.Run) }
