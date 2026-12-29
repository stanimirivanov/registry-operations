// Command perfeng-promotion previews a receipt-bound checkout from a local OCI layout.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"

	"github.com/stanimirivanov/registry-operations/internal/checkout"
)

var packageID = regexp.MustCompile(`^[1-9][0-9]*$`)

func run(args []string, in io.Reader, out, diagnostics io.Writer) int {
	if len(args) == 1 && args[0] == "--help" {
		fmt.Fprintln(out, "perfeng-promotion --preview-checkout LAYOUT")
		return 0
	}
	if len(args) >= 2 && args[0] == "--promote-checkout" {
		seen := map[string]bool{}
		for i := 2; i < len(args); i += 2 {
			flag := args[i]
			if flag != "--argo-id" && flag != "--releases-id" || seen[flag] {
				fmt.Fprintln(diagnostics, "expected both reviewed package IDs")
				return 2
			}
			if i+1 >= len(args) || !packageID.MatchString(args[i+1]) {
				fmt.Fprintln(diagnostics, flag, "requires a positive numeric package ID")
				return 2
			}
			seen[flag] = true
		}
		if len(seen) != 2 {
			fmt.Fprintln(diagnostics, "expected both reviewed package IDs")
			return 2
		}
		fmt.Fprintln(diagnostics, "promotion frozen")
		return 1
	}
	if len(args) < 2 || args[0] != "--preview-checkout" {
		fmt.Fprintln(diagnostics, "expected --preview-checkout LAYOUT")
		return 2
	}
	if len(args) != 2 {
		fmt.Fprintln(diagnostics, "checkout preview takes no digest overrides")
		return 2
	}
	b, err := io.ReadAll(io.LimitReader(in, (4<<20)+1))
	if err != nil {
		fmt.Fprintln(diagnostics, "cannot read proof")
		return 1
	}
	p, err := checkout.PreviewCheckout(args[1], b)
	if err != nil {
		fmt.Fprintln(diagnostics, "checkout preview refused:", err)
		return 1
	}
	if err = json.NewEncoder(out).Encode(p); err != nil {
		return 1
	}
	return 0
}
func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }
