// MFP - Multi-Function Printers and scanners toolkit
// The "mfp-cups" command
//
// Copyright (C) 2024 and up by Egor Ivashuta (ivashuta.ega@mail.ru)
// See LICENSE for license terms and conditions
//
// The "restore-printer" command.

package command

import (
	"context"
	"fmt"
	"os"

	"github.com/OpenPrinting/go-mfp/argv"
	"github.com/OpenPrinting/go-mfp/cups"
	"github.com/OpenPrinting/go-mfp/log"
	"github.com/OpenPrinting/go-mfp/proto/ipp"
	"github.com/OpenPrinting/go-mfp/util/optional"
)

var printerConflictModes = []string{"error", "overwrite", "rename"}

// cmdRestorePrinter defines the "restore-printer" sub-command.
var cmdRestorePrinter = argv.Command{
	Name:    "restore-printer",
	Help:    "Restore print queues and their PPD files",
	Handler: cmdRestorePrinterHandler,
	Options: []argv.Option{
		optFile,
		{
			Name:      "--on-conflict",
			Help:      "If a queue exists, fail (default), update it or choose a free name",
			HelpArg:   "error|overwrite|rename",
			Validate:  argv.ValidateStrings(printerConflictModes),
			Complete:  argv.CompleteStrings(printerConflictModes),
			Singleton: true,
		},
		argv.HelpOption,
	},
}

func cmdRestorePrinterHandler(ctx context.Context, inv *argv.Invocation) error {
	file, err := os.Open(inv.GetString(optFile.Name))
	if err != nil {
		return err
	}
	defer file.Close()

	configs, err := ipp.ReadCUPSPrinterConfigurations(file)
	if err != nil {
		return fmt.Errorf("%s: %w", file.Name(), err)
	}

	clnt := cups.NewClient(optCUPSURL, nil)
	mode := inv.GetString("--on-conflict")
	for _, config := range configs {
		original := *config.PrinterName
		name := original
		if mode != "overwrite" {
			name, err = clnt.UniquePrinterName(ctx, original)
			if err != nil {
				return err
			}
			if name != original && mode != "rename" {
				return fmt.Errorf("printer %q already exists, use --on-conflict=overwrite or --on-conflict=rename", original)
			}
		}

		config.PrinterName = optional.New(name)
		if err := clnt.CUPSAddModifyPrinter(ctx, clnt.PrinterURI(name), config); err != nil {
			return fmt.Errorf("restore %q: %w", name, err)
		}
		if name != original {
			log.Info(ctx, "Restored %q as %q", original, name)
		}
	}
	return nil
}
