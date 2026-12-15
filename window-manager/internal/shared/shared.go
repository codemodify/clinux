// Package shared reads pictures that apps have left in the graphics card's memory.
package shared

import (
	"fmt"
	"log"
	"runtime"
	"strings"
	"unsafe"

	paint2d "goframework.io/graphics-paint2d"
	gles "goframework.io/graphics-paint2d-gpu-gles"
	dl "goframework.io/system-native-dl"
)

// Card makes pictures of apps drawable on the screens' painters.
type Card struct {
	node     uint64
	first    *gles.Device
	formats  []paint2d.FrameFormat
	textures map[*paint2d.FrameBuffer]map[*gles.Device]*texture
	// copies are pictures read back by the first card, for painters that cannot read the
	// memory themselves: another card, or the processor.
	copies map[*paint2d.FrameBuffer]*copied

	createImage, destroyImage, imageTarget   uintptr
	genTextures, bindTexture, deleteTextures uintptr
	texParameter, getError, getEGLError      uintptr
}

type copied struct {
	img   *paint2d.Image
	stale bool
}

type texture struct {
	name    uint32
	foreign *paint2d.ForeignTexture // nil if the card cannot read the picture
}

const (
	glTexture2D     = 0x0DE1
	glMagFilter     = 0x2800
	glMinFilter     = 0x2801
	glWrapS         = 0x2802
	glWrapT         = 0x2803
	glLinear        = 0x2601
	glClampToEdge   = 0x812F
	eglExtensions   = 0x3055
	eglWidth        = 0x3057
	eglHeight       = 0x3056
	eglNone         = 0x3038
	eglFourcc       = 0x3271
	eglLinuxDMABuf  = 0x3270
	importExtension = "EGL_EXT_image_dma_buf_import"
)

// For each part of a picture: its file, offset, length of a row, and layout in two halves.
var planeKeys = [4][5]int32{
	{0x3272, 0x3273, 0x3274, 0x3443, 0x3444},
	{0x3275, 0x3276, 0x3277, 0x3445, 0x3446},
	{0x3278, 0x3279, 0x327A, 0x3447, 0x3448},
	{0x3440, 0x3441, 0x3442, 0x3449, 0x344A},
}

func fourcc(s string) uint32 {
	return uint32(s[0]) | uint32(s[1])<<8 | uint32(s[2])<<16 | uint32(s[3])<<24
}

