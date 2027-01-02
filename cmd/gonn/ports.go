package main

import (
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"

	"github.com/isotopp/gonn/internal/control"
	"github.com/isotopp/gonn/internal/nntp"
	"github.com/isotopp/gonn/internal/site"
)

// port is an address that gonn listens on, or is to, for a setting.
type port struct {
	setting, address string
}

// service is what has the listener. A service can take over its own port, and not that
// of another one.
func (p port) service() string {
	service, _, _ := strings.Cut(p.setting, ".")
	return service
}

// explainOwnPort requires the daemon's mutex. If a listener for cfg found its address
// in use by gonn itself, it returns err with words that say so.
func (s *daemon) explainOwnPort(cfg site.Config, err error) error {
	if !errors.Is(err, syscall.EADDRINUSE) {
		return err
	}
	now := portsOf(s.cfg)
	open := map[string]string{
		"nntp.implicit-tls": s.nntp.Address(nntp.ImplicitTLS), "nntp.starttls": s.nntp.Address(nntp.StartTLS),
		"web.address": s.management.Address(), "metrics.address": s.management.MetricsAddress(),
	}
	next := portsOf(cfg)
	for i, want := range next {
		for _, has := range now {
			if has == want { // It stays, so its port is known also if it is 0 in site.yaml.
				next[i].address = open[want.setting]
			}
		}
	}
	for i := range now {
		now[i].address = open[now[i].setting]
	}
	return ownPort(now, next, err)
}

// portsOf lists the addresses that cfg has listeners on.
func portsOf(cfg site.Config) []port {
	var ports []port
	add := func(on bool, setting, address string) {
		if on && address != "" {
			ports = append(ports, port{setting, address})
		}
	}
	add(cfg.NNTP.Enabled, "nntp.implicit-tls", cfg.NNTP.Implicit)
	add(cfg.NNTP.Enabled, "nntp.starttls", cfg.NNTP.StartTLS)
	add(cfg.Web.Enabled, "web.address", cfg.Web.Address)
	add(cfg.Metrics.Enabled, "metrics.address", cfg.Metrics.Address)
	return ports
}

// ownPort explains err, the refusal of an address in use, by the addresses that gonn has
// now and those that it is to have next. If neither is the reason, err stays as it is.
func ownPort(now, next []port, err error) error {
	refused, found := errors.AsType[*net.OpError](err)
	if !found || refused.Addr == nil {
		return err
	}
	at := func(ports []port) (found []port) {
		for _, one := range ports {
			if overlap(one.address, refused.Addr) {
				found = append(found, one)
			}
		}
		return found
	}
	want := at(next)
	if len(want) > 1 {
		return &control.Refusal{Words: fmt.Sprintf("gonn cannot listen on %s for both %s and %s: each needs a port of its own",
			refused.Addr, want[0].setting, want[1].setting), Cause: err}
	}
	for _, has := range at(now) {
		if len(want) == 1 && want[0].service() != has.service() {
			return &control.Refusal{Words: fmt.Sprintf("gonn cannot listen on %s for %s: gonn itself still does for %s. Change both in site.yaml and start gonn again",
				refused.Addr, want[0].setting, has.setting), Cause: err}
		}
	}
	return err
}

// overlap says whether a listener on address keeps one from the refused address: they have
// the same port, and the same IP address or one of them has all.
func overlap(address string, refused net.Addr) bool {
	one, err := net.ResolveTCPAddr("tcp", address)
	other, ok := refused.(*net.TCPAddr)
	if err != nil || !ok || one.Port != other.Port {
		return false
	}
	all := func(ip net.IP) bool { return ip == nil || ip.IsUnspecified() }
	return all(one.IP) || all(other.IP) || one.IP.Equal(other.IP)
}
