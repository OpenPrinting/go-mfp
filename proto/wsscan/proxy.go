// MFP - Multi-Function Printers and scanners toolkit
// WS-Scan core protocol
//
// Copyright (C) 2027 and up by Anshu Aman
// See LICENSE for license terms and conditions
//
// WS-Scan Proxy

package wsscan

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"

	"github.com/OpenPrinting/go-mfp/log"
	"github.com/OpenPrinting/go-mfp/log/trace"
	"github.com/OpenPrinting/go-mfp/transport"
	"github.com/OpenPrinting/go-mfp/util/generic"
	"github.com/OpenPrinting/go-mfp/util/xmldoc"
)

// Proxy is the forwarding WS-Scan proxy.
//
// It implements the [http.Handler] interface for the WS-Scan requests,
// forwards them to the destination and sends responses in the reverse
// direction.
//
// The only thing it changes is the destination address (wsa:To) in the
// request header. Everything else, including SOAP faults and vendor
// extensions, is passed in both directions byte by byte, so the client
// sees exactly what the device has sent.
type Proxy struct {
	localPath string            // Path portion of the local URL
	remoteURL *url.URL          // Remote URL
	clnt      *transport.Client // HTTP client part of proxy
}

// NewProxy creates the new [Proxy].
func NewProxy(localPath string, remoteURL *url.URL) *Proxy {
	return &Proxy{
		localPath: transport.CleanURLPath(localPath),
		remoteURL: transport.URLClone(remoteURL),
		clnt:      transport.NewClient(nil),
	}
}

// ServeHTTP handles incoming HTTP requests.
// It implements [http.Handler] interface.
func (proxy *Proxy) ServeHTTP(w http.ResponseWriter, rq *http.Request) {
	query := transport.NewServerQuery(w, rq)
	defer query.Finish()

	ctx := query.RequestContext()

	// WS-Scan uses POST only
	if query.RequestMethod() != "POST" {
		query.Reject(http.StatusMethodNotAllowed, nil)
		return
	}

	// Prepare outgoing request
	out, err := proxy.doRequest(query)
	if err != nil {
		log.Debug(ctx, "WS-Scan: %s", err)
		query.Reject(http.StatusBadRequest, err)
		return
	}

	// Execute outgoing request
	log.Debug(ctx, "WS-Scan: forward request to: %s", out.URL)

	rsp, err := proxy.clnt.Do(out)
	if err != nil {
		log.Debug(ctx, "WS-Scan: %s", err)
		query.Reject(http.StatusBadGateway, err)
		return
	}

	defer rsp.Body.Close()

	// Forward the response
	err = proxy.doResponse(query, rsp)
	if err != nil {
		log.Debug(ctx, "WS-Scan: %s", err)
		if !query.IsStatusSet() {
			query.Reject(http.StatusBadGateway, err)
		}
	}
}

// doRequest performs (client->server) part of the request handling.
//
// It returns modified request ready to be send to the server or error.
func (proxy *Proxy) doRequest(
	query *transport.ServerQuery) (*http.Request, error) {

	// Guess Proxy's local (server) URL out of request.
	s := query.RequestScheme() + "://" + query.RequestHost()
	local, err := transport.ParseURL(s)
	if err != nil {
		return nil, fmt.Errorf("%q: can't parse local URL", s)
	}

	local.Path = proxy.localPath
	urlxlat := transport.NewURLXlat(local, proxy.remoteURL)

	// Fetch the request message and notify tracer
	data, err := io.ReadAll(query.RequestBody())
	if err != nil {
		return nil, err
	}

	trace.OnRequest(query, newProxyMessage(data), nil)

	// Translate the destination address
	data = proxyTranslateTo(data, func(to string) string {
		translated := proxyForwardURL(urlxlat, to)

		log.Begin(query.RequestContext()).
			Debug("WS-Scan: wsa:To translated:").
			Debug("  - %s", to).
			Debug("  + %s", translated).
			Commit()

		return translated
	})

	// Create outgoing request
	target := transport.URLClone(proxy.remoteURL)
	target.Path = urlxlat.ForwardPath(query.RequestURL().Path)
	target.RawQuery = query.RequestURL().RawQuery

	out, err := transport.NewRequest(query.RequestContext(),
		query.RequestMethod(), target, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}

	out.Header = query.RequestHeader().Clone()
	transport.HTTPRemoveHopByHopHeaders(out.Header)

	return out, nil
}

// doResponse performs (server->client) part of the request handling.
func (proxy *Proxy) doResponse(
	query *transport.ServerQuery, rsp *http.Response) error {

	transport.HTTPRemoveHopByHopHeaders(rsp.Header)

	// RetrieveImageResponse comes as the MTOM/XOP multipart message.
	// It can be really big, so don't load it into the memory.
	mediatype, params, err := mime.ParseMediaType(
		rsp.Header.Get("Content-Type"))

	if err == nil && mediatype == "multipart/related" {
		transport.HTTPCopyHeaders(query.ResponseHeader(), rsp.Header)
		query.WriteHeader(rsp.StatusCode)
		return proxyForwardMTOM(query, rsp.Body, params["boundary"])
	}

	// Forward a simple message
	data, err := io.ReadAll(rsp.Body)
	if err != nil {
		return err
	}

	transport.HTTPCopyHeaders(query.ResponseHeader(), rsp.Header)
	query.WriteHeader(rsp.StatusCode)
	trace.OnResponse(query, newProxyMessage(data), nil)

	_, err = query.Write(data)
	return err
}

