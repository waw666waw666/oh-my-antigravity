package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	srcRoot := flag.String("src", "", "Repository root directory")
	dstRoot := flag.String("dst", "", "Staging output directory")
	includeSyso := flag.Bool("include-syso", false, "Copy .syso Windows resource files into cmd/main")
	flag.Parse()

	if *srcRoot == "" || *dstRoot == "" {
		fmt.Fprintln(os.Stderr, "usage: stager -src <repo-root> -dst <stage-dir> [-include-syso]")
		os.Exit(2)
	}
	if err := StageTree(*srcRoot, *dstRoot, *includeSyso); err != nil {
		fmt.Fprintf(os.Stderr, "stage failed: %v\n", err)
		os.Exit(1)
	}
}
