package main

/*
#cgo LDFLAGS: -lX11 -lXi
#include <stdlib.h>
#include <X11/Xlib.h>
#include <X11/XKBlib.h>
#include <X11/extensions/XInput2.h>

extern void goXIOError(void);

static int ioErrorHandler(Display *d) { goXIOError(); return 0; }

static void installIOErrorHandler(void) { XSetIOErrorHandler(ioErrorHandler); }

// selectRawEvents subscribes to raw key/button events of all master devices
// on the root window. Raw events are delivered even while other clients hold
// grabs, and they do not take the input away from other applications.
static int selectRawEvents(Display *d, int *opcode) {
	int ev, err;
	if (!XQueryExtension(d, "XInputExtension", opcode, &ev, &err)) return -1;
	int major = 2, minor = 2;
	if (XIQueryVersion(d, &major, &minor) != Success) return -2;

	unsigned char m[XIMaskLen(XI_LASTEVENT)] = {0};
	XIEventMask mask;
	mask.deviceid = XIAllMasterDevices;
	mask.mask_len = sizeof(m);
	mask.mask = m;
	XISetMask(m, XI_RawKeyPress);
	XISetMask(m, XI_RawKeyRelease);
	XISetMask(m, XI_RawButtonPress);
	XISetMask(m, XI_RawButtonRelease);
	XISelectEvents(d, DefaultRootWindow(d), &mask, 1);
	XFlush(d);
	return 0;
}

// nextRawEvent blocks until the next event. Returns 1 key press, 2 key release,
// 3 button press, 4 button release, 0 anything else; *detail gets the code.
static int nextRawEvent(Display *d, int opcode, int *detail) {
	XEvent ev;
	XNextEvent(d, &ev);
	XGenericEventCookie *c = &ev.xcookie;
	int r = 0;
	if (c->type == GenericEvent && c->extension == opcode && XGetEventData(d, c)) {
		*detail = ((XIRawEvent *)c->data)->detail;
		switch (c->evtype) {
		case XI_RawKeyPress:      r = 1; break;
		case XI_RawKeyRelease:    r = 2; break;
		case XI_RawButtonPress:   r = 3; break;
		case XI_RawButtonRelease: r = 4; break;
		}
		XFreeEventData(d, c);
	}
	return r;
}

static KeySym keycodeToKeysym(Display *d, int kc) { return XkbKeycodeToKeysym(d, kc, 0, 0); }
*/
import "C"

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unsafe"
)

// inputEvent is a press or release of a key (by keycode) or mouse button.
type inputEvent struct {
	button bool
	code   int
	down   bool
}

// Trigger describes which keys/buttons act as the push-to-talk key.
type Trigger struct {
	button bool
	codes  map[int]bool
}

func (t Trigger) matches(e inputEvent) bool { return e.button == t.button && t.codes[e.code] }

// Input listens to global keyboard and mouse events through XInput2.
type Input struct {
	dpy    *C.Display
	opcode C.int
}

var (
	xLost     = make(chan struct{})
	xLostOnce sync.Once
)

// goXIOError is called by Xlib when the X connection breaks. Xlib exits the
// process as soon as the handler returns, so tell the main loop and block
// forever: the main loop restores the volumes and exits.
//
//export goXIOError
func goXIOError() {
	xLostOnce.Do(func() { close(xLost) })
	select {}
}

func openInput() (*Input, error) {
	C.installIOErrorHandler()
	dpy := C.XOpenDisplay(nil)
	if dpy == nil {
		return nil, errors.New("cannot open the X display (is DISPLAY set? Wayland sessions are not supported)")
	}
	in := &Input{dpy: dpy}
	switch C.selectRawEvents(dpy, &in.opcode) {
	case -1:
		return nil, errors.New("the X server does not support the XInput extension")
	case -2:
		return nil, errors.New("the X server does not support XInput 2.2")
	}
	return in, nil
}