// proxyForwardMTOM forwards body of the MTOM/XOP multipart response.
//
// Data is parsed on the fly only to let tracer see the SOAP message
// and the image. The client receives the original bytes, even if
// parsing fails.
func proxyForwardMTOM(query *transport.ServerQuery,
	body io.Reader, boundary string) error {

	// Everything that is read from the tee goes to the client
	tee := io.TeeReader(body, query)

	err := proxyTraceMTOM(query, tee, boundary)
	if err != nil {
		log.Debug(query.RequestContext(),
			"WS-Scan: can't parse multipart response: %s", err)
	}

	// Forward the remaining data
	_, err = io.Copy(io.Discard, tee)
	return err
}

// proxyTraceMTOM parses the MTOM/XOP multipart response and
// passes its content to the tracer.
func proxyTraceMTOM(query *transport.ServerQuery,
	body io.Reader, boundary string) error {

	mr := multipart.NewReader(body, boundary)

	// Part 1: SOAP envelope
	part, err := mr.NextPart()
	if err != nil {
		return err
	}

	data, err := io.ReadAll(part)
	if err != nil {
		return err
	}

	// Part 2: image data
	part, err = mr.NextPart()
	if err != nil {
		trace.OnResponse(query, newProxyMessage(data), nil)
		return err
	}

	image := trace.OnResponse(query, newProxyMessage(data), part)
	defer image.Close()

	_, err = io.Copy(io.Discard, image)
	return err
}

// proxyForwardURL translates URL in the local->remote direction.
// If URL doesn't belong to the proxy, it is returned unchanged.
func proxyForwardURL(urlxlat *transport.URLXlat, s string) string {
	u, err := transport.ParseURL(s)
	if err != nil {
		return s
	}

	u2 := urlxlat.Forward(u)
	if u2.String() == u.String() {
		return s
	}

	// URLXlat doesn't translate between http and https
	u2.Scheme = urlxlat.Remote().Scheme
	transport.URLStripPort(u2)

	return u2.String()
}

// proxyTranslateTo translates the wsa:To address in the header of the
// SOAP message, using the provided callback.
//
// All other bytes of the message are preserved. If message cannot be
// parsed or doesn't contain the wsa:To, it is returned unchanged.
func proxyTranslateTo(data []byte, callback func(string) string) []byte {
	const pathTo = "/" + NsSOAP + ":Envelope" +
		"/" + NsSOAP + ":Header" +
		"/" + NsAddressing + ":To"

	decoder := xml.NewDecoder(bytes.NewReader(data))
	path := ""       // Path to the current element
	text := ""       // Text of the wsa:To element
	start := 0       // Offset of the wsa:To content
	var out []string // Stack of paths to the outer elements

	for {
		end := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err != nil {
			return data
		}

		switch token := token.(type) {
		case xml.StartElement:
			prefix, _ := NsMap.ByURL(token.Name.Space)
			out = append(out, path)
			path += "/" + prefix + ":" + token.Name.Local
			start = int(decoder.InputOffset())

		case xml.CharData:
			if path == pathTo {
				text += string(token)
			}

		case xml.EndElement:
			if path == pathTo {
				to := callback(strings.TrimSpace(text))

				buf := bytes.Buffer{}
				buf.Write(data[:start])
				xml.EscapeText(&buf, []byte(to))
				buf.Write(data[end:])

				return buf.Bytes()
			}

			path = out[len(out)-1]
			out = out[:len(out)-1]
		}
	}
}

// proxyMessage is the message being forwarded, as seen by the tracer.
// It implements the [trace.Message] interface.
//
// Unlike the [traceMessage], it can represent any message, even if it
// cannot be decoded into the [Message] structure (SOAP fault, for example).
type proxyMessage struct {
	data []byte         // Message bytes
	root xmldoc.Element // Decoded XML, zero if data is not XML
}

// newProxyMessage creates a new proxyMessage
func newProxyMessage(data []byte) proxyMessage {
	root, _ := xmldoc.Decode(NsMap, bytes.NewReader(data))
	return proxyMessage{data, root}
}

// Trivial methods of proxyMessage
func (m proxyMessage) Protocol() string     { return "WS-Scan" }
func (m proxyMessage) Ext() string          { return "xml" }
func (m proxyMessage) MarshalTrace() []byte { return m.data }

// Name returns the message name. This is the name of the SOAP body
// content, like "GetScannerElementsRequest" or "Fault".
func (m proxyMessage) Name() string {
	body, _ := m.root.ChildByName(NsSOAP + ":Body")
	if len(body.Children) == 0 {
		return "Unknown"
	}

	name := body.Children[0].Name
	return name[strings.IndexByte(name, ':')+1:]
}

// MarshalLog returns message content as pretty-printed XML
func (m proxyMessage) MarshalLog() []byte {
	if m.root.IsZero() {
		return m.data
	}

	ns := generic.CopySlice(NsMap)
	return []byte(m.root.EncodeIndentString(ns, "  "))
}
