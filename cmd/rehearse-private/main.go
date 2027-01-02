// Command rehearse-private stages or recovers one synthetic Operations recording.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/stanimirivanov/registry-operations/internal/promotion"
)

func private(path string) (*os.Root, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil || resolved != path || !filepath.IsAbs(path) || path == "/" {
		return nil, os.ErrInvalid
	}
	before, err := os.Lstat(path)
	if err != nil || !before.IsDir() {
		return nil, os.ErrInvalid
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil || !os.SameFile(before, info) || info.Mode() != os.ModeDir|0700 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		root.Close()
		return nil, os.ErrPermission
	}
	return root, nil
}

func run(args []string) bool {
	if len(args) != 3 || args[0] != "stage" && args[0] != "recover" || args[1] == args[2] {
		return false
	}
	inputs, err := private(args[1])
	if err != nil {
		return false
	}
	defer inputs.Close()
	store, err := private(args[2])
	if err != nil {
		return false
	}
	defer store.Close()
	result, err := promotion.Rehearse(context.Background(), inputs, store, args[0] == "recover")
	if err != nil {
		return false
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		SyntheticRequest string
		Readback         promotion.Readback
	}{result.RequestID(), result.Readback()}) == nil
}

func main() {
	if !run(os.Args[1:]) {
		fmt.Fprintln(os.Stderr, "rehearse-private stage|recover INPUTS SESSION refused. Preserve custody and discard partial output.")
		os.Exit(1)
	}
}
