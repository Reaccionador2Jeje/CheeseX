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
	"path/filepath"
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
	case "storage":
		runStorage(os.Args[2:])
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
  cheesex-node serve [--listen 127.0.0.1:9780] [--hosting-listen 127.0.0.1:9781]
  cheesex-node connect --name "My provider" [--docker deploy/docker/apps.json]
  cheesex-node storage join --invitation ONE_TIME_CODE
  cheesex-node storage config [--output /path/to/garage.toml]
  cheesex-node storage env [--output /path/to/compose.env]
  cheesex-node storage register --garage-node-id GARAGE_NODE_ID
  cheesex-node storage sync

Commands:
  version   Print version and platform
  doctor    Inspect local host capacity
  serve     Start the local API and optional read-only static hosting listener
  connect   Enroll this computer and send capacity heartbeats to CheeseX Cloud
  storage   Join an approved Garage storage pool and configure its local node

Storage membership is opt-in and requires a single-use invitation from the pool operator.
The provider config contains the pool RPC secret and per-provider S3 key; keep it private.

The administration API is loopback-only. The optional hosting listener serves only published static files.
Configure CHEESEX_GARAGE_ENDPOINT, CHEESEX_GARAGE_ACCESS_KEY, CHEESEX_GARAGE_SECRET_KEY and CHEESEX_GARAGE_BUCKET.
Set CHEESEX_STORAGE_TOKEN to protect uploads and publishing. Garage credentials stay on this provider.
Docker Engine is required for local workload operations.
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
	listen := flags.String("listen", "127.0.0.1:9780", "loopback address for the administration API")
	hostingListen := flags.String("hosting-listen", "", "optional listener for public static files only")
	configPath := flags.String("config", "", "provider credentials file (also loads saved Garage S3 settings)")
	_ = flags.Parse(args)

	if err := providerclient.ApplyStorageEnvironment(*configPath); err != nil {
		log.Fatalf("load CheeseX Storage credentials: %v", err)
	}

	hostPart, _, err := net.SplitHostPort(*listen)
	if err != nil {
		log.Fatalf("invalid listen address %q: %v", *listen, err)
	}
	ip := net.ParseIP(strings.Trim(hostPart, "[]"))
	if hostPart != "localhost" && (ip == nil || !ip.IsLoopback()) {
		log.Fatal("CheeseX Node administration API is loopback-only; use --hosting-listen for the isolated static-file server")
	}

	server := &http.Server{
		Addr: *listen, Handler: httpapi.New(),
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second,
	}
	var hostingServer *http.Server
	if *hostingListen != "" {
		if _, _, err := net.SplitHostPort(*hostingListen); err != nil {
			log.Fatalf("invalid hosting listen address %q: %v", *hostingListen, err)
		}
		hostingServer = &http.Server{
			Addr: *hostingListen, Handler: httpapi.NewPublicHosting(),
			ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second,
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
		if hostingServer != nil {
			_ = hostingServer.Shutdown(shutdownCtx)
		}
	}()
	if hostingServer != nil {
		go func() {
			log.Printf("CheeseX Node static hosting listener at http://%s (published files only)", *hostingListen)
			if err := hostingServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				log.Printf("static hosting listener stopped: %v", err)
			}
		}()
	}
	log.Printf("CheeseX Node %s administration API listening at http://%s", version, *listen)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server failed: %v", err)
	}
}

