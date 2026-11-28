package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"

	"backend/internal/server"
)

func main() {
	out := flag.String("out", "openapi.json", "path to write the OpenAPI document")
	flag.Parse()

	_, api := server.New()
	data, err := json.MarshalIndent(api.OpenAPI(), "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote %s", *out)
}
