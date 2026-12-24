package remotedesktop

import (
	"strconv"
)

// Sizes a desktop may have. The limits bound the memory it takes: guacd and the RDP client each keep several copies
// of the screen.
const (
	minSide   = 200
	maxSide   = 4096
	maxPixels = 3840 * 2160

	defaultWidth, defaultHeight = 1280, 800
)

// FitSize returns a size that a desktop can have, of the same shape where possible. RDP wants an even width.
func FitSize(width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return defaultWidth, defaultHeight
	}
	w, h := float64(min(width, 1<<16)), float64(min(height, 1<<16))
	if over := max(w, h) / maxSide; over > 1 {
		w, h = w/over, h/over
	}
	for w*h > maxPixels {
		w, h = w*0.99, h*0.99
	}
	return max(int(w), minSide) &^ 1, max(int(h), minSide)
}

// inputFilter lets through what a person does with a desktop. Everything else that guacd understands, such as
// changing the parameters of the connection or sending files, is dropped.
type inputFilter struct {
	clipboards  map[string]bool // open streams to guacd
	noClipboard bool            // none are allowed (Options.NoClipboard)
	out         []byte
	// the pointer's place by the last mouse instruction, and whether one came since Pointer was asked
	x, y  int
	moved bool
}

// maxClipboards is how many pastes may be under way.
const maxClipboards = 8

// filter takes the whole instructions of one message of the browser, and returns those for guacd. human is true if a
// person did something. The result is valid until the next call.
func (f *inputFilter) filter(message []byte) (out []byte, human bool, err error) {
	f.out = f.out[:0]
	for len(message) > 0 {
		var i []string
		if i, message, err = splitInstruction(message); err != nil {
			return nil, false, err
		}
		ok, did := f.allow(i)
		if ok {
			f.out = appendInstruction(f.out, i...)
		}
		human = human || did
	}
	return f.out, human, nil
}

// allow may change the arguments of i to ones that are allowed.
func (f *inputFilter) allow(i []string) (ok, human bool) {
	args := i[1:]
	switch i[0] {
	case "mouse":
		if len(args) < 3 || !numbers(args) {
			return false, true
		}
		// guacd and the recording get the pointer within what a screen can be
		f.x, f.y = mouseAt(args[0]), mouseAt(args[1])
		args[0], args[1] = strconv.Itoa(f.x), strconv.Itoa(f.y)
		f.moved = true
		return true, true
	case "key":
		return len(args) >= 2 && numbers(args), true
	case "size":
		if len(args) != 2 || !numbers(args) {
			return false, false
		}
		w, _ := strconv.Atoi(args[0])
		h, _ := strconv.Atoi(args[1])
		w, h = FitSize(w, h)
		args[0], args[1] = strconv.Itoa(w), strconv.Itoa(h)
		return true, false
	case "clipboard":
		if f.noClipboard || len(args) != 2 || args[1] != "text/plain" || len(f.clipboards) >= maxClipboards {
			return false, false
		}
		if f.clipboards == nil {
			f.clipboards = map[string]bool{}
		}
		f.clipboards[args[0]] = true
		return true, true
	case "blob":
		return len(args) == 2 && f.clipboards[args[0]], false
	case "end":
		ok = len(args) == 1 && f.clipboards[args[0]]
		if ok {
			delete(f.clipboards, args[0])
		}
		return ok, false
	// For what guacd sent: how fast the browser is.
	case "ack":
		return len(args) == 3 && numbers([]string{args[0], args[2]}), false
	case "sync":
		return (len(args) == 1 || len(args) == 2) && numbers(args), false
	}
	return false, false
}

// maxMouse is beyond the largest screen (FitSize) by far.
const maxMouse = 1 << 16

func mouseAt(a string) int {
	v, _ := strconv.ParseInt(a, 10, 64)
	return int(max(0, min(v, maxMouse)))
}

func numbers(args []string) bool {
	for _, a := range args {
		if _, err := strconv.ParseInt(a, 10, 64); err != nil {
			return false
		}
	}
	return true
}
