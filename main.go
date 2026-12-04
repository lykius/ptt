// ptt is a push-to-talk utility for X11 desktops using PulseAudio/PipeWire.
//
// On start it remembers the volume of every microphone and sets it to 0.
// While the configured key is held, the remembered volumes are restored;
// when it is released they go back to 0. On exit the volumes are restored.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

const (
	syncInterval = time.Second // check for new mics / volume changes while muted
	defaultKey   = "Control_R"
)

var version = "dev"

type ptt struct {
	saved   map[string]Volume // volume to use while talking, by source name
	verbose bool
}

func main() {
	key := flag.String("key", defaultKey, "push-to-talk key: an X keysym name (e.g. F12, Control_R, Pause), keycode:N or button:N (mouse)")
	detect := flag.Bool("detect", false, "wait for a key or mouse button press and print the matching --key value")
	restore := flag.Bool("restore", false, "restore mic volumes saved by a ptt run that did not exit cleanly, then exit")
	verbose := flag.Bool("v", false, "verbose: log every press/release")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Usage: ptt [--key KEY] [-v]\n       ptt --detect\n       ptt --restore\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	log.SetFlags(log.Ltime)
	log.SetPrefix("ptt: ")

	if *showVersion {
		fmt.Println(version)
		return
	}

	if *detect {
		in, err := openInput()
		if err != nil {
			log.Fatal(err)
		}
		if err := in.detect(); err != nil {
			log.Fatal(err)
		}
		return
	}

	unlock, err := lockInstance()
	if err != nil {
		log.Fatal(err)
	}
	defer unlock()

	if *restore {
		saved, err := loadState()
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Println("nothing to restore")
			return
		} else if err != nil {
			log.Fatal(err)
		}
		p := &ptt{saved: saved, verbose: true}
		p.restoreAll()
		removeState()
		return
	}

	if err := run(*key, *verbose); err != nil {
		log.Fatal(err)
	}
}

func run(key string, verbose bool) error {
	in, err := openInput()
	if err != nil {
		return err
	}
	trigger, err := in.resolve(key)
	if err != nil {
		return err
	}

	p := &ptt{saved: map[string]Volume{}, verbose: verbose}
	if err := p.start(); err != nil {
		return err
	}
	defer func() {
		p.restoreAll()
		removeState()
		log.Print("mic volumes restored, bye")
	}()

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	events := in.listen()
	syncTick := time.NewTicker(syncInterval)
	defer syncTick.Stop()
	held := map[int]bool{} // trigger codes currently down (several keys may map to one keysym)
	log.Printf("ready: hold %s to talk (Ctrl+C to quit)", key)

	for {
		select {
		case s := <-sigs:
			log.Printf("received %v", s)
			return nil
		case <-xLost:
			return errors.New("lost connection to the X server")
		case <-syncTick.C:
			if len(held) == 0 {
				p.sync() // pick up newly plugged mics or volume changes
			}
		case e := <-events:
			if !trigger.matches(e) {
				continue
			}
			wasTalking := len(held) > 0
			if e.down {
				held[e.code] = true
			} else {
				delete(held, e.code)
			}
			switch talking := len(held) > 0; {
			case talking && !wasTalking:
				p.restoreAll()
				if p.verbose {
					log.Print("talking")
				}
			case !talking && wasTalking:
				p.sync() // keep any volume change made while talking, then mute
				if p.verbose {
					log.Print("muted")
				}
			}
		}
	}
}

// start records the current mic volumes and mutes every mic.
func (p *ptt) start() error {
	mics, err := listMics()
	if err != nil {
		return err
	}
	// A state file left behind means a previous run died with the mics at 0:
	// those saved volumes are the real ones.
	if prev, err := loadState(); err == nil {
		log.Print("found volumes saved by a previous run that did not exit cleanly, using them")
		p.saved = prev
	}
	if len(mics) == 0 {
		log.Print("warning: no microphones found (new ones will be picked up when plugged in)")
	}
	for _, m := range mics {
		if !m.Volume.isZero() {
			p.saved[m.Name] = m.Volume
		} else if _, ok := p.saved[m.Name]; !ok {
			p.saved[m.Name] = m.Volume
			log.Printf("warning: %q is already at 0%% volume; raise it while holding the key to set its talking volume", m.Description)
		}
		log.Printf("mic %q: talking volume %s", m.Description, p.saved[m.Name])
	}
	if err := saveState(p.saved); err != nil {
		return fmt.Errorf("saving volumes: %w", err)
	}
	for _, m := range mics {
		p.mute(m.Name)
	}
	return nil
}

// sync remembers the volume of any mic that is not at 0 (new mic, or volume
// changed by the user) and mutes it.
func (p *ptt) sync() {
	mics, err := listMics()
	if err != nil {
		log.Print(err)
		return
	}
	changed := false
	for _, m := range mics {
		old, known := p.saved[m.Name]
		if m.Volume.isZero() {
			if !known {
				p.saved[m.Name] = m.Volume
				changed = true
			}
			continue
		}
		if !known || !equal(old, m.Volume) {
			if !known {
				log.Printf("new mic %q: talking volume %s", m.Description, m.Volume)
			} else if p.verbose {
				log.Printf("mic %q: talking volume changed to %s", m.Description, m.Volume)
			}
			p.saved[m.Name] = m.Volume
			changed = true
		}
		p.mute(m.Name)
	}
	if changed {
		if err := saveState(p.saved); err != nil {
			log.Printf("saving volumes: %v", err)
		}
	}
}

func (p *ptt) mute(name string) {
	if err := setVolume(name, Volume{0}); err != nil && p.verbose {
		log.Print(err)
	}
}

// restoreAll sets every present mic back to its remembered volume.
func (p *ptt) restoreAll() {
	for name, vol := range p.saved {
		// Errors here are usually mics that have been unplugged.
		if err := setVolume(name, vol); err != nil && p.verbose {
			log.Print(err)
		}
	}
}

func equal(a, b Volume) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// lockInstance ensures only one ptt runs at a time.
func lockInstance() (func(), error) {
	if err := os.MkdirAll(stateDir(), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(stateDir(), "ptt.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("another ptt instance is already running")
	}
	return func() { f.Close() }, nil
}
