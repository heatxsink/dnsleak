package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/briandowns/spinner"
	"github.com/fatih/color"
	"github.com/heatxsink/dnsleak"
	"github.com/spf13/cobra"
)

var (
	noColorOption bool
	elapsedOption bool
	serverOption  string
)

var rootCmd = &cobra.Command{
	Use:   "dnsleak",
	Short: "DNS leak test",
	Long:  "Test for DNS leaks and display your external IP address.",
	Run:   run,
}

func init() {
	rootCmd.Flags().BoolVarP(&noColorOption, "no-color", "n", false, "Disable color output")
	rootCmd.Flags().BoolVarP(&elapsedOption, "elapsed", "e", false, "Show elapsed time")
	rootCmd.Flags().StringVarP(&serverOption, "server", "s", "", "Self-hosted server address (e.g. 127.0.0.1:8080)")
}

func run(cmd *cobra.Command, args []string) {
	color.NoColor = noColorOption
	client := dnsleak.NewClient()
	target := "https://bash.ws/dnsleak"
	if serverOption != "" {
		client.BaseURL = serverOption
		client.TriggerScheme = "http"
		target = "http://" + serverOption
	}
	s := spinner.New(spinner.CharSets[39], 250*time.Millisecond)
	s.Prefix = fmt.Sprintf("Gathering results from %s ", target)
	s.Start()
	start := time.Now()
	results, err := client.Test(context.Background())
	s.Stop()
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if elapsedOption {
		yellow := color.New(color.FgYellow).SprintFunc()
		fmt.Printf("\nGathering results took %s.\n\n", yellow(time.Since(start)))
	}
	renderResults(results, os.Stdout)
}

func renderResults(results []dnsleak.DNSResult, w io.Writer) {
	green := color.New(color.FgGreen).SprintFunc()
	yellow := color.New(color.FgYellow).SprintFunc()
	fail := color.New(color.FgWhite).Add(color.BgRed).SprintFunc()
	pass := color.New(color.FgBlack).Add(color.BgGreen).SprintFunc()
	dns := 1
	for _, r := range results {
		switch r.Type {
		case "ip":
			fmt.Fprintf(w, "Your IP Address: %-15s (%s, %s)\n", green(r.IP), r.CountryName, r.ASN)
			fmt.Fprintln(w)
		case "dns":
			fmt.Fprintf(w, "DNS [%2d]: %15s (%s, %s)\n", dns, yellow(r.IP), r.CountryName, r.ASN)
			dns++
		case "conclusion":
			fmt.Fprintln(w)
			if strings.Contains(r.IP, "may be") {
				fmt.Fprintln(w, fail(r.IP))
			} else {
				fmt.Fprintln(w, pass(r.IP))
			}
		}
	}
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
