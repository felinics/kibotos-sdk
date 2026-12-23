// Command conformance is the server the Kibotos SDKs are tested against. It
// behaves like a Kibotos deployment, keeps everything in memory and checks each
// request against the files in contracts/.
//
//	conformance [--ready-file FILE] [--exit-on-stdin-close]
//	conformance report --url CONTROL_URL [--require-all] [--allow NAME]...
//
// See README.md for the control API.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/felinics/kibotos-sdk/conformance/internal/contract"
	"github.com/felinics/kibotos-sdk/conformance/internal/harness"
)

func main() {
	run := serve
	arguments := os.Args[1:]
	if len(arguments) > 0 && arguments[0] == "report" {
		run, arguments = report, arguments[1:]
	}
	if err := run(arguments); err != nil {
		fmt.Fprintln(os.Stderr, "conformance:", err)
		os.Exit(1)
	}
}

func serve(arguments []string) error {
	flags := flag.NewFlagSet("conformance", flag.ExitOnError)
	readyFile := flags.String("ready-file", "", "write the addresses and the API key to this file as JSON once the server is ready")
	untilClosed := flags.Bool("exit-on-stdin-close", false, "end when standard input is closed, for example because the parent process has ended")
	contracts := flags.String("contracts", "", "directory of the contracts (default: contracts/ of this repository)")
	_ = flags.Parse(arguments)
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	if *contracts == "" {
		found, err := contract.Find()
		if err != nil {
			return err
		}
		*contracts = found
	}
	end := make(chan os.Signal, 1)
	signal.Notify(end, os.Interrupt, syscall.SIGTERM)
	server, err := harness.Start(*contracts)
	if err != nil {
		return err
	}
	defer server.Close()
	ready, err := json.Marshal(server.Ready)
	if err != nil {
		return err
	}
	fmt.Println(string(ready))
	if *readyFile != "" {
		if err := publish(*readyFile, ready); err != nil {
			return err
		}
	}
	if *untilClosed {
		go func() {
			_, _ = io.Copy(io.Discard, os.Stdin)
			end <- os.Interrupt
		}()
	}
	<-end
	return nil
}

// publish writes the file in one step, so that a test which waits for it never
// reads half of it.
func publish(path string, content []byte) error {
	partial, err := os.CreateTemp(filepath.Dir(path), ".conformance-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(partial.Name()) }()
	if _, err := partial.Write(append(content, '\n')); err != nil {
		return err
	}
	if err := partial.Close(); err != nil {
		return err
	}
	return os.Rename(partial.Name(), path)
}
