package applyexec

import (
	"fmt"
	"github.com/codemodify/codalinux/core/system-config/internal/protocol"
	"strings"
)

// ValidatePlan is side-effect free. Every operation is checked before any
// authorization prompt, command or configuration write occurs.
func ValidatePlan(p protocol.Plan) error {
	if len(p.Ops) > 128 {
		return fmt.Errorf("too many settings operations")
	}
	for i, op := range p.Ops {
		if err := validateOp(op); err != nil {
			return fmt.Errorf("operation %d (%s): %w", i, op.Type, err)
		}
	}
	return nil
}

func validateOp(o protocol.PlanOp) error {
	if !protocol.AllowedOp(o.Type) {
		return fmt.Errorf("refused: unknown operation")
	}
	checks := []error{}
	switch o.Type {
	case protocol.OpDisplayScale, protocol.OpDisplayMode, protocol.OpDisplayPosition:
		if o.Output == "" || len(o.Output) > 128 || len(o.Mode) > 128 || strings.ContainsAny(o.Output+o.Mode, "\x00\r\n") {
			return fmt.Errorf("invalid output or mode")
		}
		checks = append(checks, checkPosition(o.Position))
	case protocol.OpNetIfaceEnable, protocol.OpNetWiFiDisconnect:
		checks = append(checks, checkIface(o.Device))
	case protocol.OpNetIfaceMethod:
		checks = append(checks, checkIface(o.Device), checkMethod(o.Method), checkCIDR(o.Address), checkIP(o.Gateway))
		for _, s := range o.DNS {
			checks = append(checks, checkIP(s))
		}
		for _, s := range o.Search {
			checks = append(checks, checkSearch(s))
		}
	case protocol.OpNetWiFiConnect:
		checks = append(checks, checkIface(o.Device), checkSSID(o.SSID), checkPSK(o.PSK))
	case protocol.OpAudioDefaultSink, protocol.OpAudioDefaultSource, protocol.OpAudioVolume, protocol.OpAudioMute:
		id := o.ID
		if id == "" {
			id = o.Name
		}
		checks = append(checks, checkNodeID(id))
	case protocol.OpBTPair, protocol.OpBTConnect, protocol.OpBTDisconnect, protocol.OpBTTrust:
		addr := o.Device
		if addr == "" {
			addr = o.AddressBT
		}
		checks = append(checks, checkBT(addr), checkPIN(o.PIN), checkPIN(o.Value))
	case protocol.OpInputKeymap, protocol.OpInputKBLayout, protocol.OpLocaleKeymap:
		checks = append(checks, checkKeymap(o.Value))
	case protocol.OpDateTimeTimezone:
		checks = append(checks, checkTZ(o.Value))
	case protocol.OpDateTimeTime:
		checks = append(checks, checkTime(o.Value))
	case protocol.OpLocaleLang:
		checks = append(checks, checkLang(o.Value))
	case protocol.OpPowerBrightness:
		name := o.ID
		if name == "" {
			name = o.Name
		}
		if !reBacklight.MatchString(name) {
			return fmt.Errorf("invalid backlight")
		}
	case protocol.OpPowerLid:
		if !reLid.MatchString(o.Value) {
			return fmt.Errorf("invalid lid action")
		}
	case protocol.OpPrinterDefault, protocol.OpPrinterEnable:
		checks = append(checks, checkPrinter(o.Name))
	case protocol.OpUserShell:
		checks = append(checks, checkUser(o.Name), checkShell(o.Value))
	case protocol.OpStorageMount, protocol.OpStorageUnmount:
		checks = append(checks, checkBlock(o.Device))
		if o.Type == protocol.OpStorageUnmount && systemMount(o.Value) {
			return fmt.Errorf("refused: system mount cannot be unmounted")
		}
	}
	for _, err := range checks {
		if err != nil {
			return err
		}
	}
	return nil
}
