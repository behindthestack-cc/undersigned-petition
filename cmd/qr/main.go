// Command qr prints a terminal QR code for the URL given as its first argument.
// Used by `make share` to render the ephemeral Cloudflare tunnel URL so a phone
// can scan it instead of typing the random hostname.
package main

import (
	"fmt"
	"os"

	"github.com/mdp/qrterminal/v3"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] == "" {
		fmt.Fprintln(os.Stderr, "usage: qr <url>")
		os.Exit(1)
	}
	url := os.Args[1]
	fmt.Printf("\nScan to open on your phone:\n  %s\n\n", url)
	qrterminal.GenerateHalfBlock(url, qrterminal.M, os.Stdout)
}
