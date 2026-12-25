// MFP - Miulti-Function Printers and scanners toolkit
// The "mfp-cups" command
//
// Copyright (C) 2024 and up by Alexander Pevzner (pzz@apevzner.com)
// See LICENSE for license terms and conditions
//
// Command description.

package command

import (
	"context"
	"fmt"

	"github.com/OpenPrinting/go-mfp/argv"
	"github.com/OpenPrinting/go-mfp/cups"
	"github.com/OpenPrinting/go-mfp/internal/env"
	"github.com/OpenPrinting/go-mfp/log"
	"github.com/OpenPrinting/go-mfp/transport"
)

// Command is the 'mfp-cups' command description
var Command = argv.Command{
	Name: "mfp-cups",
	Help: "CUPS client",
	Options: []argv.Option{
		argv.Option{
			Name:    "-u",
			Aliases: []string{"--cups"},
			Help: "CUPS server address or URL\n" +
				fmt.Sprintf("default: %q", cups.DefaultUNIXURL),
			Validate: transport.ValidateAddr,
		},
		argv.Option{
			Name:    "-d",
			Aliases: []string{"--debug"},
			Help:    "Enable debug output",
		},
		argv.Option{
			Name:    "-v",
			Aliases: []string{"--verbose"},
			Help:    "Verbose logging (-vv for very verbose)",
		},
		argv.HelpOption,
	},
	SubCommands: []argv.Command{
		cmdDefaultPrinter,
		cmdDeletePrinter,
		cmdDetectPrinters,
		cmdDisablePrinter,
		cmdEnablePrinter,
		cmdGetPPD,
		cmdListPrinters,
		cmdListPPDs,
		cmdRestorePrinter,
		cmdSavePrinter,
		argv.HelpCommand,
	},
	Handler: cmdCupsHandler,
}

// cmdCupsHandler is the top-level handler for the 'cups' command.
func cmdCupsHandler(ctx context.Context, inv *argv.Invocation) error {
	// Setup logging
	level := log.LevelInfo
	switch {
	case len(inv.Values("-v")) > 1:
		level = log.LevelTrace
	case len(inv.Values("-v")) > 0:
		level = log.LevelVerbose
	case inv.Flag("-d"):
		level = log.LevelDebug
	}

	logger := log.NewLogger(level, log.Console)
	ctx = log.NewContext(ctx, logger)

	// Setup pager
	pager := env.NewPager()
	pager.Redirect()
	defer pager.Close()

	// Save CUPS URL
	if addr, ok := inv.Get("-u"); ok {
		optCUPSURL = transport.MustParseAddr(addr, "ipp://localhost/")
	}

	log.Info(ctx, "CUPS: %s", optCUPSURL)

	// Execute subcommand
	return argv.DefaultHandler(ctx, inv)
}
