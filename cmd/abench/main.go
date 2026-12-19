package main

import (
	"fmt"
	"os"
)

const version = "0.0.1-dev"

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "-v") {
		fmt.Printf("abench %s\n", version)
		return
	}
	fmt.Println("agent-bench (abench) — Local AI Engineering Workbench")
	fmt.Println("Status: repository initialized; prototypes available in docs/prototypes/")
}
