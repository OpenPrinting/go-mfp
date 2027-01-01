// MFP - Miulti-Function Printers and scanners toolkit
// The "mfp-virtual" command
//
// Copyright (C) 2027 and up by Anshu Aman
// See LICENSE for license terms and conditions
//
// WSD device description

package command

import (
	"github.com/OpenPrinting/go-mfp/discovery/wsdd"
	"github.com/OpenPrinting/go-mfp/modeling"
	"github.com/OpenPrinting/go-mfp/proto/wsd"
	"github.com/OpenPrinting/go-mfp/util/optional"
	"github.com/OpenPrinting/go-mfp/util/uuid"
)

// URL paths used by the simulated WSD device
const (
	wsdDevicePath  = "/WSDDevice" // Device metadata
	wsdScannerPath = "/WSScan"    // WS-Scan scanner
)

// wsdDevice returns the WSD device description, suitable for the
// WS-Discovery publishing, or nil, if model has no WSD scanner.
func wsdDevice(model *modeling.Model, port uint16) *wsdd.Device {
	wsdcaps := model.GetWSDScanCaps()
	if wsdcaps == nil {
		return nil
	}

	// WS-Scan capabilities contain only the scanner name. Look for
	// other identification in the eSCL capabilities.
	name := wsdcaps.ToAbstract().MakeAndModel
	manufacturer, serial := "", ""
	id := uuid.NilUUID

	if esclcaps := model.GetESCLScanCaps(); esclcaps != nil {
		manufacturer = optional.Get(esclcaps.Manufacturer)
		serial = optional.Get(esclcaps.SerialNumber)
		id = optional.Get(esclcaps.UUID)
	}

	// Use the same UUID as DNS-SD does, so clients will be able to
	// recognize the same device behind both protocols.
	if dnssddev := model.GetDNSSDDevice(); dnssddev != nil &&
		!dnssddev.UUID.IsZero() {
		id = dnssddev.UUID
	}

	// The address must not change between restarts.
	if id.IsZero() {
		id = uuid.SHA1(uuid.NameSpaceURL, "mfp-virtual:"+name)
	}

	return &wsdd.Device{
		Address: wsd.AnyURI(id.URN()),
		ThisDevice: wsd.ThisDeviceMetadata{
			FriendlyName: wsd.LocalizedStringList{{String: name}},
			SerialNumber: serial,
		},
		ThisModel: wsd.ThisModelMetadata{
			Manufacturer: wsd.LocalizedStringList{
				{String: manufacturer},
			},
			ModelName: wsd.LocalizedStringList{{String: name}},
		},
		Port:         port,
		MetadataPath: wsdDevicePath,
		Services: []wsdd.Service{
			{
				Type: wsd.ScannerServiceType,
				Path: wsdScannerPath,
				ID:   wsd.AnyURI("uri:" + id.String() + "/WSDScanner"),
			},
		},
	}
}
