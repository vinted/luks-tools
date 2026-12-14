package network

import (
	"bytes"
	"errors"
	"net"
	"os/exec"
	"time"

	"github.com/vinted/luks-tools/pkg/config"

	log "github.com/sirupsen/logrus"
)

const hookScript = "/usr/sbin/luks-dhcp.sh"

func Down() {
	log.Info("Bringing network down")
	interfaces, err := net.Interfaces()
	if err != nil {
		log.Error(err)
	}
	if client, err := dhcpClient(); err != nil {
		log.Error(err)
	} else if err := exec.Command("pkill", "-9", "-x", client).Run(); err != nil {
		log.Error(err)
	}
	for _, iface := range interfaces {
		// Skip non-ethernet devices
		if len(iface.HardwareAddr) != 6 {
			continue
		}
		log.Info("Removing configuration from ", iface.Name)
		err := exec.Command("ip", "addr", "flush", "dev", iface.Name).Run()
		if err != nil {
			log.Error(err)
		}
		err = exec.Command("ip", "route", "flush", "dev", iface.Name).Run()
		if err != nil {
			log.Error(err)
		}
		err = exec.Command("ip", "link", "set", iface.Name, "down").Run()
		if err != nil {
			log.Error(err)
		}
	}
}

func Up(cfg config.Cfg) {
	log.Info("Bringing network up")
	startDHCPClient(cfg)
}

// dhcpClient returns the name of the DHCP client available on the system.
// dhclient is preferred; dhcpcd is used as a fallback on distributions that
// no longer ship dhclient (e.g. EL10).
func dhcpClient() (string, error) {
	for _, client := range []string{"dhclient", "dhcpcd"} {
		if _, err := exec.LookPath(client); err == nil {
			return client, nil
		}
	}
	return "", errors.New("no DHCP client found (tried dhclient, dhcpcd)")
}

// dhcpClientArgs returns the arguments that make the given client run
// hookScript once a lease is obtained.
func dhcpClientArgs(client string) []string {
	if client == "dhcpcd" {
		// -4: IPv4 only (matches dhclient default), -w: wait for an address
		// before forking to background, -c: hook script (replaces
		// dhcpcd-run-hooks, so the system hooks do not touch resolv.conf).
		return []string{"-4", "-w", "-c", hookScript}
	}
	return []string{"-sf", hookScript}
}

func startDHCPClient(cfg config.Cfg) {
	client, err := dhcpClient()
	if err != nil {
		log.Error(err)
		return
	}
	log.Info("Using DHCP client ", client)
	args := dhcpClientArgs(client)
	// Wait for network drivers to load
	log.Info("Waiting for interface drivers to load")
	d, err := time.ParseDuration(cfg.WaitForNetwork)
	if err != nil {
		log.Error(err)
	}
	time.Sleep(d)

	interfaces, err := net.Interfaces()
	if err != nil {
		log.Error(err)
	}
	for _, iface := range interfaces {
		// Skip non-ethernet devices
		if len(iface.HardwareAddr) != 6 {
			continue
		}
		args = append(args, iface.Name)
		err := exec.Command("ip", "link", "set", iface.Name, "up").Run()
		if err != nil {
			log.Error(err)
		}
	}

	cmd := exec.Command(client, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()

	if err != nil {
		if _, ok := err.(*exec.ExitError); ok {
			log.Error(stderr.String())
		} else {
			log.Info(stdout.String())
		}
	}

	// Sleep for 5 seconds for network to be really up
	log.Info("Sleeping 5s")
	time.Sleep(5 * time.Second)
}
