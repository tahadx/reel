package telemetry

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"unsafe"

	"golang.org/x/sys/unix"
)

// Evdev event types and codes.
const (
	evSyn = 0x00
	evKey = 0x01
	evRel = 0x02
	evAbs = 0x03

	relX         = 0x00
	relY         = 0x01
	relWheel     = 0x08
	relWheelHi   = 0x0b
	absX         = 0x00
	absY         = 0x01
	absMTPosX    = 0x35
	absMTPosY    = 0x36
	synReport    = 0x00
	btnLeft      = 0x110
	btnRight     = 0x111
	btnMiddle    = 0x112
	btnToolTwo   = 0x14d
	btnToolThree = 0x14e
	btnToolFour  = 0x14f
	btnToolFive  = 0x148
	btnTouch     = 0x14a
)

const (
	// The longest contact that still counts as a tap.
	tapMaxSecs = 0.3
	// Contact movement (in raw touchpad units) that turns a tap into a drag.
	tapSlop = 60.0
	// Wait for the compositor to move the cursor onto a tap.
	tapSettle = 15 * time.Millisecond
	// Capability bitmaps are queried in eight 64-bit words, covering codes up
	// to 511, including BTN_TOUCH.
	capabilityWords = 8
	syncInterval    = 100 * time.Millisecond
	pollTimeoutMS   = 10
	inputEventSize  = 24
	inputEventBatch = 64
)

// inputEvent is one evdev event as the kernel writes it on 64-bit Linux:
// timeval (16 bytes), type, code, value.
type inputEvent struct {
	Type  uint16
	Code  uint16
	Value int32
}

func decodeInputEvent(raw []byte) inputEvent {
	return inputEvent{
		Type:  binary.NativeEndian.Uint16(raw[16:]),
		Code:  binary.NativeEndian.Uint16(raw[18:]),
		Value: int32(binary.NativeEndian.Uint32(raw[20:])),
	}
}

// pointerCaps is what a device can report.
type pointerCaps struct {
	relative bool
	absolute bool
	touch    bool
}

type inputDevice struct {
	file *os.File
	name string
	caps pointerCaps
	tap  tapState
}

// discoverInputDevices opens every pointer event node it can.
func discoverInputDevices(byID, eventDir string) ([]*inputDevice, SourceError) {
	byIDPaths := readDirSorted(byID, func(name string) bool {
		return strings.HasSuffix(name, "-event-mouse")
	})
	eventPaths := readDirSorted(eventDir, func(name string) bool {
		rest, found := strings.CutPrefix(name, "event")
		if !found || rest == "" {
			return false
		}
		for _, ch := range rest {
			if ch < '0' || ch > '9' {
				return false
			}
		}
		return true
	})

	seen := make(map[string]bool)
	permissionDenied := false
	openedAny := false
	candidates := 0
	// Watch both: by-id only lists USB mice, so a laptop touchpad (an i2c
	// device) exists only as a raw event node.
	devices := openInputCandidates(byIDPaths, seen, &permissionDenied, &openedAny, &candidates)
	devices = append(devices, openInputCandidates(eventPaths, seen, &permissionDenied, &openedAny, &candidates)...)
	if len(devices) > 0 {
		return devices, ""
	}
	return nil, classifySourceError(permissionDenied, candidates, openedAny)
}

func openInputCandidates(
	paths []string,
	seen map[string]bool,
	permissionDenied *bool,
	openedAny *bool,
	candidates *int,
) []*inputDevice {
	var devices []*inputDevice
	for _, path := range paths {
		key := path
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			key = resolved
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		// Opening every event node costs several milliseconds each. The
		// capability files answer the same question without opening the node;
		// sysfs is only a prefilter, so the evdev ioctls still confirm.
		if candidate, ok := sysfsPointerCandidate(path); ok && !candidate {
			continue
		}
		*candidates++
		fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
		if err != nil {
			if errors.Is(err, unix.EACCES) || errors.Is(err, unix.EPERM) {
				*permissionDenied = true
			}
			continue
		}
		*openedAny = true
		file := os.NewFile(uintptr(fd), path)
		caps, ok := pointerCapsOf(file)
		if !ok {
			_ = file.Close()
			continue
		}
		devices = append(devices, &inputDevice{
			file: file,
			name: deviceName(path),
			caps: caps,
		})
	}
	return devices
}

func readDirSorted(dir string, keep func(string) bool) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	paths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if keep(entry.Name()) {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	sort.Strings(paths)
	return paths
}

func classifySourceError(permissionDenied bool, candidates int, openedAny bool) SourceError {
	if permissionDenied {
		return SourceErrorInputGroup
	}
	if candidates == 0 || openedAny {
		return SourceErrorNoDevice
	}
	return SourceErrorOpenFailed
}

