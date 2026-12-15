// Command bdown manages a Buttondown newsletter from the terminal.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/tbjers/bdown/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.NewApp().Run(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}
