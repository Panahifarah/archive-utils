// Command c creates archives. See `c --help`.
package main

import (
	"github.com/Panahifarah/archive-utils/internal/cli"
	"github.com/Panahifarah/archive-utils/internal/create"
)

func main() { cli.Main("c", create.Run) }
