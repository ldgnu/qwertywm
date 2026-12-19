package helper

import "fmt"

// RunSessionRestoreCLI is replaced by the real implementation in phase 4.
var RunSessionRestoreCLI = func(args []string) int {
	fmt.Println("session restore not implemented yet")
	return 1
}
