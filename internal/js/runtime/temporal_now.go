package runtime

// Temporal.Now — the namespace of current-time accessors. Wall-clock comes from Go's time.Now(); the
// system time zone is the host's (VM.localZone: $TZ in its environment, which the test262 harness
// sets to UTC, else its /etc/localtime).

import (
	"math/big"
	"time"

	"github.com/samyfodil/warp/internal/value"
)

func nowEpochNs() *big.Int { return big.NewInt(time.Now().UnixNano()) }

// systemTimeZoneId is SystemTimeZoneIdentifier() (ECMA-402): a PRIMARY time-zone identifier (or a
// UTC-offset string) naming the host zone. Resolved once per VM: it is on paths user JS can call in a
// loop, and resolving can read the host's /etc/localtime link.
func (vm *VM) systemTimeZoneId() string {
	if vm.zoneID == "" {
		vm.zoneID = vm.resolveSystemTimeZoneId(vm.localZone())
	}
	return vm.zoneID
}

func (vm *VM) resolveSystemTimeZoneId(loc *time.Location) string {
	name := loc.String()
	if name == "" || name == "Local" {
		// The host names the zone "Local" when it came from /etc/localtime, which keeps no identifier; "UTC"
		// would contradict the offsets the rest of the engine reads. Recover it from the link, else UTC.
		name = vm.Host().LocalZoneID()
	}
	if id, ok := canonicalTimeZone(name); ok {
		// SystemTimeZoneIdentifier must return a PRIMARY identifier, but canonicalTimeZone preserves a Link's
		// own spelling (a user-supplied US/Eastern resolves back unchanged), so TZ=US/Central must map to
		// "America/Chicago" here.
		return primaryTimeZone(id)
	}
	return "UTC"
}

// nowTimeZoneArg resolves an optional time-zone argument, defaulting to the system zone.
func (vm *VM) nowTimeZoneArg(v value.Value) (string, error) {
	if v == value.Undefined {
		return vm.systemTimeZoneId(), nil
	}
	return vm.toTemporalTimeZoneId(v)
}

func hostNowTimeZoneId(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return vm.AllocString(vm.systemTimeZoneId())
}

func hostNowInstant(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	return vm.createInstant(nowEpochNs())
}

func hostNowZonedDateTimeISO(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	tz, err := vm.nowTimeZoneArg(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.createZonedDateTime(nowEpochNs(), tz, value.CalISO8601)
}

func (vm *VM) nowLocalDateTime(tzArg value.Value) (isoDateTime, error) {
	tz, err := vm.nowTimeZoneArg(tzArg)
	if err != nil {
		return isoDateTime{}, err
	}
	ns := nowEpochNs()
	local := new(big.Int).Add(ns, big.NewInt(tzOffsetNs(tz, ns)))
	return epochNsToISODateTime(local), nil
}

func hostNowPlainDateTimeISO(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	dt, err := vm.nowLocalDateTime(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDateTime(dt, value.CalISO8601)
}

func hostNowPlainDateISO(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	dt, err := vm.nowLocalDateTime(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainDate(dt.isoDate, value.CalISO8601)
}

func hostNowPlainTimeISO(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	dt, err := vm.nowLocalDateTime(arg(args, 0))
	if err != nil {
		return value.Undefined, err
	}
	return vm.createPlainTime(dt.wallTime)
}

func (vm *VM) installTemporalNow(ns value.Value) error {
	now, err := vm.newObject()
	if err != nil {
		return err
	}
	if err := vm.setToStringTag(now.Ref(), "Temporal.Now"); err != nil {
		return err
	}
	if err := vm.defineMethods(now, map[string]HostFunc{
		"timeZoneId":       hostNowTimeZoneId,
		"instant":          hostNowInstant,
		"plainDateTimeISO": hostNowPlainDateTimeISO,
		"plainDateISO":     hostNowPlainDateISO,
		"plainTimeISO":     hostNowPlainTimeISO,
		"zonedDateTimeISO": hostNowZonedDateTimeISO,
	}); err != nil {
		return err
	}
	if err := vm.setMethodLengths(now.Ref(), map[string]int{
		"timeZoneId": 0, "instant": 0, "plainDateTimeISO": 0, "plainDateISO": 0, "plainTimeISO": 0, "zonedDateTimeISO": 0,
	}); err != nil {
		return err
	}
	return vm.setHidden(ns, "Now", now)
}
