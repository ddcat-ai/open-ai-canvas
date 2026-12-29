package main

import (
	"flag"
	"fmt"
	"strings"
)

// flag.Parse stops at the first positional argument. Keep the documented
// ID-first syntax and let FlagSet parse all values, including negative numbers.
func parseCommandArgs(fs *flag.FlagSet, args []string, maxPositional int) error {
	var options, positional []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			positional = append(positional, arg)
			continue
		}
		options = append(options, arg)
		name, _, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		f := fs.Lookup(name)
		if inline || f == nil {
			continue
		}
		if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
			continue
		}
		if i+1 == len(args) {
			return fmt.Errorf("参数 %s 缺少值", arg)
		}
		i++
		options = append(options, args[i])
	}
	if err := fs.Parse(append(append(options, "--"), positional...)); err != nil {
		return err
	}
	if fs.NArg() > maxPositional {
		return fmt.Errorf("%s 的位置参数过多", fs.Name())
	}
	if rev := fs.Lookup("rev"); rev != nil && strings.HasPrefix(rev.Value.String(), "-") {
		return fmt.Errorf("--rev 不能为负数")
	}
	return nil
}
