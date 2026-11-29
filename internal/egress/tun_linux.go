package egress

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/aRKosis/eks-webhook-gateway/internal/config"
	"github.com/aRKosis/eks-webhook-gateway/internal/geneve"
)

// Run creates a TUN device and forwards until ctx is done. It adds no routes:
// whoever runs it routes traffic into the device, which goes away with the process.
func Run(ctx context.Context, cfg config.Egress, log *slog.Logger) error {
	tun, err := openTUN(cfg.TunName, cfg.TunMTU)
	if err != nil {
		return err
	}
	conn, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", geneve.Port))
	if err != nil {
		tun.Close()
		return err
	}
	log.Info("egress started", "tun", cfg.TunName, "mtu", cfg.TunMTU,
		"targets", cfg.Targets, "endpoint_id", fmt.Sprintf("%017x", cfg.EndpointID))
	return New(tun, conn, cfg.Targets, cfg.EndpointID, log).Run(ctx)
}

func openTUN(name string, mtu int) (*os.File, error) {
	ifr, err := unix.NewIfreq(name)
	if err != nil {
		return nil, fmt.Errorf("TUN name %q: %w", name, err)
	}
	// Non-blocking, so that Close interrupts a pending Read.
	fd, err := unix.Open("/dev/net/tun", unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/net/tun: %w", err)
	}
	ifr.SetUint16(unix.IFF_TUN | unix.IFF_NO_PI)
	if err := unix.IoctlIfreq(fd, unix.TUNSETIFF, ifr); err != nil {
		unix.Close(fd)
		return nil, fmt.Errorf("create TUN %s: %w", name, err)
	}
	tun := os.NewFile(uintptr(fd), "/dev/net/tun") // after TUNSETIFF, or the fd can't be polled
	if err := bringUp(name, mtu); err != nil {
		tun.Close()
		return nil, err
	}
	return tun, nil
}

func bringUp(name string, mtu int) error {
	link, err := netlink.LinkByName(name)
	if err != nil {
		return fmt.Errorf("find TUN %s: %w", name, err)
	}
	if err := netlink.LinkSetMTU(link, mtu); err != nil {
		return fmt.Errorf("set MTU of %s: %w", name, err)
	}
	if err := netlink.LinkSetUp(link); err != nil {
		return fmt.Errorf("bring up %s: %w", name, err)
	}
	return nil
}
