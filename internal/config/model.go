package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
)

type Auth struct {
	Mode           string `yaml:"mode"`
	PrivateKeyPath string `yaml:"privateKeyPath,omitempty"`
}
type Server struct {
	ID       string     `yaml:"id"`
	Name     string     `yaml:"name"`
	Host     string     `yaml:"host"`
	Port     int        `yaml:"port"`
	Username string     `yaml:"username"`
	Auth     Auth       `yaml:"auth"`
	SSH      SSHOptions `yaml:"ssh,omitempty"`
	Forwards []Forward  `yaml:"forwards"`
}

type SSHOptions struct {
	ConnectTimeout       int    `yaml:"connectTimeout,omitempty"`
	ServerAliveInterval  *int   `yaml:"serverAliveInterval,omitempty"`
	ServerAliveCountMax  int    `yaml:"serverAliveCountMax,omitempty"`
	ExitOnForwardFailure bool   `yaml:"exitOnForwardFailure,omitempty"`
	SOCKS5Address        string `yaml:"socks5Address,omitempty"`
	SOCKS5Username       string `yaml:"socks5Username,omitempty"`
}

func (o SSHOptions) Timeout() int {
	if o.ConnectTimeout == 0 {
		return 10
	}
	return o.ConnectTimeout
}

func (o SSHOptions) AliveInterval() int {
	if o.ServerAliveInterval == nil {
		return 30
	}
	return *o.ServerAliveInterval
}

func (o SSHOptions) AliveCountMax() int {
	if o.ServerAliveCountMax == 0 {
		return 3
	}
	return o.ServerAliveCountMax
}

func (o SSHOptions) Validate() error {
	if o.ConnectTimeout < 0 || o.ConnectTimeout > 86400 {
		return fmt.Errorf("ConnectTimeout must be between 0 and 86400 seconds")
	}
	if interval := o.AliveInterval(); interval < 0 || interval > 86400 {
		return fmt.Errorf("ServerAliveInterval must be between 0 and 86400 seconds")
	}
	if o.ServerAliveCountMax < 0 || o.ServerAliveCountMax > 100 {
		return fmt.Errorf("ServerAliveCountMax must be between 0 and 100")
	}
	if address := strings.TrimSpace(o.SOCKS5Address); address != "" {
		if _, _, err := ParseAddress(address); err != nil {
			return fmt.Errorf("SOCKS5 proxy: %w", err)
		}
	}
	if o.SOCKS5Username != "" && (o.SOCKS5Address == "" || len(o.SOCKS5Username) > 255) {
		return fmt.Errorf("SOCKS5 authentication requires a proxy address and a username of at most 255 bytes")
	}
	return nil
}

// ParseSOCKS5Address separates inline credentials from the saved endpoint.
// Passwords are returned to session state and must never be stored in Config.
func ParseSOCKS5Address(value string) (address, username, password string, err error) {
	address = strings.TrimSpace(value)
	if address == "" {
		return
	}
	if at := strings.LastIndexByte(address, '@'); at >= 0 {
		var ok bool
		username, password, ok = strings.Cut(address[:at], ":")
		if !ok || len(username) == 0 || len(username) > 255 || len(password) == 0 || len(password) > 255 {
			return "", "", "", fmt.Errorf("SOCKS5 proxy: use username:password@host:port; username and password must each be 1–255 bytes")
		}
		address = address[at+1:]
	}
	host, port, parseErr := ParseAddress(address)
	if parseErr != nil {
		return "", "", "", fmt.Errorf("SOCKS5 proxy: %w", parseErr)
	}
	return Address(host, port), username, password, nil
}

type Forward struct {
	ID         string `yaml:"id"`
	Name       string `yaml:"name"`
	Type       string `yaml:"type"`
	ListenHost string `yaml:"listenHost"`
	ListenPort int    `yaml:"listenPort"`
	TargetHost string `yaml:"targetHost,omitempty"`
	TargetPort int    `yaml:"targetPort,omitempty"`
	Enabled    bool   `yaml:"enabled"`
}

func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func Address(host string, port int) string {
	return net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))
}
func (s Server) Address() string        { return Address(s.Host, s.Port) }
func (f Forward) ListenAddress() string { return Address(f.ListenHost, f.ListenPort) }
func (f Forward) TargetAddress() string { return Address(f.TargetHost, f.TargetPort) }
func ValidHost(host string) bool {
	if host == "" || strings.ContainsAny(host, " \t\r\n/@?#") {
		return false
	}
	if net.ParseIP(host) != nil {
		return true
	}
	if strings.ContainsAny(host, ":[]") {
		return false
	}
	for _, r := range host {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
func validPort(p int) bool { return p > 0 && p <= 65535 }
func (s Server) Validate() error {
	if strings.TrimSpace(s.Name) == "" {
		return fmt.Errorf("Server name is required")
	}
	if !ValidHost(s.Host) {
		return fmt.Errorf("Enter a valid hostname or IP address without a port")
	}
	if !validPort(s.Port) {
		return fmt.Errorf("SSH port must be between 1 and 65535")
	}
	if strings.TrimSpace(s.Username) == "" {
		return fmt.Errorf("Username is required")
	}
	switch s.Auth.Mode {
	case "password":
	case "key", "key_password":
		if s.Auth.PrivateKeyPath == "" {
			return fmt.Errorf("Choose a private key file")
		}
	default:
		return fmt.Errorf("Choose a supported authentication method")
	}
	return s.SSH.Validate()
}
func (f Forward) Validate() error {
	if strings.TrimSpace(f.Name) == "" {
		return fmt.Errorf("Forward name is required")
	}
	if f.Type != "local" && f.Type != "remote" && f.Type != "dynamic" {
		return fmt.Errorf("Choose Local Forward, Remote Forward or Dynamic Forward")
	}
	if !ValidHost(f.ListenHost) {
		return fmt.Errorf("Enter a valid listener host without a port")
	}
	if !validPort(f.ListenPort) {
		return fmt.Errorf("Ports must be between 1 and 65535")
	}
	if f.Type == "dynamic" {
		return nil
	}
	if !ValidHost(f.TargetHost) {
		return fmt.Errorf("Enter a valid target host without a port")
	}
	if !validPort(f.TargetPort) {
		return fmt.Errorf("Ports must be between 1 and 65535")
	}
	return nil
}

// ParseAddress accepts a complete TCP endpoint, including bracketed IPv6.
func ParseAddress(value string) (string, int, error) {
	host, port, err := net.SplitHostPort(strings.TrimSpace(value))
	if err != nil || !ValidHost(host) {
		return "", 0, fmt.Errorf("Use host:port, or [IPv6]:port")
	}
	p, err := strconv.Atoi(port)
	if err != nil || !validPort(p) {
		return "", 0, fmt.Errorf("Port must be between 1 and 65535")
	}
	return host, p, nil
}
