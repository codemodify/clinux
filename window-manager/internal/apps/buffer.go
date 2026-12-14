package apps

import (
	"image"
	"runtime/debug"
	"syscall"

	"github.com/codemodify/codalinux/window-manager/internal/wire"
	paint2d "goframework.io/graphics-paint2d"
	wayland "goframework.io/system-wayland"
)

// pool is memory an app shares with the display.
type pool struct {
	data []byte
	fd   int
	uses int // the pool itself and each buffer in it
}

func (p *pool) drop() {
	if p.uses--; p.uses == 0 {
		syscall.Munmap(p.data)
		syscall.Close(p.fd)
	}
}

// buffer is a picture in a pool.
type buffer struct {
	object                *wire.Object
	pool                  *pool
	offset, width, height int
	stride                int
	opaque                bool

	shared *paint2d.FrameBuffer // in the card's memory instead of a pool
	uses   int                  // of it: the object, and surfaces that show it
}

// What wl_shm's error event can say.
const (
	shmFormat = 0
	shmStride = 1
	shmFD     = 2
)

func bindShm(o *wire.Object) {
	o.Send("format", uint32(wayland.WlShmFormatArgb8888))
	o.Send("format", uint32(wayland.WlShmFormatXrgb8888))
	o.Handle = func(r *wire.Request) {
		if r.Name != "create_pool" {
			return
		}
		fd, size := r.FD(1), r.Int(2)
		data, err := mapped(fd, size)
		if err != nil {
			syscall.Close(fd)
			o.Error(shmFD, "cannot use this memory: %v", err)
			return
		}
		p := &pool{data: data, fd: fd, uses: 1}
		made := r.Made(0)
		made.Gone = p.drop
		made.Handle = func(r *wire.Request) { p.request(r) }
	}
}

func mapped(fd, size int) ([]byte, error) {
	if size <= 0 {
		return nil, syscall.EINVAL
	}
	return syscall.Mmap(fd, 0, size, syscall.PROT_READ, syscall.MAP_SHARED)
}

func (p *pool) request(r *wire.Request) {
	switch r.Name {
	case "resize":
		if r.Int(0) < len(p.data) {
			r.Object.Error(shmFD, "a pool cannot shrink")
			return
		}
		data, err := mapped(p.fd, r.Int(0))
		if err != nil {
			r.Object.Error(shmFD, "cannot use this memory: %v", err)
			return
		}
		syscall.Munmap(p.data)
		p.data = data
	case "create_buffer":
		b := &buffer{object: r.Made(0), pool: p, offset: r.Int(1), width: r.Int(2), height: r.Int(3), stride: r.Int(4)}
		switch r.Uint(5) {
		case wayland.WlShmFormatArgb8888:
		case wayland.WlShmFormatXrgb8888:
			b.opaque = true
		default:
			r.Object.Error(shmFormat, "pixel format %#x is not known", r.Uint(5))
			return
		}
		if b.offset < 0 || b.width <= 0 || b.height <= 0 || b.stride < 4*b.width || b.offset+b.stride*b.height > len(p.data) {
			r.Object.Error(shmStride, "a picture of %dx%d does not fit the pool", b.width, b.height)
			return
		}
		p.uses++
		b.object.Data = b
		b.object.Gone = p.drop
	}
}

// copyTo copies the areas of b that changed. It fails when the app took the memory back.
func (b *buffer) copyTo(img *paint2d.Image, areas []image.Rectangle) (ok bool) {
	// Reading memory an app has cut off is a fault, which must not end the display.
	defer debug.SetPanicOnFault(debug.SetPanicOnFault(true))
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	from, stride := b.pool.data[b.offset:], img.RowStride()
	for _, r := range areas {
		r = r.Intersect(image.Rect(0, 0, b.width, b.height))
		if r.Empty() {
			continue
		}
		for y := r.Min.Y; y < r.Max.Y; y++ {
			swap(img.Pix[y*stride+4*r.Min.X:y*stride+4*r.Max.X], from[y*b.stride+4*r.Min.X:], b.opaque)
		}
		img.TouchRect(paint2d.XYWH(float32(r.Min.X), float32(r.Min.Y), float32(r.Dx()), float32(r.Dy())))
	}
	return true
}
