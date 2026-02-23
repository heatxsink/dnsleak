# dnsleak-go

Found this program at https://github.com/macvk/dnsleaktest/blob/master/dnsleaktest.go figured it could use some love.

## Description

The test shows DNS leaks and your external IP. If you use the same ASN for DNS and connection - you have no leak, otherwise here might be a problem.


## Prerequisites

- Go 1.21 or higher.


## Installation

    $ go install github.com/heatxsink/dnsleak-go/cmd/dnsleak@latest

## Usage

    $ dnsleak [flags]

### Flags

| Flag | Short | Description |
|------|-------|-------------|
| `--no-color` | `-n` | Disable color output |
| `--elapsed` | `-e` | Show elapsed time |
| `--help` | `-h` | Help for dnsleak |

## Library

The `dnsleak` package can be used as a library in your own Go programs:

```go
import dnsleak "github.com/heatxsink/dnsleak-go"

client := dnsleak.NewClient()
results, err := client.Test(context.Background())
```

