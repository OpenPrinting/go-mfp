// MFP - Multi-Function Printers and scanners toolkit
// CUPS Client and Server
//
// Copyright (C) 2024 and up by Egor Ivashuta (ivashuta.ega@mail.ru)
// See LICENSE for license terms and conditions
//
// CUPS printer names

package cups

import (
	"math/big"
	"strings"
)

// NextPrinterName increments a trailing "-N" or appends "-2" if the
// name has no numeric suffix. It does not check whether the name is free.
func NextPrinterName(name string) string {
	i := strings.LastIndexByte(name, '-')
	if i < 0 {
		return name + "-2"
	}

	suffix := name[i+1:]
	if suffix == "" || strings.Trim(suffix, "0123456789") != "" {
		return name + "-2"
	}

	// A numeric suffix may be longer than a machine integer.
	n, _ := new(big.Int).SetString(suffix, 10)
	return name[:i+1] + n.Add(n, big.NewInt(1)).String()
}
