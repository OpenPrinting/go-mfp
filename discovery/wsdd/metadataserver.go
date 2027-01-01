// MFP - Miulti-Function Printers and scanners toolkit
// WSD device discovery
//
// Copyright (C) 2027 and up by Anshu Aman
// See LICENSE for license terms and conditions
//
// Metadata Exchange (MEX), the server side

package wsdd

import (
	"fmt"
	"io"
	"net/http"

	"github.com/OpenPrinting/go-mfp/proto/wsd"
	"github.com/OpenPrinting/go-mfp/transport"
	"github.com/OpenPrinting/go-mfp/util/optional"
	"github.com/OpenPrinting/go-mfp/util/uuid"
)

// MetadataServer responds to the [wsd.Get] requests with the
// metadata of the published [Device].
//
// It implements the [http.Handler] interface and must be reachable
// at the [Device.MetadataPath].
type MetadataServer struct {
	dev Device // Published device
}

// NewMetadataServer creates a new [MetadataServer].
func NewMetadataServer(dev Device) *MetadataServer {
	return &MetadataServer{dev: dev}
}

// ServeHTTP serves incoming HTTP requests.
// It implements the [http.Handler] interface.
func (srv *MetadataServer) ServeHTTP(w http.ResponseWriter,
	rq *http.Request) {

	query := transport.NewServerQuery(w, rq)
	defer query.Finish()

	// Metadata exchange uses POST only
	if query.RequestMethod() != "POST" {
		query.Reject(http.StatusMethodNotAllowed, nil)
		return
	}

	// Read and decode the request
	data, err := io.ReadAll(io.LimitReader(query.RequestBody(),
		int64(wsddMetadataGetMaxRequest)))
	if err != nil {
		query.Reject(http.StatusBadRequest, err)
		return
	}

	msg, err := wsd.DecodeMsg(data)
	if err != nil {
		query.Reject(http.StatusBadRequest, err)
		return
	}

	if msg.Header.Action != wsd.ActGet {
		err = fmt.Errorf("unexpected WSD request: %s",
			msg.Header.Action)
		query.Reject(http.StatusBadRequest, err)
		return
	}

	// Send the response.
	//
	// The client has reached us by the address it used in the
	// request, so the same address is good for other services.
	rsp := wsd.Msg{
		Header: wsd.Header{
			Action:    wsd.ActGetResponse,
			MessageID: wsd.AnyURI(uuid.Random().URN()),
			To:        optional.New(wsd.ToAnonymous),
			RelatesTo: optional.New(msg.Header.MessageID),
		},
		Body: srv.dev.metadata(query.RequestScheme(),
			query.RequestHost()),
	}

	query.ResponseHeader().Set("Content-Type",
		"application/soap+xml; charset=utf-8")
	query.WriteHeader(http.StatusOK)
	query.Write(rsp.Encode())
}
