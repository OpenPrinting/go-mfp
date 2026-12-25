// MFP - Multi-Function Printers and scanners toolkit
// The "mfp-cups" command
//
// Copyright (C) 2024 and up by Egor Ivashuta (ivashuta.ega@mail.ru)
// See LICENSE for license terms and conditions
//
// The "save-printer" command.

package command

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/OpenPrinting/go-mfp/argv"
	"github.com/OpenPrinting/go-mfp/cups"
	"github.com/OpenPrinting/go-mfp/log"
	"github.com/OpenPrinting/go-mfp/proto/ipp"
	"github.com/OpenPrinting/go-mfp/util/optional"
)

// cmdSavePrinter defines the "save-printer" sub-command.
var cmdSavePrinter = argv.Command{
	Name:    "save-printer",
	Help:    "Save one or all print queues and their PPD files",
	Handler: cmdSavePrinterHandler,
	Options: []argv.Option{
		{
			Name:      "--all",
			Help:      "Save all printers listed by CUPS",
			Conflicts: []string{optPrinter.Name},
			Singleton: true,
		},
		optFile,
		optPrinter,
		argv.HelpOption,
	},
}

func cmdSavePrinterHandler(ctx context.Context, inv *argv.Invocation) error {
	clnt := cups.NewClient(optCUPSURL, nil)
	clnt.SetDecoderOptions(&ipp.DecoderOptions{KeepTrying: true})

	var uris []string
	if inv.Flag("--all") {
		printers, err := clnt.CUPSGetPrinters(ctx, nil, []string{"printer-name", "printer-type"})
		if err != nil {
			return err
		}
		for _, printer := range printers {
			if optional.Get(printer.PrinterType)&ipp.EnPrinterClass != 0 {
				continue
			}
			if printer.PrinterName == nil {
				return fmt.Errorf("missing printer-name in CUPS-Get-Printers response")
			}
			uris = append(uris, clnt.PrinterURI(*printer.PrinterName))
		}
		if len(uris) == 0 {
			return fmt.Errorf("CUPS returned no printers to save")
		}
	} else {
		if len(inv.Values(optPrinter.Name)) != 1 || inv.GetString(optPrinter.Name) == "" {
			return fmt.Errorf("specify either --printer once or --all")
		}
		uris = append(uris, optPrinterGet(inv))
	}

	var configs []*ipp.CUPSPrinterConfiguration
	for _, uri := range uris {
		config, err := clnt.GetCUPSPrinterConfiguration(ctx, uri)
		if err != nil {
			return fmt.Errorf("save %q: %w", uri, err)
		}
		if warnings := config.Errors(); len(warnings) != 0 {
			log.Warning(ctx, "%s: %d IPP decoding warnings, some attributes may be missing (use -v for details)", uri, len(warnings))
			for _, warning := range warnings {
				log.Verbose(ctx, "%s", warning)
			}
		}
		configs = append(configs, config)
	}

	return savePrinterFile(inv.GetString(optFile.Name), configs)
}

// savePrinterFile replaces the previous backup only after a successful write.
func savePrinterFile(path string, configs []*ipp.CUPSPrinterConfiguration) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".mfp-cups-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())

	err = ipp.WriteCUPSPrinterConfigurations(f, configs)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
