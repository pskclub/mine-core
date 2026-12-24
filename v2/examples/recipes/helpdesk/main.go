// Command helpdesk is a complete small service: customers open tickets, staff
// answer them, and the owner is mailed when there is something new to read.
//
//	APP_ROLE=api     HTTP only, as many replicas as needed
//	APP_ROLE=worker  jobs and schedules, one replica
//	APP_ROLE=all     both in one process
package main

import (
	"log"

	"github.com/pskclub/mine-core/v2/examples/recipes/helpdesk/cmd"
)

func main() {
	app, err := cmd.Bootstrap()
	if err != nil {
		log.Fatalf("bootstrap: %v", err)
	}
	if err := cmd.Run(app); err != nil {
		log.Fatalf("run: %v", err)
	}
}