// resolve parses a trigger spec: an X keysym name ("F12", "Control_R"),
// "keycode:N" or "button:N" (mouse button, e.g. 8/9 for side buttons).
func (in *Input) resolve(spec string) (Trigger, error) {
	lower := strings.ToLower(spec)
	for _, p := range []struct {
		prefix   string
		button   bool
		min, max int
	}{{"keycode:", false, 8, 255}, {"button:", true, 1, 255}} {
		if rest, ok := strings.CutPrefix(lower, p.prefix); ok {
			n, err := strconv.Atoi(rest)
			if err != nil || n < p.min || n > p.max {
				return Trigger{}, fmt.Errorf("invalid %s value %q (must be %d-%d)", strings.TrimSuffix(p.prefix, ":"), rest, p.min, p.max)
			}
			return Trigger{button: p.button, codes: map[int]bool{n: true}}, nil
		}
	}

	cs := C.CString(spec)
	defer C.free(unsafe.Pointer(cs))
	sym := C.XStringToKeysym(cs)
	if sym == C.NoSymbol {
		return Trigger{}, fmt.Errorf("unknown key name %q (names are case sensitive; run `ptt --detect` to find yours)", spec)
	}
	// A keysym may be on several keycodes; accept all of them.
	codes := map[int]bool{}
	var minKC, maxKC C.int
	C.XDisplayKeycodes(in.dpy, &minKC, &maxKC)
	var perKC C.int
	syms := C.XGetKeyboardMapping(in.dpy, C.KeyCode(minKC), maxKC-minKC+1, &perKC)
	if syms != nil {
		all := unsafe.Slice(syms, int(maxKC-minKC+1)*int(perKC))
		for i, s := range all {
			if s == sym {
				codes[int(minKC)+i/int(perKC)] = true
			}
		}
		C.XFree(unsafe.Pointer(syms))
	}
	if len(codes) == 0 {
		return Trigger{}, fmt.Errorf("key %q is not on the current keyboard layout (run `ptt --detect`)", spec)
	}
	return Trigger{codes: codes}, nil
}

// listen delivers input events on the returned channel. It must be the only
// user of the display once started.
func (in *Input) listen() <-chan inputEvent {
	ch := make(chan inputEvent, 64)
	go func() {
		var detail C.int
		for {
			switch C.nextRawEvent(in.dpy, in.opcode, &detail) {
			case 1:
				ch <- inputEvent{code: int(detail), down: true}
			case 2:
				ch <- inputEvent{code: int(detail), down: false}
			case 3:
				ch <- inputEvent{button: true, code: int(detail), down: true}
			case 4:
				ch <- inputEvent{button: true, code: int(detail), down: false}
			}
		}
	}()
	return ch
}

// keyName returns the keysym name of a keycode ("" if none).
func (in *Input) keyName(kc int) string {
	sym := C.keycodeToKeysym(in.dpy, C.int(kc))
	if sym == C.NoSymbol {
		return ""
	}
	s := C.XKeysymToString(sym)
	if s == nil {
		return ""
	}
	return C.GoString(s)
}

// detect waits for a key or mouse button press and prints the --key value for it.
func (in *Input) detect() error {
	fmt.Println("Press the key (or mouse button) you want to use for push-to-talk...")
	// Resolve key names before listen() takes over the display.
	names := map[int]string{}
	for kc := 8; kc < 256; kc++ {
		names[kc] = in.keyName(kc)
	}
	events := in.listen()
	for {
		select {
		case <-xLost:
			return errors.New("lost connection to the X server")
		case e := <-events:
			if !e.down {
				continue
			}
			var spec string
			if e.button {
				if e.code == 1 {
					fmt.Println("(ignoring left click, press another key or button)")
					continue
				}
				spec = fmt.Sprintf("button:%d", e.code)
				fmt.Printf("Mouse button %d\n", e.code)
			} else {
				spec = fmt.Sprintf("keycode:%d", e.code)
				if n := names[e.code]; n != "" {
					spec = n
				}
				fmt.Printf("Key %q (keycode %d)\n", names[e.code], e.code)
			}
			fmt.Printf("\nUse it with:\n  ptt --key '%s'\n", spec)
			return nil
		}
	}
}
