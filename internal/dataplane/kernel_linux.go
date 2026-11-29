package dataplane

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"

	"github.com/google/nftables"
	"github.com/google/nftables/binaryutil"
	"github.com/google/nftables/expr"
	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
	"github.com/aRKosis/eks-webhook-gateway/internal/hookargs"
)

const (
	tableName    = "eks_webhook_gateway"
	rulePriority = 100 // fixed, so that adding the rule twice is a no-op
)

type kernel struct{ sys sysctl }

// New returns a Dataplane that programs the current network namespace.
func New() Dataplane { return kernel{procSys{}} }

func (k kernel) Setup(_ context.Context, cfg config.Config, tun hookargs.Args) error {
	nft, err := nftables.New()
	if err != nil {
		return fmt.Errorf("nftables: %w", err)
	}
	served, err := servedInterface(nft)
	if err != nil {
		return err
	}
	// A table for an interface that is gone is left over from a gwlbtun that died.
	if served != "" && served != tun.Ingress && linkExists(served) {
		return fmt.Errorf("already serving %s, cannot add %s: multiple GWLB endpoints are not supported yet", served, tun.Ingress)
	}
	// The names come from gwlbtun via hookargs.Parse, which only accepts gwi-/gwo- names.
	if _, err := netlink.LinkByName(tun.Ingress); err != nil {
		return fmt.Errorf("find %s: %w", tun.Ingress, err)
	}
	egress, err := netlink.LinkByName(tun.Egress)
	if err != nil {
		return fmt.Errorf("find %s: %w", tun.Egress, err)
	}
	if err := applySysctls(k.sys, tun); err != nil {
		return err
	}
	if err := replaceTable(nft, cfg, tun.Ingress); err != nil {
		return err
	}
	if err := netlink.RuleAdd(markRule(cfg)); err != nil && !errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("add rule for mark %#x: %w", cfg.Mark, err)
	}
	route := &netlink.Route{
		Table:     cfg.RouteTable,
		Dst:       &net.IPNet{IP: net.IPv4zero, Mask: net.CIDRMask(0, 32)},
		LinkIndex: egress.Attrs().Index,
		Scope:     netlink.SCOPE_LINK,
	}
	if err := netlink.RouteReplace(route); err != nil {
		return fmt.Errorf("route replies via %s in table %d: %w", tun.Egress, cfg.RouteTable, err)
	}
	return nil
}

func (k kernel) Teardown(_ context.Context, cfg config.Config, tun hookargs.Args) error {
	nft, err := nftables.New()
	if err != nil {
		return fmt.Errorf("nftables: %w", err)
	}
	served, err := servedInterface(nft)
	if err != nil {
		return err
	}
	if served != "" && served != tun.Ingress {
		return nil // a tunnel Setup refused; the state belongs to another
	}
	if err := netlink.RuleDel(markRule(cfg)); err != nil && !errors.Is(err, unix.ENOENT) {
		return fmt.Errorf("delete rule for mark %#x: %w", cfg.Mark, err)
	}
	routes, err := netlink.RouteListFiltered(netlink.FAMILY_V4, &netlink.Route{Table: cfg.RouteTable}, netlink.RT_FILTER_TABLE)
	if err != nil {
		return fmt.Errorf("list routes in table %d: %w", cfg.RouteTable, err)
	}
	for _, r := range routes {
		if err := netlink.RouteDel(&r); err != nil && !errors.Is(err, unix.ESRCH) {
			return fmt.Errorf("delete route %s: %w", r, err)
		}
	}
	// Adding first makes the delete succeed when the table is already gone.
	t := nft.AddTable(&nftables.Table{Family: nftables.TableFamilyIPv4, Name: tableName})
	nft.DelTable(t)
	if err := nft.Flush(); err != nil {
		return fmt.Errorf("delete nftables table %s: %w", tableName, err)
	}
	return nil
}

func linkExists(name string) bool {
	_, err := netlink.LinkByName(name)
	return !errors.As(err, new(netlink.LinkNotFoundError))
}

func markRule(cfg config.Config) *netlink.Rule {
	r := netlink.NewRule()
	r.Family = netlink.FAMILY_V4
	r.Priority = rulePriority
	r.Mark = cfg.Mark
	r.Mask = &cfg.Mark
	r.Table = cfg.RouteTable
	return r
}

