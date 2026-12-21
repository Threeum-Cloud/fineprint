// Command fineprint checks a computer's local AI setup, explains each
// problem in plain words and offers a fix that can be undone.
package main

import (
	"context"
	"os"
	"os/signal"

	"github.com/threeum-cloud/fineprint/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.ExecuteContext(ctx)
	stop()
	os.Exit(code)
}
