// Command codex is an App Server stdio proxy for one explicitly managed thread.
package main

import (
	"os"

	"github.com/pairtask/pairtask/internal/codexlaunch"
)

func main() {
	os.Exit(codexlaunch.Main(os.Args[1:], nil))
}
