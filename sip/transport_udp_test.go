package sip

import (
	"net"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUDPConnectionWriteMsgSizeGuard(t *testing.T) {
	recv, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	defer recv.Close()
	send, err := net.ListenPacket("udp", "127.0.0.1:0")
	require.NoError(t, err)
	defer send.Close()
	conn := &UDPConnection{PacketConn: send}

	oversized := func() *Request {
		req := NewRequest(INVITE, Uri{User: "bob", Host: "127.0.0.1"})
		req.SetDestination(recv.LocalAddr().String())
		req.SetBody([]byte(strings.Repeat("x", UDPMTUSize)))
		return req
	}

	require.ErrorIs(t, conn.WriteMsg(oversized()), ErrUDPMTUCongestion)

	req := oversized()
	req.AllowOversizeUDP = true
	require.NoError(t, conn.WriteMsg(req))
	buf := make([]byte, 4*UDPMTUSize)
	n, _, err := recv.ReadFrom(buf)
	require.NoError(t, err)
	require.Greater(t, n, UDPMTUSize)

	require.True(t, req.Clone().AllowOversizeUDP, "a clone keeps the opt-out")

	res := NewResponse(200, "OK")
	res.SetDestination(recv.LocalAddr().String())
	res.SetBody([]byte(strings.Repeat("x", UDPMTUSize)))
	require.ErrorIs(t, conn.WriteMsg(res), ErrUDPMTUCongestion)

	res.AllowOversizeUDP = true
	require.NoError(t, conn.WriteMsg(res))
	n, _, err = recv.ReadFrom(buf)
	require.NoError(t, err)
	require.Greater(t, n, UDPMTUSize)

	require.True(t, res.Clone().AllowOversizeUDP, "a clone keeps the opt-out")
}
