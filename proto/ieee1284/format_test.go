// MFP - Miulti-Function Printers and scanners toolkit
// IEEE 1284 definitions
//
// Copyright (C) 2024 and up by Mohammad Arman(officialmdarman@gmail.com)
// See LICENSE for license terms and conditions
//
// Document format detection tests

package ieee1284

import (
	"testing"

	"github.com/OpenPrinting/go-mfp/imgconv"
)

func TestDetectFormatByMagic(t *testing.T) {
	tests := []struct {
		name   string
		data   []byte
		expect string
	}{
		{"PostScript", []byte("%!PS-Adobe-3.0\n"), imgconv.MIMETypePostScript},
		{"PDF", []byte("%PDF-1.4\n"), imgconv.MIMETypePDF},
		{"PCL-XL", []byte(") HP-PCL XL;2;0\n"), imgconv.MIMETypePCLXL},
		{"PCL5 ESC-E", []byte{0x1b, 'E'}, imgconv.MIMETypePCL},
		{"PCL5 ESC-command", []byte{0x1b, '&', 'l', '1', 'O'}, imgconv.MIMETypePCL},
		{"PWG Raster", []byte("RaS2PwgRaster\x00\x00\x00"), imgconv.MIMETypePWGRaster},
		{"CUPS Raster", []byte("RaS2\x00\x00\x00\x00"), ""},
		{"URF", []byte("UNIRAST\x00\x00\x00\x00\x01"), imgconv.MIMETypeURF},
		{"Text like BMP", []byte("BMW service report\n"), ""},
		{"JPEG", []byte{0xff, 0xd8, 0xff, 0xe0}, ""},
		{"Unknown", []byte("Hello, World!"), ""},
		{"Empty", []byte{}, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectFormatByMagic(tt.data)
			if got != tt.expect {
				t.Errorf("detectFormatByMagic(%q) = %q, want %q",
					tt.data, got, tt.expect)
			}
		})
	}
}

func TestDetectFormatByLanguage(t *testing.T) {
	tests := []struct {
		lang   string
		expect string
	}{
		{"POSTSCRIPT", imgconv.MIMETypePostScript},
		{"postscript", imgconv.MIMETypePostScript},
		{"PostScript", imgconv.MIMETypePostScript},
		{"PDF", imgconv.MIMETypePDF},
		{"pdf", imgconv.MIMETypePDF},
		{"PCL", imgconv.MIMETypePCL},
		{"pcl", imgconv.MIMETypePCL},
		{"PCLXL", imgconv.MIMETypePCLXL},
		{"pclxl", imgconv.MIMETypePCLXL},
		{"UNKNOWN", ""},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.lang, func(t *testing.T) {
			got := detectFormatByLanguage(tt.lang)
			if got != tt.expect {
				t.Errorf("detectFormatByLanguage(%q) = %q, want %q",
					tt.lang, got, tt.expect)
			}
		})
	}
}
