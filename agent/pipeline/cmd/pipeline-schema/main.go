// Command pipeline-schema prints the shared JSON Schema or TypeScript types.
package main

import (
	"flag"
	"fmt"
	"github.com/hollis-labs/libs/agent/pipeline"
	"os"
)

func main() {
	format := flag.String("format", "json", "json or typescript")
	flag.Parse()
	switch *format {
	case "typescript":
		fmt.Print(pipeline.TypeScript())
	case "json":
		b, err := pipeline.SchemaJSON()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		_, _ = os.Stdout.Write(b)
	default:
		fmt.Fprintln(os.Stderr, "format must be json or typescript")
		os.Exit(2)
	}
}
