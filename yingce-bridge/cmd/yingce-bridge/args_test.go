package main

import (
	"flag"
	"reflect"
	"testing"
	"time"
)

func TestParseCommandArgs(t *testing.T) {
	for _, args := range [][]string{
		{"canvas", "node", "--title", "-draft", "--x", "-3", "--rev=2"},
		{"--title=-draft", "canvas", "--x=-3", "node", "--rev", "2"},
		{"--x", "-3", "--rev", "2", "--title", "-draft", "--", "canvas", "node"},
	} {
		fs := flag.NewFlagSet("update", flag.ContinueOnError)
		title := fs.String("title", "", "")
		x := fs.Float64("x", 0, "")
		rev := fs.Int64("rev", 0, "")
		if err := parseCommandArgs(fs, args, 2); err != nil || *title != "-draft" || *x != -3 || *rev != 2 || !reflect.DeepEqual(fs.Args(), []string{"canvas", "node"}) {
			t.Fatalf("update %v: %v %+v, title=%q x=%v rev=%d", args, err, fs.Args(), *title, *x, *rev)
		}
	}
	fs := flag.NewFlagSet("task get", flag.ContinueOnError)
	wait := fs.Bool("wait", false, "")
	timeout := fs.Duration("timeout", time.Minute, "")
	if err := parseCommandArgs(fs, []string{"task", "--wait", "--timeout", "4s"}, 1); err != nil || !*wait || *timeout != 4*time.Second || fs.Arg(0) != "task" {
		t.Fatalf("wait: %v %v %v %v", err, *wait, *timeout, fs.Args())
	}
	for _, args := range [][]string{{"canvas", "--unknown"}, {"canvas", "--rev"}, {"canvas", "--rev", "-1"}, {"canvas", "extra"}} {
		fs := flag.NewFlagSet("connect", flag.ContinueOnError)
		fs.Int64("rev", 0, "")
		if err := parseCommandArgs(fs, args, 1); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}
