package main

import (
	"flag"
	"log"
	"runtime"

	"mini-piano/internal/desktop"
)

func init() { runtime.LockOSThread() }

func main() {
	file := flag.String("open", "", "open a MIDI or JSON chart")
	flag.Parse()
	if err := desktop.Run(*file); err != nil {
		log.Fatal(err)
	}
}
