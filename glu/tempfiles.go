package main

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// tempFiles removes the temporary files of a run: the copy of stdin and, for
// -o -, the directory with the PDF and the aux file. They hold the contents
// of the document, so they have to go when the run is interrupted too.
type tempFiles struct {
	mu    sync.Mutex
	paths []string
	once  sync.Once
}

// add registers path, a file or a directory, for removal. The first call
// starts watching for the signals that end the process, which would skip
// deferred functions.
func (t *tempFiles) add(path string) {
	t.mu.Lock()
	t.paths = append(t.paths, path)
	t.mu.Unlock()
	t.once.Do(func() {
		c := make(chan os.Signal, 1)
		signal.Notify(c, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		go func() {
			sig := <-c
			t.remove()
			code := 1
			if s, ok := sig.(syscall.Signal); ok {
				code = 128 + int(s)
			}
			os.Exit(code)
		}()
	})
}

// remove deletes everything registered. It may be called more than once.
func (t *tempFiles) remove() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, p := range t.paths {
		os.RemoveAll(p)
	}
	t.paths = nil
}