// servedInterface reads the ingress interface back from our forward chain.
// It is empty if the table doesn't exist.
func servedInterface(nft *nftables.Conn) (string, error) {
	tables, err := nft.ListTablesOfFamily(nftables.TableFamilyIPv4)
	if err != nil {
		return "", fmt.Errorf("list nftables tables: %w", err)
	}
	for _, t := range tables {
		if t.Name != tableName {
			continue
		}
		rules, err := nft.GetRules(t, &nftables.Chain{Name: "forward"})
		if err != nil {
			return "", fmt.Errorf("read nftables table %s: %w", tableName, err)
		}
		for _, r := range rules {
			for i, e := range r.Exprs {
				m, ok := e.(*expr.Meta)
				if !ok || m.Key != expr.MetaKeyIIFNAME || i+1 == len(r.Exprs) {
					continue
				}
				if c, ok := r.Exprs[i+1].(*expr.Cmp); ok {
					return string(bytes.TrimRight(c.Data, "\x00")), nil
				}
			}
		}
	}
	return "", nil
}

// replaceTable swaps in a fresh table in one transaction.
func replaceTable(nft *nftables.Conn, cfg config.Config, ingress string) error {
	t := &nftables.Table{Family: nftables.TableFamilyIPv4, Name: tableName}
	nft.AddTable(t) // so the delete can't fail
	nft.DelTable(t)
	nft.AddTable(t)

	mark := binaryutil.NativeEndian.PutUint32(cfg.Mark)
	fromTunnel := func(then ...expr.Any) []expr.Any {
		name := make([]byte, unix.IFNAMSIZ)
		copy(name, ingress)
		return append([]expr.Any{
			&expr.Meta{Key: expr.MetaKeyIIFNAME, Register: 1},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: name},
		}, then...)
	}

	pre := nft.AddChain(&nftables.Chain{
		Name: "prerouting", Table: t, Type: nftables.ChainTypeFilter,
		Hooknum: nftables.ChainHookPrerouting, Priority: nftables.ChainPriorityMangle,
	})
	nft.AddRule(&nftables.Rule{Table: t, Chain: pre, Exprs: fromTunnel(
		&expr.Immediate{Register: 1, Data: mark},
		&expr.Ct{Key: expr.CtKeyMARK, Register: 1, SourceRegister: true},
	)})
	nft.AddRule(&nftables.Rule{Table: t, Chain: pre, Exprs: []expr.Any{
		&expr.Ct{Key: expr.CtKeyDIRECTION, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: []byte{1}}, // IP_CT_DIR_REPLY
		&expr.Ct{Key: expr.CtKeyMARK, Register: 1},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: mark},
		&expr.Immediate{Register: 1, Data: mark},
		&expr.Meta{Key: expr.MetaKeyMARK, Register: 1, SourceRegister: true},
	}})

	fwd := nft.AddChain(&nftables.Chain{
		Name: "forward", Table: t, Type: nftables.ChainTypeFilter,
		Hooknum: nftables.ChainHookForward, Priority: nftables.ChainPriorityFilter,
	})
	for _, p := range cfg.PodCIDRs {
		nft.AddRule(&nftables.Rule{Table: t, Chain: fwd, Exprs: fromTunnel(append(daddrIn(p),
			&expr.Verdict{Kind: expr.VerdictAccept})...)})
	}
	nft.AddRule(&nftables.Rule{Table: t, Chain: fwd, Exprs: fromTunnel(&expr.Verdict{Kind: expr.VerdictDrop})})

	post := nft.AddChain(&nftables.Chain{
		Name: "postrouting", Table: t, Type: nftables.ChainTypeNAT,
		Hooknum: nftables.ChainHookPostrouting, Priority: nftables.ChainPriorityNATSource,
	})
	nft.AddRule(&nftables.Rule{Table: t, Chain: post, Exprs: fromTunnel(&expr.Masq{})})

	if err := nft.Flush(); err != nil {
		return fmt.Errorf("program nftables table %s: %w", tableName, err)
	}
	return nil
}

func daddrIn(p netip.Prefix) []expr.Any {
	return []expr.Any{
		&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: 16, Len: 4},
		&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: 4, Mask: net.CIDRMask(p.Bits(), 32), Xor: make([]byte, 4)},
		&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: p.Addr().AsSlice()},
	}
}
