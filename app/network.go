package main

import (
	"fmt"
	"net"
	"strings"

	"github.com/skip2/go-qrcode"
)

// addresses lists this PC's addresses in the home network, the most likely one first.
func addresses() []string {
	preferred := ""
	// Connecting a UDP socket sends nothing; it only asks the kernel which address it would use.
	if c, err := net.Dial("udp4", "192.0.2.1:9"); err == nil {
		preferred = c.LocalAddr().(*net.UDPAddr).IP.String()
		c.Close()
	}
	var first, rest, tunnels []string
	interfaces, _ := net.Interfaces()
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 || virtualInterface(i.Name) {
			continue
		}
		list, _ := i.Addrs()
		for _, a := range list {
			n, ok := a.(*net.IPNet)
			if !ok || n.IP.To4() == nil || n.IP.IsLinkLocalUnicast() {
				continue
			}
			ip := n.IP.String()
			if i.Flags&net.FlagPointToPoint != 0 {
				tunnels = append(tunnels, ip)
			} else if ip == preferred {
				first = append(first, ip)
			} else {
				rest = append(rest, ip)
			}
		}
	}
	return append(append(first, rest...), tunnels...)
}

func virtualInterface(name string) bool {
	for _, p := range []string{"docker", "br-", "veth", "virbr", "vnet", "podman", "lxc", "waydroid"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// phoneLink is what the QR code holds. The key keeps others in the network out.
func (a *app) phoneLink() string {
	list := addresses()
	if len(list) == 0 {
		return ""
	}
	return fmt.Sprintf("http://%s:%d/?k=%s", list[0], a.port, a.key)
}

func (a *app) qrCode() []byte {
	link := a.phoneLink()
	if link == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.qrLink != link {
		a.qrLink, a.qr = link, nil
		if q, err := qrcode.New(link, qrcode.Medium); err == nil {
			a.qr, _ = q.PNG(-6)
		}
	}
	return a.qr
}
