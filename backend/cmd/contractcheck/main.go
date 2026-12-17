package main

import (
	"backend/common/contracts"
	"encoding/json"
	"flag"
	"log"
	"os"
)

func main() {
	root := flag.String("root", ".", "backend source directory")
	flag.Parse()
	report, err := contracts.Check(*root)
	if err != nil {
		log.Fatal(err)
	}
	json.NewEncoder(os.Stdout).Encode(report)
	if len(report.Missing) > 0 {
		os.Exit(2)
	}
}
