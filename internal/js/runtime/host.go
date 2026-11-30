package runtime

import (
	"time"

	"github.com/samyfodil/warp/hostos"
)

// The host a VM's program reaches the system through (docs/57). The core engine takes only its
// local time zone from it; the Node.js layer takes everything else from the same host.

// WithHost sets the host; without it the VM runs on hostos.None(), which grants nothing.
func WithHost(h *hostos.Host) Option { return func(vm *VM) { vm.host = h } }

// Host is the VM's host: the one WithHost gave, else hostos.None().
func (vm *VM) Host() *hostos.Host {
	if vm.host == nil {
		vm.host = hostos.None()
	}
	return vm.host
}

// localZone is the host's local zone (hostos.Host.LocalZone), read once per VM: the offsets of every
// local Date reading and the zone its name is resolved for.
func (vm *VM) localZone() *time.Location {
	if vm.zone == nil {
		vm.zone = vm.Host().LocalZone()
	}
	return vm.zone
}
