package apps

import "encoding/binary"

// swap copies pixels, from blue-green-red as apps have them to red-green-blue.
func swap(to, from []byte, opaque bool) {
	le, solid := binary.LittleEndian, uint32(0)
	if opaque {
		solid = 0xff000000
	}
	from = from[:len(to)]
	for len(to) >= 8 && len(from) >= 8 {
		p := le.Uint64(from)
		const red, blue = 0x000000ff000000ff, 0x00ff000000ff0000
		p = p&^(red|blue) | p>>16&red | p<<16&blue | uint64(solid)<<32 | uint64(solid)
		le.PutUint64(to, p)
		to, from = to[8:], from[8:]
	}
	if len(to) >= 4 && len(from) >= 4 {
		p := le.Uint32(from)
		le.PutUint32(to, p&0xff00ff00|p>>16&0xff|p&0xff<<16|solid)
	}
}

// move copies pixels to or from an app's memory. rgba says they are in red-green-blue
// order there too, and need no swap; opaque, that the alpha the app gives is to be ignored.
func move(to, from []byte, rgba, opaque bool) {
	if !rgba {
		swap(to, from, opaque)
		return
	}
	n := copy(to, from)
	if !opaque {
		return
	}
	le := binary.LittleEndian
	to = to[:n]
	for len(to) >= 8 {
		le.PutUint64(to, le.Uint64(to)|0xff000000ff000000)
		to = to[8:]
	}
	if len(to) >= 4 {
		to[3] = 0xff
	}
}
