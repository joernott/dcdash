// SPDX-License-Identifier: GPL-3.0-or-later

// Command dcdash is a dashboard for managing central data center services.
package main

import (
	"os"
	// The time zones of workflow schedules (task 27.2), also in the container image,
	// which has no zoneinfo.
	_ "time/tzdata"

	"github.com/joernott/dcdash/internal/cli"
	"github.com/joernott/dcdash/internal/server"
	"github.com/joernott/dcdash/internal/ui"
)

func main() {
	os.Exit(cli.Execute(cli.Deps{
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Server: server.Options{UI: ui.Handler(ui.Dist())},
	}))
}
