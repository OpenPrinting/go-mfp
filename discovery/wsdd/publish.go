// MFP - Miulti-Function Printers and scanners toolkit
// WSD device discovery
//
// Copyright (C) 2027 and up by Anshu Aman
// See LICENSE for license terms and conditions
//
// WS-Discovery publisher

package wsdd

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/OpenPrinting/go-mfp/internal/netstate"
	"github.com/OpenPrinting/go-mfp/log"
	"github.com/OpenPrinting/go-mfp/proto/wsd"
	"github.com/OpenPrinting/go-mfp/util/optional"
	"github.com/OpenPrinting/go-mfp/util/uuid"
)

// Publisher publishes (advertises) a [Device] via WS-Discovery.
//
// It sends the [wsd.Hello] and [wsd.Bye] messages, when device comes
// and goes, and responds to the [wsd.Probe] and [wsd.Resolve] requests.
type Publisher struct {
	ctx        context.Context              // For logging and Close
	cancel     context.CancelFunc           // Used by Publisher.Close
	doneNetmon sync.WaitGroup               // Wait for procNetmon termination
	doneMconn  sync.WaitGroup               // Wait for procMconn termination
	dev        Device                       // Device being published
	options    PublisherOptions             // Publisher options
	netmon     *netstate.Notifier           // Network state monitor
	mconns     []*mconn                     // Multicast connections
	addrs      map[netip.Addr]netstate.Addr // Addresses being announced
	lock       sync.Mutex                   // Publisher.addrs lock
	started    uint64                       // AppSequence.InstanceID
	msgnum     atomic.Uint64                // AppSequence.MessageNumber
}

// PublisherOptions allows to modify the [Publisher] behavior.
type PublisherOptions struct {
	// LocalOnly makes device visible only for clients, running
	// on the same host.
	LocalOnly bool
}

// NewPublisher creates a new [Publisher] for the [Device].
//
// The caller is responsible for running the HTTP server with the
// [MetadataServer] and device services.
func NewPublisher(ctx context.Context, dev Device,
	options PublisherOptions) (*Publisher, error) {

	// Create multicast connections. IPv4 or IPv6 may be disabled
	// on this host, so one of them is enough.
	var mconns []*mconn
	var err error

	ctx = log.WithPrefix(ctx, "wsdd")
	for _, group := range []netip.AddrPort{
		wsddMulticastIP4, wsddMulticastIP6} {

		mc, err2 := newMconn(group)
		if err2 != nil {
			log.Debug(ctx, "%s: %s", group, err2)
			err = err2
			continue
		}
		mconns = append(mconns, mc)
	}

	if len(mconns) == 0 {
		return nil, err
	}

	// Create a Publisher
	ctx, cancel := context.WithCancel(ctx)
	pub := &Publisher{
		ctx:     ctx,
		cancel:  cancel,
		dev:     dev,
		options: options,
		netmon:  netstate.NewNotifier(),
		mconns:  mconns,
		addrs:   make(map[netip.Addr]netstate.Addr),
		started: uint64(time.Now().Unix()),
	}

	log.Debug(ctx, "%s: publishing started", dev.Address)

	// Start goroutines
	pub.doneNetmon.Add(1)
	go pub.procNetmon()

	pub.doneMconn.Add(len(mconns))
	for _, mc := range mconns {
		go pub.procMconn(mc)
	}

	return pub, nil
}

// Close withdraws the device and closes the [Publisher].
func (pub *Publisher) Close() {
	pub.cancel()
	pub.doneNetmon.Wait()

	// Say Bye before we leave multicast groups. See comment at
	// Publisher.multicast for details.
	for _, addr := range pub.addrs {
		pub.multicast(addr, wsd.Bye{
			EndpointReference: wsd.EndpointReference{
				Address: pub.dev.Address,
			},
		})
	}

	for _, mc := range pub.mconns {
		mc.Close()
	}
	pub.doneMconn.Wait()

	log.Debug(pub.ctx, "%s: publishing closed", pub.dev.Address)
}

// procNetmon processes netstate.Notifier events.
// It runs on its own goroutine.
func (pub *Publisher) procNetmon() {
	defer pub.doneNetmon.Done()

	for {
		evnt, err := pub.netmon.Get(pub.ctx)
		if err != nil {
			return
		}

		switch evnt := evnt.(type) {
		case netstate.EventAddPrimaryAddress:
			pub.addAddr(evnt.Addr)
		case netstate.EventDelPrimaryAddress:
			pub.delAddr(evnt.Addr)
		}
	}
}

// addAddr starts announcing the device on a new local address.
func (pub *Publisher) addAddr(addr netstate.Addr) {
	// Ignore non-multicast links
	if !addr.Interface().Flags().All(netstate.NetIfMulticast) {
		return
	}

	// Join the multicast group
	if err := pub.join(addr); err != nil {
		log.Debug(pub.ctx, "join from %s: %s", addr, err)
		return
	}

	// Save the address and say Hello
	pub.lock.Lock()
	pub.addrs[addr.Addr()] = addr
	pub.lock.Unlock()

	ann := pub.dev.announce([]netip.Addr{addr.Addr()})
	pub.multicast(addr, wsd.Hello(ann))
}

// join joins the multicast group on the interface that owns the address.
func (pub *Publisher) join(addr netstate.Addr) error {
	for _, mc := range pub.mconns {
		if mc.Is4() != addr.Is4() {
			continue
		}

		// The group membership belongs to the interface, so
		// for its second address we are already joined.
		err := mc.Join(addr)
		if errors.Is(err, syscall.EADDRINUSE) {
			err = nil
		}
		return err
	}

	return errors.New("address family not available")
}

