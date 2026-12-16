/*
Copyright (c) 2018 - 2026 PhotoPrism UG. All rights reserved.

	This program is free software: you can redistribute it and/or modify
	it under Version 3 of the GNU Affero General Public License (the "AGPL"):
	<https://docs.photoprism.app/license/agpl>

	This program is distributed in the hope that it will be useful,
	but WITHOUT ANY WARRANTY; without even the implied warranty of
	MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
	GNU Affero General Public License for more details.

	The AGPL is supplemented by our Trademark and Brand Guidelines,
	which describe how our Brand Assets may be used:
	<https://www.photoprism.app/trademark/>

Feel free to send an email to hello@photoprism.app if you have questions,
want to support our work, or just want to say hello.

Additional information can be found in our Developer Guide:
<https://docs.photoprism.app/developer-guide/>
*/
package main

import (
	"fmt"
	"os"

	// Embeds the IANA time zone database, which Go uses only for zones the system does not provide.
	_ "time/tzdata"

	"github.com/urfave/cli/v2"

	"github.com/photoprism/photoprism/internal/commands"
	"github.com/photoprism/photoprism/internal/config"
	"github.com/photoprism/photoprism/internal/event"
	"github.com/photoprism/photoprism/pkg/clean"
)

var version = "development"

const appName = "PhotoPrism"
const appAbout = "PhotoPrism®"
const appEdition = "ce"
const appDescription = "PhotoPrism® is an AI-Powered Photos App for the Decentralized Web." +
	" It makes use of the latest technologies to tag and find pictures automatically without getting in your way." +
	" You can run it at home, on a private server, or in the cloud."
const appCopyright = "(c) 2018-2026 PhotoPrism UG. All rights reserved."

// Metadata contains build specific information.
var Metadata = map[string]any{
	"Name":        appName,
	"About":       appAbout,
	"Edition":     appEdition,
	"Description": appDescription,
	"Version":     version,
}

func main() {
	defer func() {
		if r := recover(); r != nil {
			event.LogPanic(r)
			os.Exit(1)
		}
	}()

	app := cli.NewApp()
	app.Usage = appAbout
	app.Description = appDescription
	app.Version = version
	app.Copyright = appCopyright
	app.EnableBashCompletion = true
	app.Flags = config.Flags.Cli()
	app.Commands = commands.PhotoPrism
	app.Metadata = Metadata
	app.ExitErrHandler = commands.HandleExitErr
	app.Before = commands.WarnLateOptions

	// HandleExitErr prints and exits with the code of a cli.Exit(...) error before
	// app.Run returns, so other errors, including wrapped ones, reach this point.
	if err := app.Run(os.Args); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, clean.DisplayLines(fmt.Sprint(err)))
		os.Exit(commands.ExitCode(err)) //nolint:gocritic // the deferred recover only handles panics
	}
}
