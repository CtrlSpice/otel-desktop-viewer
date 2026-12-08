//go:build !evals

package cli

import (
	"io"
	"net/http"
	"time"

	"github.com/spf13/cobra"
)

const cliEvalsBuilt = false

func evalsCommands(_ *http.Client, _ func() time.Time) []*cobra.Command {
	return nil
}

func writeEvalsRootHelpLines(_ io.Writer) {}