// New finds out what the card behind a painter can read. node is the card's number.
func New(d *gles.Device, node uint64) (*Card, error) {
	lib, err := dl.Open("libEGL.so.1")
	if err != nil {
		return nil, err
	}
	find := lib.Symbol("eglGetProcAddress")
	if find == 0 {
		return nil, fmt.Errorf("libEGL has no eglGetProcAddress")
	}
	c := &Card{node: node, first: d, textures: map[*paint2d.FrameBuffer]map[*gles.Device]*texture{}, copies: map[*paint2d.FrameBuffer]*copied{}}
	var queryString, queryFormats, queryModifiers uintptr
	for name, fn := range map[string]*uintptr{
		"eglQueryString": &queryString, "eglGetError": &c.getEGLError,
		"eglCreateImageKHR": &c.createImage, "eglDestroyImageKHR": &c.destroyImage,
		"glEGLImageTargetTexture2DOES": &c.imageTarget,
		"glGenTextures":                &c.genTextures, "glBindTexture": &c.bindTexture, "glDeleteTextures": &c.deleteTextures,
		"glTexParameteri": &c.texParameter, "glGetError": &c.getError,
	} {
		text := dl.CString(name)
		*fn = dl.Call(find, uintptr(unsafe.Pointer(text)))
		runtime.KeepAlive(text)
		if *fn == 0 {
			return nil, fmt.Errorf("the graphics driver has no %s", name)
		}
	}
	display, _, _ := d.EGLHandles()
	known := " " + dl.GoString(dl.Call(queryString, display, eglExtensions)) + " "
	if !strings.Contains(known, " "+importExtension+" ") {
		return nil, fmt.Errorf("the graphics driver has no %s", importExtension)
	}
	wanted := []uint32{paint2d.FourccARGB8888, paint2d.FourccXRGB8888}
	for _, s := range []string{"AB24", "XB24", "AR30", "XR30", "AB30", "XB30"} {
		wanted = append(wanted, fourcc(s))
	}
	if !strings.Contains(known, " "+importExtension+"_modifiers ") {
		for _, f := range wanted[:2] {
			c.formats = append(c.formats, paint2d.FrameFormat{Fourcc: f, Modifiers: []uint64{paint2d.DRMFormatModInvalid}})
		}
		return c, nil
	}
	for name, fn := range map[string]*uintptr{"eglQueryDmaBufFormatsEXT": &queryFormats, "eglQueryDmaBufModifiersEXT": &queryModifiers} {
		text := dl.CString(name)
		*fn = dl.Call(find, uintptr(unsafe.Pointer(text)))
		runtime.KeepAlive(text)
		if *fn == 0 {
			return nil, fmt.Errorf("the graphics driver has no %s", name)
		}
	}
	var count int32
	offered := make([]int32, 256)
	dl.Call(queryFormats, display, uintptr(len(offered)), uintptr(unsafe.Pointer(&offered[0])), uintptr(unsafe.Pointer(&count)))
	for _, f := range wanted {
		there := false
		for _, o := range offered[:min(int(count), len(offered))] {
			there = there || uint32(o) == f
		}
		if !there {
			continue
		}
		layouts, only, n := make([]uint64, 256), make([]uint32, 256), int32(0)
		dl.Call(queryModifiers, display, uintptr(f), uintptr(len(layouts)), uintptr(unsafe.Pointer(&layouts[0])), uintptr(unsafe.Pointer(&only[0])), uintptr(unsafe.Pointer(&n)))
		format := paint2d.FrameFormat{Fourcc: f}
		for i := range min(int(n), len(layouts)) {
			if only[i] == 0 && layouts[i] != paint2d.DRMFormatModInvalid { // an ordinary texture can have it
				format.Modifiers = append(format.Modifiers, layouts[i])
			}
		}
		// Last, the layout that the driver knows without being told.
		format.Modifiers = append(format.Modifiers, paint2d.DRMFormatModInvalid)
		c.formats = append(c.formats, format)
	}
	runtime.KeepAlive(offered)
	return c, nil
}

func (c *Card) Node() uint64                   { return c.node }
func (c *Card) Formats() []paint2d.FrameFormat { return c.formats }

func (c *Card) Try(b *paint2d.FrameBuffer) error {
	t, err := c.load(c.first, b)
	if err != nil {
		return err
	}
	c.textures[b] = map[*gles.Device]*texture{c.first: t}
	return nil
}

func (c *Card) Draw(to *paint2d.Context, b *paint2d.FrameBuffer, part, area paint2d.Rect) {
	if c.textures[b] == nil {
		return
	}
	if d, ok := to.Device().(*gles.Device); ok {
		t := c.textures[b][d]
		if t == nil {
			var err error
			if t, err = c.load(d, b); err != nil {
				log.Printf("a picture of an app, read back by the first card instead: %v", err)
				t = &texture{}
			}
			c.textures[b][d] = t
		}
		if t.foreign != nil {
			to.DrawForeign(t.foreign, part, area)
			return
		}
	}
	if img := c.copy(b); img != nil {
		to.DrawImageRect(img, part, area)
	}
}

// Changed says the app has drawn the picture anew.
func (c *Card) Changed(b *paint2d.FrameBuffer) {
	if cp := c.copies[b]; cp != nil {
		cp.stale = true
	}
}

