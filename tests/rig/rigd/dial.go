// Does:  Tries one connection and prints whether it connected, was refused, had no route or timed out.
// Holds: The exit status is 0 only for a connection that was made, so a script can use it as a reachability test.

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"syscall"
	"time"
)

func runDial(args []string) {
	fs := flag.NewFlagSet("dial", flag.ExitOnError)
	network := fs.String("net", "tcp", "tcp or udp")
	timeout := fs.Duration("timeout", 3*time.Second, "connect timeout")
	if err := fs.Parse(args); err != nil {
		fatal("dial: %v", err)
	}
	if fs.NArg() != 1 {
		fatal("dial: one address, host:port")
	}
	d := &net.Dialer{Timeout: *timeout}
	conn, err := d.DialContext(context.Background(), *network, fs.Arg(0))
	var ne net.Error
	switch {
	case err == nil:
		if err = conn.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "rigd: dial: close: %v\n", err)
		}
		fmt.Println("connected")
		return
	case errors.Is(err, syscall.ECONNREFUSED):
		fmt.Println("refused")
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		fmt.Println("unreachable")
	case errors.As(err, &ne) && ne.Timeout():
		fmt.Println("timeout")
	default:
		fmt.Println("error: " + err.Error())
	}
	os.Exit(1)
}
