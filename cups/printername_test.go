// MFP - Multi-Function Printers and scanners toolkit
// CUPS Client and Server
//
// Copyright (C) 2024 and up by Egor Ivashuta (ivashuta.ega@mail.ru)
// See LICENSE for license terms and conditions
//
// CUPS printer name tests

package cups

import "testing"

func TestNextPrinterName(t *testing.T) {
	for _, test := range []struct{ name, want string }{
		{"Office", "Office-2"},
		{"Office-2", "Office-3"},
		{"HP-1018", "HP-1019"},
		{"Office-Printer-9", "Office-Printer-10"},
		{"Printer-0", "Printer-1"},
		{"Printer-009", "Printer-10"},
		{"Printer-2A", "Printer-2A-2"},
		{"Printer-", "Printer--2"},
		{"Printer-99999999999999999999", "Printer-100000000000000000000"},
	} {
		if got := NextPrinterName(test.name); got != test.want {
			t.Errorf("NextPrinterName(%q) = %q, want %q", test.name, got, test.want)
		}
	}
}
