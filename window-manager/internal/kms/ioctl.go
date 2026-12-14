// Package kms shows pictures on screens through the kernel's display interface (DRM/KMS).
package kms

import (
	"fmt"
	"syscall"
	"unsafe"
)

// The kernel's requests and structures, from include/uapi/drm/drm.h and drm_mode.h.

const (
	objectCRTC      = 0xcccccccc
	objectConnector = 0xc0c0c0c0
	objectPlane     = 0xeeeeeeee

	capDumbBuffer     = 1
	clientUniversal   = 2
	clientAtomic      = 3
	atomicNonblock    = 0x200
	atomicAllowMode   = 0x400
	pageFlipEvent     = 1
	framebufferMods   = 2
	eventFlipComplete = 2
	connected         = 1
	modePreferred     = 1 << 3
)

type clientCap struct{ capability, value uint64 }

type resources struct {
	fbs, crtcs, connectors, encoders                 uint64
	countFBs, countCRTCs, countConnectors, countEncs uint32
	minW, maxW, minH, maxH                           uint32
}

// Mode is a size and speed a screen can show.
type Mode struct {
	clock                                       uint32
	Width, hsyncStart, hsyncEnd, htotal, hskew  uint16
	Height, vsyncStart, vsyncEnd, vtotal, vscan uint16
	vrefresh, flags, kind                       uint32
	name                                        [32]byte
}

// Refresh is how often the picture is shown, in thousandths of a hertz.
func (m Mode) Refresh() int {
	if m.htotal == 0 || m.vtotal == 0 {
		return 0
	}
	r := int64(m.clock) * 1000000 / int64(m.htotal) / int64(m.vtotal)
	if m.flags&(1<<4) != 0 { // interlaced
		r *= 2
	}
	if m.flags&(1<<5) != 0 { // each line twice
		r /= 2
	}
	return int(r)
}

// Name is the mode as system-config writes it.
func (m Mode) Name() string {
	return fmt.Sprintf("%dx%d@%.2f", m.Width, m.Height, float64(m.Refresh())/1000)
}

// Interlaced says that only every second line is sent at a time, which looks bad.
func (m Mode) Interlaced() bool { return m.flags&(1<<4) != 0 }

func (m Mode) String() string {
	return fmt.Sprintf("%dx%d at %.2f Hz", m.Width, m.Height, float64(m.Refresh())/1000)
}

type getEncoder struct{ id, kind, crtc, possibleCRTCs, possibleClones uint32 }

type getConnector struct {
	encoders, modes, props, values        uint64
	countModes, countProps, countEncoders uint32
	encoder, id, kind, kindID, connection uint32
	widthMM, heightMM, subpixel, pad      uint32
}

type getProperty struct {
	values, enums          uint64
	id, flags              uint32
	name                   [32]byte
	countValues, countEnum uint32
}

type getBlob struct {
	id, length uint32
	data       uint64
}

type createBlob struct {
	data       uint64
	length, id uint32
}

type createDumb struct {
	height, width, bpp, flags, handle, pitch uint32
	size                                     uint64
}

type mapDumb struct {
	handle, pad uint32
	offset      uint64
}

type planeResources struct {
	planes uint64
	count  uint32
	pad    uint32
}

type getPlane struct {
	id, crtc, fb, possibleCRTCs, gamma, countFormats uint32
	formats                                          uint64
}

type addFB struct {
	id, width, height, format, flags uint32
	handles, pitches, offsets        [4]uint32
	modifiers                        [4]uint64
}

type objectProperties struct {
	props, values       uint64
	count, object, kind uint32
	pad                 uint32
}

type atomic struct {
	flags, countObjects            uint32
	objects, counts, props, values uint64
	reserved, userData             uint64
}

type primeHandle struct {
	handle, flags uint32
	fd            int32
}

type closeGEM struct{ handle, pad uint32 }

const (
	write = 1
	read  = 2
)

func ioctl[T any](fd int, direction, number uintptr, arg *T) error {
	request := direction<<30 | unsafe.Sizeof(*arg)<<16 | 'd'<<8 | number
	for {
		_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), request, uintptr(unsafe.Pointer(arg)))
		if e == syscall.EINTR || e == syscall.EAGAIN {
			continue
		}
		if e != 0 {
			return e
		}
		return nil
	}
}

func address[T any](s []T) uint64 {
	if len(s) == 0 {
		return 0
	}
	return uint64(uintptr(unsafe.Pointer(&s[0])))
}
