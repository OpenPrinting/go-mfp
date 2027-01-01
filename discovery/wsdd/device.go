// MFP - Miulti-Function Printers and scanners toolkit
// WSD device discovery
//
// Copyright (C) 2027 and up by Anshu Aman
// See LICENSE for license terms and conditions
//
// Description of the published device

package wsdd

import (
	"net"
	"net/netip"
	"net/url"
	"strconv"

	"github.com/OpenPrinting/go-mfp/proto/wsd"
)

// Device describes a WSD device to be published.
//
// The [Publisher] makes the device visible on the network and the
// [MetadataServer] tells clients where its services are.
type Device struct {
	Address      wsd.AnyURI             // Stable address ("urn:uuid:...")
	ThisDevice   wsd.ThisDeviceMetadata // Device description
	ThisModel    wsd.ThisModelMetadata  // Model description
	Port         uint16                 // HTTP port
	MetadataPath string                 // URL path of the MetadataServer
	Services     []Service              // Hosted services
}

// Service describes a single service (printer or scanner),
// hosted by the [Device].
type Service struct {
	Type wsd.Type   // Service type
	Path string     // URL path of the service
	ID   wsd.AnyURI // Service identifier
}

// types returns types of the device, as used in announces.
func (dev *Device) types() wsd.Types {
	types := wsd.Types{wsd.Device}
	for _, svc := range dev.Services {
		if !types.Contains(svc.Type) {
			types = append(types, svc.Type)
		}
	}
	return types
}

// announce returns the [wsd.Announce] for the device, reachable
// at the specified local addresses.
func (dev *Device) announce(addrs []netip.Addr) wsd.Announce {
	ann := wsd.Announce{
		EndpointReference: wsd.EndpointReference{Address: dev.Address},
		Types:             dev.types(),
		MetadataVersion:   1,
	}

	for _, addr := range addrs {
		// Zone has only local meaning, so it is not sent.
		// Receivers add their own.
		host := net.JoinHostPort(addr.WithZone("").String(),
			strconv.Itoa(int(dev.Port)))
		ann.XAddrs = append(ann.XAddrs,
			serviceURL("http", host, dev.MetadataPath))
	}

	return ann
}

// metadata returns the device metadata. The scheme and host are
// used to build URLs of the hosted services.
func (dev *Device) metadata(scheme, host string) wsd.Metadata {
	meta := wsd.Metadata{
		ThisDevice: dev.ThisDevice,
		ThisModel:  dev.ThisModel,
	}

	for _, svc := range dev.Services {
		endpoint := wsd.AnyURI(serviceURL(scheme, host, svc.Path))
		meta.Relationship.Hosted = append(meta.Relationship.Hosted,
			wsd.ServiceMetadata{
				EndpointReference: []wsd.EndpointReference{
					{Address: endpoint},
				},
				Types:     wsd.Types{svc.Type},
				ServiceID: svc.ID,
			})
	}

	return meta
}

// serviceURL returns URL string for the given scheme, host and path.
func serviceURL(scheme, host, path string) string {
	u := url.URL{Scheme: scheme, Host: host, Path: path}
	return u.String()
}
