// Command mediumroster writes offline five-on-five battle reports to stdout.
package main

import (
	"encoding/json"
	"log"
	"os"

	"taf-server/internal/mediumroster"
)

func main() {
	report, err := mediumroster.Preview()
	if err != nil {
		log.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		log.Fatal(err)
	}
}