func runStorage(args []string) {
	if len(args) == 0 {
		fmt.Println("Usage: cheesex-node storage <join|config|env|register|sync>")
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch args[0] {
	case "join":
		flags := flag.NewFlagSet("storage join", flag.ExitOnError)
		invitation := flags.String("invitation", "", "single-use Storage invitation code")
		config := flags.String("config", "", "provider credentials file")
		_ = flags.Parse(args[1:])
		if *invitation == "" {
			log.Fatal("storage join requires --invitation")
		}
		member, err := providerclient.JoinStorage(ctx, *config, *invitation)
		if err != nil {
			log.Fatalf("storage invitation failed: %v", err)
		}
		fmt.Printf("Joined Storage pool %q (%s)\n", member.PoolName, member.PoolID)
		fmt.Printf("Assigned zone: %s · RPC address: %s · replication: %d\n", member.Zone, member.RPCPublicAddress, member.ReplicationFactor)
		fmt.Println("Next: run cheesex-node storage config and storage env, then start Garage using deploy/garage/provider-compose.yaml.")
	case "config":
		flags := flag.NewFlagSet("storage config", flag.ExitOnError)
		config := flags.String("config", "", "provider credentials file")
		output := flags.String("output", "", "private Garage TOML output path")
		metadata := flags.String("metadata-dir", "/var/lib/garage/meta", "metadata directory inside the Garage container")
		data := flags.String("data-dir", "/var/lib/garage/data", "object data directory inside the Garage container")
		_ = flags.Parse(args[1:])
		if err := providerclient.WriteGarageConfig(*config, *output, *metadata, *data); err != nil {
			log.Fatalf("generate Garage configuration: %v", err)
		}
		if *output == "" {
			path, err := providerclient.DefaultGarageConfigPath(*config)
			if err != nil {
				log.Fatal(err)
			}
			fmt.Printf("Garage configuration saved to %s\n", path)
		} else {
			fmt.Printf("Garage configuration saved to %s\n", *output)
		}
		fmt.Println("The file is created with owner-only permissions. Do not commit or share it.")
	case "env":
		flags := flag.NewFlagSet("storage env", flag.ExitOnError)
		config := flags.String("config", "", "provider credentials file")
		output := flags.String("output", "", "private Compose env file path")
		metadata := flags.String("metadata-dir", "", "persistent host metadata directory")
		data := flags.String("data-dir", "", "persistent host object-data directory")
		_ = flags.Parse(args[1:])
		if err := providerclient.WriteGarageComposeEnv(*config, *output, *metadata, *data); err != nil {
			log.Fatalf("generate Garage Compose environment: %v", err)
		}
		if *output == "" {
			path, err := providerclient.DefaultGarageConfigPath(*config)
			if err != nil {
				log.Fatal(err)
			}
			fmt.Printf("Private Compose environment saved to %s\n", filepath.Join(filepath.Dir(path), "compose.env"))
		} else {
			fmt.Printf("Private Compose environment saved to %s\n", *output)
		}
		fmt.Println("Use deploy/garage/provider-compose.yaml for this Garage pool member.")
		fmt.Println("The file contains secrets and is created with owner-only permissions.")
	case "sync":
		flags := flag.NewFlagSet("storage sync", flag.ExitOnError)
		config := flags.String("config", "", "provider credentials file")
		_ = flags.Parse(args[1:])
		member, err := providerclient.SyncStorageCredentials(ctx, *config)
		if err != nil {
			log.Fatalf("sync Storage credentials: %v", err)
		}
		fmt.Printf("S3 credentials synchronized for pool %s and bucket %s.\n", member.PoolID, member.S3Bucket)
		fmt.Println("Restart cheesex-node serve so the Garage S3 configuration is loaded.")
	case "register":
		flags := flag.NewFlagSet("storage register", flag.ExitOnError)
		config := flags.String("config", "", "provider credentials file")
		nodeID := flags.String("garage-node-id", "", "64-character ID from docker exec cheesex-garage /garage node id")
		_ = flags.Parse(args[1:])
		if *nodeID == "" {
			log.Fatal("storage register requires --garage-node-id")
		}
		member, err := providerclient.RegisterStorageNode(ctx, *config, *nodeID)
		if err != nil {
			log.Fatalf("register Garage node: %v", err)
		}
		fmt.Printf("Garage node %s registered in pool %s; state: pending_layout\n", member.GarageNodeID, member.PoolID)
		fmt.Println("Keep cheesex-node connect running so CheeseX receives storage heartbeats.")
	default:
		fmt.Fprintf(os.Stderr, "unknown storage command %q\n", args[0])
		fmt.Println("Usage: cheesex-node storage <join|config|env|register|sync>")
		os.Exit(2)
	}
}

func runConnect(args []string) {
	flags := flag.NewFlagSet("connect", flag.ExitOnError)
	controlPlane := flags.String("control-plane", "", "CheeseX Control Plane base URL")
	name := flags.String("name", "", "provider display name (required on first enrollment)")
	enrollmentToken := flags.String("enrollment-token", os.Getenv("CHEESEX_ENROLLMENT_TOKEN"), "bootstrap enrollment token (or CHEESEX_ENROLLMENT_TOKEN)")
	interval := flags.Duration("interval", 30*time.Second, "heartbeat interval")
	docker := flags.String("docker", "", "approved Docker inventory (run from repository root)")
	config := flags.String("config", "", "provider credentials file path")
	_ = flags.Parse(args)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := providerclient.Run(ctx, providerclient.Options{
		DockerInventory: *docker,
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
