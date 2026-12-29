package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	// TODO check console width to truncate and avoid autoscroll when non-quiet
	// TODO auto quiet on error, as it means probably not a terminal
	if prevANSI, err := terminalANSI(true); err == nil && !prevANSI {
		defer terminalANSI(prevANSI)
	}

	scanner := newScanner()
	dirs := scanner.options.ParseArgs(os.Args)

	sigs := make(chan os.Signal, 1)
	stop := []os.Signal{syscall.SIGINT, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) { // ignored when started by nohup
		stop = append(stop, syscall.SIGHUP)
	}
	signal.Notify(sigs, stop...)
	go func() {
		sig := <-sigs
		fmt.Println("\nReceived", sig)
		fmt.Printf("\n%s\n", scanner.totals.PrettyFormat(scanner.options.Verb()))
		scanner.Exit(1)
	}()

	scanErr := scanner.Scan(dirs...)

	fmt.Printf("\033[2K\n%s\n", scanner.totals.PrettyFormat(scanner.options.Verb()))

	if scanErr != nil {
		if scanner.options.JsonReport != "" {
			// Unmatched files may be missing, which would read as duplicates
			fmt.Printf("Not writing %s, as the scan was not completed\n", scanner.options.JsonReport)
		}
		fmt.Printf("Finished with error: %s\n", scanErr)
		os.Exit(1)
	}

	if err := writeReport(scanner.options.JsonReport, scanner.table.pairs, scanner.table.namePairs, scanner.table.tooSmall, scanner.table.db); err != nil {
		fmt.Println("Unable to write JSON report:", err)
	}
}
