package look

import (
	"fmt"
	"io"
	"sync"
	"time"
)

var frames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// Busy turns while something is awaited. It goes away by itself when
// anything is written through one of its writers.
type Busy struct {
	mu   sync.Mutex
	out  io.Writer
	stop chan struct{}
	over chan struct{}
	open bool
}

// NewBusy draws on out, a terminal.
func NewBusy(out io.Writer) *Busy { return &Busy{out: out} }

// Start shows label if the wait gets long enough to be noticed.
func (b *Busy) Start(label string) {
	if b == nil {
		return
	}
	b.Stop()
	b.mu.Lock()
	defer b.mu.Unlock()
	stop, over := make(chan struct{}), make(chan struct{})
	b.stop, b.over = stop, over
	go b.turn(label, stop, over)
}

func (b *Busy) turn(label string, stop, over chan struct{}) {
	defer close(over)
	wait := time.NewTimer(250 * time.Millisecond)
	defer wait.Stop()
	for i := 0; ; i++ {
		select {
		case <-stop:
			if i > 0 {
				fmt.Fprint(b.out, "\r\x1b[K")
			}
			return
		case <-wait.C:
			fmt.Fprint(b.out, "\r  "+title.Render(frames[i%len(frames)])+" "+dim.Render(label))
			wait.Reset(80 * time.Millisecond)
		}
	}
}

// Stop cleans the line.
func (b *Busy) Stop() {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.stop != nil {
		close(b.stop)
		<-b.over
		b.stop = nil
	}
}

// End leaves an empty line after what was written.
func (b *Busy) End() {
	b.Stop()
	if b != nil && b.open {
		fmt.Fprintln(b.out)
	}
}

// Before gives a writer that stops the wait before it writes, and
// leaves an empty line before the first thing.
func (b *Busy) Before(out io.Writer) io.Writer { return writer{b, out} }

type writer struct {
	busy *Busy
	out  io.Writer
}

func (w writer) Write(p []byte) (int, error) {
	w.busy.Stop()
	if !w.busy.open && len(p) > 0 && p[0] != '\n' {
		fmt.Fprintln(w.out)
	}
	w.busy.open = true
	return w.out.Write(p)
}
