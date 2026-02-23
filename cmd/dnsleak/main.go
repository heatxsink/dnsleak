package main

// MASSIVE inspiration from https://github.com/macvk/dnsleaktest/blob/master/dnsleaktest.go

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/briandowns/spinner"
	"github.com/fatih/color"
)

var noColorOption bool
var elapsedOption bool

var httpClient = &http.Client{Timeout: 10 * time.Second}

func init() {
	flag.BoolVar(&noColorOption, "n", false, "Disable color output")
	flag.BoolVar(&elapsedOption, "e", false, "Show elapsed time for prefetch")
	flag.Usage = usage
	flag.Parse()
}

func usage() {
	fmt.Fprintf(os.Stderr, "usage: dnsleak [-n] [-e]\n")
	flag.PrintDefaults()
	os.Exit(2)
}

type DNSResult struct {
	IP          string `json:"ip"`
	Country     string `json:"country"`
	CountryName string `json:"country_name"`
	ASN         string `json:"asn"`
	Type        string `json:"type"`
}

func getID() int {
	start := time.Now()
	wg := sync.WaitGroup{}
	subDomain := rand.Intn(8999999) + 1000000
	for i := 1; i <= 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			url := fmt.Sprintf("https://%d.%d.bash.ws", i, subDomain)
			resp, err := httpClient.Get(url)
			if err != nil {
				return
			}
			resp.Body.Close()
		}(i)
	}
	wg.Wait()
	if elapsedOption {
		yellow := color.New(color.FgYellow).SprintFunc()
		fmt.Printf("\nGathering results took %s.\n\n", yellow(time.Since(start)))
	}
	return subDomain
}

func getResult(id int) ([]DNSResult, error) {
	var data []DNSResult
	url := fmt.Sprintf("https://bash.ws/dnsleak/test/%d?json", id)
	resp, err := httpClient.Get(url)
	if err != nil {
		return data, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return data, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return data, err
	}
	return data, nil
}

func main() {
	color.NoColor = noColorOption
	green := color.New(color.FgGreen).SprintFunc()
	yellow := color.New(color.FgYellow).SprintFunc()
	fail := color.New(color.FgWhite).Add(color.BgRed).SprintFunc()
	pass := color.New(color.FgBlack).Add(color.BgGreen).SprintFunc()
	s := spinner.New(spinner.CharSets[39], 250*time.Millisecond)
	s.Prefix = "Gathering results from https://bash.ws/dnsleak "
	s.Start()
	id := getID()
	s.Stop()
	result, err := getResult(id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	dns := 1
	for _, b := range result {
		switch b.Type {
		case "ip":
			fmt.Printf("Your IP Address: %-15s (%s, %s)\n", green(b.IP), b.CountryName, b.ASN)
			fmt.Println()
		case "dns":
			fmt.Printf("DNS [%2d]: %15s (%s, %s)\n", dns, yellow(b.IP), b.CountryName, b.ASN)
			dns++
		case "conclusion":
			fmt.Println()
			if strings.Contains(b.IP, "may be") {
				fmt.Println(fail(b.IP))
			} else {
				fmt.Println(pass(b.IP))
			}
		}
	}
}