// pointerCapsOf reports what a pointer device can report, or ok=false when the
// node is not a pointer.
func pointerCapsOf(file *os.File) (pointerCaps, bool) {
	types := capabilityBits(file, 0)
	if !hasCapability(types, evKey) {
		return pointerCaps{}, false
	}
	relative := hasCapability(types, evRel) &&
		hasCapability(capabilityBits(file, evRel), relX) &&
		hasCapability(capabilityBits(file, evRel), relY)
	absoluteBits := capabilityBits(file, evAbs)
	absolute := hasCapability(types, evAbs) &&
		(hasCapability(absoluteBits, absX) || hasCapability(absoluteBits, absMTPosX)) &&
		(hasCapability(absoluteBits, absY) || hasCapability(absoluteBits, absMTPosY))
	if !relative && !absolute {
		return pointerCaps{}, false
	}
	keys := capabilityBits(file, evKey)
	touch := hasCapability(keys, btnTouch)
	if !touch && !hasCapability(keys, btnLeft) {
		return pointerCaps{}, false
	}
	return pointerCaps{relative: relative, absolute: absolute, touch: touch}, true
}

func capabilityBits(file *os.File, ev uint32) [capabilityWords]uint64 {
	var bits [capabilityWords]uint64
	length := uint64(unsafe.Sizeof(bits))
	// Linux _IOC(_IOC_READ, 'E', 0x20+ev, length), the EVIOCGBIT request.
	request := (uint64(2) << 30) | (length << 16) | (uint64('E') << 8) | (0x20 + uint64(ev))
	_, _, errno := unix.Syscall(
		unix.SYS_IOCTL,
		file.Fd(),
		uintptr(request),
		uintptr(unsafe.Pointer(&bits[0])),
	)
	if errno != 0 {
		return [capabilityWords]uint64{}
	}
	return bits
}

func hasCapability(bits [capabilityWords]uint64, code uint16) bool {
	word := int(code) / 64
	bit := uint(code) % 64
	if word < 0 || word >= len(bits) {
		return false
	}
	return bits[word]&(uint64(1)<<bit) != 0
}

// sysfsPointerCandidate reports whether /sys/class/input says this node could
// be a pointer, without opening it.
func sysfsPointerCandidate(path string) (bool, bool) {
	node := filepath.Base(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		node = filepath.Base(resolved)
	}
	caps := filepath.Join("/sys/class/input", node, "device/capabilities")
	keys, ok := readCapabilityBits(filepath.Join(caps, "key"))
	if !ok {
		return false, false
	}
	relative, ok := readCapabilityBits(filepath.Join(caps, "rel"))
	if !ok {
		return false, false
	}
	absolute, ok := readCapabilityBits(filepath.Join(caps, "abs"))
	if !ok {
		return false, false
	}
	hasButton := bitmapHas(keys, btnLeft) || bitmapHas(keys, btnTouch)
	hasRelative := bitmapHas(relative, relX) && bitmapHas(relative, relY)
	hasAbsolute := (bitmapHas(absolute, absX) || bitmapHas(absolute, absMTPosX)) &&
		(bitmapHas(absolute, absY) || bitmapHas(absolute, absMTPosY))
	return hasButton && (hasRelative || hasAbsolute), true
}

// readCapabilityBits parses a sysfs bitmap such as `ff0000 0 0 0 0`. The
// kernel prints the most significant word first, so reverse it into bit order.
func readCapabilityBits(path string) ([]uint64, bool) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	fields := strings.Fields(string(text))
	words := make([]uint64, 0, len(fields))
	for _, field := range fields {
		word, err := strconv.ParseUint(field, 16, 64)
		if err != nil {
			return nil, false
		}
		words = append(words, word)
	}
	for left, right := 0, len(words)-1; left < right; left, right = left+1, right-1 {
		words[left], words[right] = words[right], words[left]
	}
	return words, true
}

func bitmapHas(bits []uint64, code uint16) bool {
	word := int(code) / 64
	bit := uint(code) % 64
	if word < 0 || word >= len(bits) {
		return false
	}
	return bits[word]&(uint64(1)<<bit) != 0
}

// deviceName is the human name of an event node, for the take log.
func deviceName(path string) string {
	node := filepath.Base(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		node = filepath.Base(resolved)
	}
	text, err := os.ReadFile(filepath.Join("/sys/class/input", node, "device/name"))
	if err == nil {
		name := strings.TrimSpace(string(text))
		if name != "" {
			return name
		}
	}
	return node
}
