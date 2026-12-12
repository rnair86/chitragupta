package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	httptransport "github.com/rnair86/chitragupta/backend/internal/transport/http"
)

func main() {
	outPath := flag.String("out", "", "path to write the generated OpenAPI JSON file (stdout if empty)")
	flag.Parse()

	spec, err := httptransport.OpenAPISpec()
	if err != nil {
		fmt.Fprintf(os.Stderr, "generating OpenAPI spec: %v\n", err)
		os.Exit(1)
	}

	if *outPath == "" {
		if _, err := os.Stdout.Write(spec); err != nil {
			fmt.Fprintf(os.Stderr, "writing OpenAPI spec: %v\n", err)
			os.Exit(1)
		}
		return
	}

	if err := os.MkdirAll(filepath.Dir(*outPath), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "creating output directory: %v\n", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*outPath, spec, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "writing OpenAPI spec: %v\n", err)
		os.Exit(1)
	}
}