// copy is the picture in ordinary memory, read by the first card when it has changed.
func (c *Card) copy(b *paint2d.FrameBuffer) *paint2d.Image {
	cp := c.copies[b]
	if cp == nil {
		cp = &copied{stale: true}
		c.copies[b] = cp
	}
	if !cp.stale {
		return cp.img
	}
	t := c.textures[b][c.first]
	if t == nil || t.foreign == nil {
		return nil
	}
	if err := c.first.Resize(b.Width, b.Height); err != nil {
		log.Printf("read a picture of an app: %v", err)
		return nil
	}
	if err := c.first.BeginFrame(); err != nil {
		log.Printf("read a picture of an app: %v", err)
		return nil
	}
	whole := paint2d.XYWH(0, 0, float32(b.Width), float32(b.Height))
	ctx := paint2d.NewContextDevice(c.first)
	ctx.Clear(paint2d.RGBA(0, 0, 0, 0))
	ctx.DrawForeign(t.foreign, whole, whole)
	if err := c.first.EndFrame(); err != nil {
		log.Printf("read a picture of an app: %v", err)
		return nil
	}
	cp.img, cp.stale = c.first.Image(), false
	return cp.img
}

func (c *Card) Drop(b *paint2d.FrameBuffer) {
	for d, t := range c.textures[b] {
		if t.foreign == nil || !t.foreign.Valid() {
			continue // the painter has gone, and the texture with it
		}
		d.ReleaseForeign(t.foreign)
		if d.MakeCurrent() == nil {
			dl.Call(c.deleteTextures, 1, uintptr(unsafe.Pointer(&t.name)))
		}
	}
	delete(c.textures, b)
	delete(c.copies, b)
}

// load makes a texture that reads the picture's memory.
func (c *Card) load(d *gles.Device, b *paint2d.FrameBuffer) (*texture, error) {
	if err := d.MakeCurrent(); err != nil {
		return nil, err
	}
	display, _, _ := d.EGLHandles()
	list := []int32{eglWidth, int32(b.Width), eglHeight, int32(b.Height), eglFourcc, int32(b.Fourcc)}
	for i, p := range b.Planes {
		k := planeKeys[i]
		list = append(list, k[0], int32(p.FD), k[1], int32(p.Offset), k[2], int32(p.Stride))
		if b.Modifier != paint2d.DRMFormatModInvalid {
			list = append(list, k[3], int32(uint32(b.Modifier)), k[4], int32(uint32(b.Modifier>>32)))
		}
	}
	list = append(list, eglNone)
	img := dl.Call(c.createImage, display, 0, eglLinuxDMABuf, 0, uintptr(unsafe.Pointer(&list[0])))
	runtime.KeepAlive(list)
	if img == 0 {
		return nil, fmt.Errorf("the card cannot read format %#x with layout %#x (%#x)", b.Fourcc, b.Modifier, uint32(dl.Call(c.getEGLError)))
	}
	defer dl.Call(c.destroyImage, display, img) // the texture keeps the memory
	for i := 0; i < 16 && uint32(dl.Call(c.getError)) != 0; i++ {
		// forget what went wrong before
	}
	t := &texture{}
	dl.Call(c.genTextures, 1, uintptr(unsafe.Pointer(&t.name)))
	dl.Call(c.bindTexture, glTexture2D, uintptr(t.name))
	for _, set := range [][2]uintptr{{glMinFilter, glLinear}, {glMagFilter, glLinear}, {glWrapS, glClampToEdge}, {glWrapT, glClampToEdge}} {
		dl.Call(c.texParameter, glTexture2D, set[0], set[1])
	}
	dl.Call(c.imageTarget, glTexture2D, img)
	code := uint32(dl.Call(c.getError))
	dl.Call(c.bindTexture, glTexture2D, 0)
	var err error
	if code != 0 {
		err = fmt.Errorf("the card cannot draw format %#x with layout %#x (%#x)", b.Fourcc, b.Modifier, code)
	} else {
		t.foreign, err = d.AdoptTexture(t.name, b.Width, b.Height)
	}
	if err != nil {
		dl.Call(c.deleteTextures, 1, uintptr(unsafe.Pointer(&t.name)))
		return nil, err
	}
	return t, nil
}
