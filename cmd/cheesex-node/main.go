package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/Reaccionador2Jeje/CheeseX/internal/host"
	"github.com/Reaccionador2Jeje/CheeseX/internal/httpapi"
	"github.com/Reaccionador2Jeje/CheeseX/internal/providerclient"
)

const version = "0.2.0"

func main() {
	if len(os.Args) < 2 {
		usage()
		return
	}
	switch os.Args[1] {
	case "version":
		fmt.Printf("CheeseX Node %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
	case "doctor":
		runDoctor()
	case "serve":
		runServer(os.Args[2:])
	case "connect":
		runConnect(os.Args[2:])
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Printf(`CheeseX Node %s

Usage:
  cheesex-node version
  cheesex-node doctor
  cheesex-node serve [--listen 127.0.0.1:9780]
  cheesex-node connect --name "My provider" --enrollment-token TOKEN

Commands:
  version   Print version and platform
  doctor    Inspect local host capacity
  serve     Start the local API for Docker containers and logical servers
  connect   Enroll this computer and send capacity heartbeats to CheeseX Cloud

The local API is loopback-only. The connect agent makes outbound HTTPS requests only. Docker Engine is required for local workload operations.
`, version)
}

func runDoctor() {
	capacity, err := host.Collect()
	if err != nil {
		log.Fatalf("host inspection failed: %v", err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(capacity); err != nil {
		log.Fatalf("encode capacity: %v", err)
	}
}

func runServer(args []string) {
	flags := flag.NewFlagSet("serve", flag.ExitOnError)
	listen := flags.String("listen", "127.0.0.1:9780", "loopback address for the local API")
	_ = flags.Parse(args)
	hostPart, _, err := net.SplitHostPort(*listen)
	if err != nil {
		log.Fatalf("invalid listen address %q: %v", *listen, err)
	}
	ip := net.ParseIP(strings.Trim(hostPart, "[]"))
	if hostPart != "localhost" && (ip == nil || !ip.IsLoopback()) {
		log.Fatal("CheeseX Node currently accepts loopback addresses only; public network enrollment is not implemented")
	}
	server := &http.Server{
		Addr: *listen, Handler: httpapi.New(),
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()
	log.Printf("CheeseX Node %s local API listening at http://%s", version, *listen)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server failed: %v", err)
	}
}

func runConnect(args []string) {
	flags := flag.NewFlagSet("connect", flag.ExitOnError)
	controlPlane := flags.String("control-plane", "", "CheeseX Control Plane base URL")
	name := flags.String("name", "", "provider display name (required on first enrollment)")
	enrollmentToken := flags.String("enrollment-token", os.Getenv("CHEESEX_ENROLLMENT_TOKEN"), "bootstrap enrollment token (or CHEESEX_ENROLLMENT_TOKEN)")
	interval := flags.Duration("interval", 30*time.Second, "heartbeat interval")
	config := flags.String("config", "", "provider credentials file path")
	_ = flags.Parse(args)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := providerclient.Run(ctx, providerclient.Options{
		ControlPlane: *controlPlane,
		Name: *name,
		EnrollmentToken: *enrollmentToken,
		Interval: *interval,
		ConfigPath: *config,
	}, log.Printf)
	if err != nil {
		log.Fatalf("provider agent stopped: %v", err)
	}
	log.Print("CheeseX provider agent stopped")
}
