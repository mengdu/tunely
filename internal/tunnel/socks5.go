package tunnel

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"tunely/internal/config"
)

// socks5ConnectRequest negotiates an unauthenticated SOCKS5 CONNECT. Reads
// consume only protocol bytes, leaving any pipelined payload for the relay.
// Destination names are passed unchanged to the SSH server for resolution.
func socks5ConnectRequest(conn net.Conn) (string, error) {
	var header [4]byte
	if _, err := io.ReadFull(conn, header[:2]); err != nil {
		return "", err
	}
	if header[0] != 5 {
		return "", fmt.Errorf("unsupported SOCKS version")
	}
	methods := make([]byte, int(header[1]))
	if _, err := io.ReadFull(conn, methods); err != nil {
		return "", err
	}
	accepted := false
	for _, method := range methods {
		accepted = accepted || method == 0
	}
	if !accepted {
		conn.Write([]byte{5, 255})
		return "", fmt.Errorf("SOCKS5 client must support no authentication")
	}
	if _, err := conn.Write([]byte{5, 0}); err != nil {
		return "", err
	}
	if _, err := io.ReadFull(conn, header[:]); err != nil {
		return "", err
	}
	if header[0] != 5 || header[2] != 0 {
		socks5Reply(conn, 1)
		return "", fmt.Errorf("invalid SOCKS5 request")
	}
	if header[1] != 1 {
		socks5Reply(conn, 7)
		return "", fmt.Errorf("SOCKS5 supports TCP CONNECT only")
	}
	var host string
	switch header[3] {
	case 1, 4:
		length := net.IPv4len
		if header[3] == 4 {
			length = net.IPv6len
		}
		ip := make([]byte, length)
		if _, err := io.ReadFull(conn, ip); err != nil {
			return "", err
		}
		host = net.IP(ip).String()
	case 3:
		if _, err := io.ReadFull(conn, header[:1]); err != nil {
			return "", err
		}
		name := make([]byte, int(header[0]))
		if _, err := io.ReadFull(conn, name); err != nil {
			return "", err
		}
		host = string(name)
	default:
		socks5Reply(conn, 8)
		return "", fmt.Errorf("unsupported SOCKS5 address type")
	}
	if _, err := io.ReadFull(conn, header[:2]); err != nil {
		return "", err
	}
	port := int(binary.BigEndian.Uint16(header[:2]))
	if !config.ValidHost(host) || port == 0 {
		socks5Reply(conn, 1)
		return "", fmt.Errorf("invalid SOCKS5 destination")
	}
	return config.Address(host, port), nil
}

func socks5Reply(conn net.Conn, status byte) error {
	_, err := conn.Write([]byte{5, status, 0, 1, 0, 0, 0, 0, 0, 0})
	return err
}
