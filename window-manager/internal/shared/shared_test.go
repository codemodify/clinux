package shared

import (
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	paint2d "goframework.io/graphics-paint2d"
	gles "goframework.io/graphics-paint2d-gpu-gles"
)

type nowhere struct{}

func (nowhere) PresentBuffer(*paint2d.FrameBuffer, []paint2d.Rect, int) error { return nil }
func (nowhere) PresentImage(*paint2d.Image, []paint2d.Rect) error             { return nil }

// memory is what a graphics card would have given an app.
func memory(t *testing.T, data []byte) int {
	const closeOnExec, allowSealing, addSeals, sealShrink, create = 1, 2, 1033, 2, 0x40187542
	number := map[string]uintptr{"amd64": 319, "arm64": 279}[runtime.GOARCH]
	name := append([]byte("picture"), 0)
	fd, _, e := syscall.Syscall(number, uintptr(unsafe.Pointer(&name[0])), closeOnExec|allowSealing, 0)
	if e != 0 {
		t.Fatal(e)
	}
	f := os.NewFile(fd, "picture")
	defer f.Close()
	f.Write(data)
	syscall.Syscall(syscall.SYS_FCNTL, fd, addSeals, sealShrink)
	device, err := os.OpenFile("/dev/udmabuf", os.O_RDWR, 0)
	if err != nil {
		t.Skip(err)
	}
	defer device.Close()
	order := struct {
		file, flags  uint32
		offset, size uint64
	}{uint32(fd), 1, 0, uint64(len(data))}
	out, _, e := syscall.Syscall(syscall.SYS_IOCTL, device.Fd(), create, uintptr(unsafe.Pointer(&order)))
	if e != 0 {
		t.Fatal(e)
	}
	return int(out)
}

// It needs a graphics driver, so it runs in a virtual machine only, with
// CLINUX_CARD_TEST=1 MESA_LOADER_DRIVER_OVERRIDE=swrast and /dev/udmabuf.
func TestDraw(t *testing.T) {
	if os.Getenv("CLINUX_CARD_TEST") == "" {
		t.Skip("only in a virtual machine")
	}
	painter := func() (*gles.Device, *paint2d.Context) {
		d, err := gles.NewDeviceFrames(paint2d.FramesOptions{Width: 64, Height: 64, DeviceFD: -1, Presenter: nowhere{}})
		if err != nil {
			t.Fatal(err)
		}
		return d, paint2d.NewContextDevice(d)
	}
	d, c := painter()
	card, err := New(d, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("formats %v", card.Formats())
	const w, h, stride = 64, 64, 256
	data := make([]byte, stride*h+64<<10) // blue, green, red, alpha; the left half red, the right half clear
	for i := 0; i < stride*h; i += 4 {
		if i%stride < stride/2 {
			data[i+2], data[i+3] = 255, 255
		}
	}
	fd := memory(t, data)
	see := func(c *paint2d.Context, d *gles.Device, b *paint2d.FrameBuffer) (left, right [4]byte) {
		d.BeginFrame()
		c.DrawRect(paint2d.XYWH(0, 0, 64, 64), paint2d.Fill(paint2d.RGB(0, 0, 1)))
		card.Draw(c, b, paint2d.XYWH(0, 0, w, h), paint2d.XYWH(0, 0, 64, 64))
		d.EndFrame()
		img := d.Snapshot()
		at := func(x, y int) [4]byte { return [4]byte(img.Pix[y*img.RowStride()+4*x:]) }
		return at(10, 30), at(50, 30)
	}
	red, blue, black := [4]byte{255, 0, 0, 255}, [4]byte{0, 0, 255, 255}, [4]byte{0, 0, 0, 255}
	d2, c2 := painter() // a second screen
	for _, modifier := range []uint64{paint2d.DRMFormatModLinear, paint2d.DRMFormatModInvalid} {
		for _, f := range []struct {
			fourcc uint32
			right  [4]byte
		}{{paint2d.FourccARGB8888, blue}, {paint2d.FourccXRGB8888, black}} {
			b := &paint2d.FrameBuffer{Width: w, Height: h, Fourcc: f.fourcc, Modifier: modifier, Planes: []paint2d.FramePlane{{FD: fd, Stride: stride}}}
			if err := card.Try(b); err != nil {
				t.Errorf("layout %#x: %v", modifier, err)
				continue
			}
			for i, p := range []struct {
				d *gles.Device
				c *paint2d.Context
			}{{d, c}, {d2, c2}, {d, c}} {
				if left, right := see(p.c, p.d, b); left != red || right != f.right {
					t.Errorf("format %#x, layout %#x, painter %d: %v and %v", f.fourcc, modifier, i, left, right)
				}
			}
			card.Drop(b)
		}
	}
	if len(card.textures) != 0 {
		t.Errorf("%d pictures left", len(card.textures))
	}
	bad := &paint2d.FrameBuffer{Width: w, Height: h, Fourcc: 1, Planes: []paint2d.FramePlane{{FD: fd, Stride: stride}}}
	if card.Try(bad) == nil {
		t.Error("a format that does not exist is taken")
	}
	if left, _ := see(c, d, bad); left != blue {
		t.Errorf("a refused picture shows %v", left)
	}
	b := &paint2d.FrameBuffer{Width: w, Height: h, Fourcc: paint2d.FourccARGB8888, Planes: []paint2d.FramePlane{{FD: fd, Stride: stride}}}
	if err := card.Try(b); err != nil {
		t.Fatal(err)
	}
	see(c2, d2, b)
	d2.Close()
	card.Drop(b) // after its painter has gone
}