// delAddr stops announcing the device on a local address.
//
// The address is already gone, so nothing can be sent from it. The
// system leaves the multicast group automatically, when interface
// disappears.
func (pub *Publisher) delAddr(addr netstate.Addr) {
	pub.lock.Lock()
	delete(pub.addrs, addr.Addr())
	pub.lock.Unlock()
}

// addrsByIfIdx returns announced addresses of the network interface.
func (pub *Publisher) addrsByIfIdx(ifidx int) []netip.Addr {
	pub.lock.Lock()
	defer pub.lock.Unlock()

	var addrs []netip.Addr
	for ip, addr := range pub.addrs {
		if addr.Interface().Index() == ifidx {
			addrs = append(addrs, ip)
		}
	}

	sort.Slice(addrs, func(i, j int) bool {
		return addrs[i].Less(addrs[j])
	})

	return addrs
}

// procMconn receives and handles UDP messages from the multicast
// connection. It runs on its own goroutine.
func (pub *Publisher) procMconn(mc *mconn) {
	defer pub.doneMconn.Done()

	for {
		var buf [65536]byte
		n, from, cmsg, err := mc.RecvFrom(buf[:])

		if mc.IsClosed() {
			return
		}

		if err != nil {
			log.Error(pub.ctx, "UDP recv: %s", err)
			continue
		}

		if pub.options.LocalOnly && !isLocalAddr(from.Addr()) {
			continue
		}

		// The multicast group is shared with everybody, so
		// unknown messages are not an error here.
		msg, err := wsd.DecodeMsg(buf[:n])
		if err != nil {
			log.Trace(pub.ctx, "message from %s: %s", from, err)
			continue
		}

		rsp := pub.respond(msg, pub.addrsByIfIdx(cmsg.IfIndex))
		if rsp == nil {
			continue
		}

		_, err = mc.WriteToUDPAddrPort(rsp.Encode(), from)
		if err != nil {
			log.Warning(pub.ctx, "%s to %s: %s",
				rsp.Header.Action, from, err)
			continue
		}

		log.Trace(pub.ctx, "%s from %s: %s sent",
			msg.Header.Action, from, rsp.Header.Action)
	}
}

// respond returns the response to the received message or nil, if
// response is not needed.
//
// The addrs parameter contains local addresses, reachable for the
// message sender.
func (pub *Publisher) respond(msg wsd.Msg, addrs []netip.Addr) *wsd.Msg {
	if len(addrs) == 0 {
		return nil
	}

	var body wsd.Body

	switch rq := msg.Body.(type) {
	case wsd.Probe:
		// The decoder drops types it doesn't know, so empty list
		// means that somebody searches for other kind of devices.
		if len(rq.Types) == 0 {
			return nil
		}

		// Device must have all requested types
		types := pub.dev.types()
		for _, t := range rq.Types {
			if !types.Contains(t) {
				return nil
			}
		}

		match := wsd.ProbeMatch(pub.dev.announce(addrs))
		body = wsd.ProbeMatches{ProbeMatch: []wsd.ProbeMatch{match}}

	case wsd.Resolve:
		if !strings.EqualFold(string(rq.EndpointReference.Address),
			string(pub.dev.Address)) {
			return nil
		}

		match := wsd.ResolveMatch(pub.dev.announce(addrs))
		body = wsd.ResolveMatches{
			ResolveMatch: []wsd.ResolveMatch{match},
		}

	default:
		return nil
	}

	rsp := pub.newMsg(body, wsd.ToAnonymous)
	rsp.Header.RelatesTo = optional.New(msg.Header.MessageID)
	return &rsp
}

// multicast sends a multicast message from the local address.
//
// This host must be a member of the multicast group. Otherwise, the
// Linux kernel sends message to the network even if its TTL is zero,
// which breaks the PublisherOptions.LocalOnly mode.
func (pub *Publisher) multicast(addr netstate.Addr, body wsd.Body) {
	dest := wsddMulticastIP6
	if addr.Is4() {
		dest = wsddMulticastIP4
	}

	uc, err := newUconn(addr, 0)
	if err == nil {
		defer uc.Close()

		if pub.options.LocalOnly {
			err = uc.sysSetMulticastLocal()
		}
	}

	if err == nil {
		msg := pub.newMsg(body, wsd.ToDiscovery)
		_, err = uc.WriteToUDPAddrPort(msg.Encode(), dest)
	}

	if err != nil {
		log.Debug(pub.ctx, "%s from %s: %s", body.Action(), addr, err)
		return
	}

	log.Trace(pub.ctx, "%s sent from %s", body.Action(), addr)
}

// newMsg creates a new message with the specified body and destination.
func (pub *Publisher) newMsg(body wsd.Body, to wsd.AnyURI) wsd.Msg {
	return wsd.Msg{
		Header: wsd.Header{
			Action:    body.Action(),
			MessageID: wsd.AnyURI(uuid.Random().URN()),
			To:        optional.New(to),
			AppSequence: optional.New(wsd.AppSequence{
				InstanceID:    pub.started,
				MessageNumber: pub.msgnum.Add(1),
			}),
		},
		Body: body,
	}
}

// isLocalAddr reports if address belongs to this host.
func isLocalAddr(addr netip.Addr) bool {
	ifaddrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}

	addr = addr.WithZone("")
	for _, ifaddr := range ifaddrs {
		prefix, err := netip.ParsePrefix(ifaddr.String())
		if err == nil && prefix.Addr() == addr {
			return true
		}
	}

	return false
}
