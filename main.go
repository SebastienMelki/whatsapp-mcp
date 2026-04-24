// WhatsApp MCP Server provides AI assistants access to WhatsApp conversations.
//
// This server implements the Model Context Protocol (MCP) specification to expose
// WhatsApp messages and chats through a standardized interface. It connects to
// WhatsApp Web using your existing account and persists all messages locally in
// SQLite for fast searching and retrieval.
//
// The server supports:
//   - Real-time message syncing from WhatsApp
//   - Full-text search across all conversations
//   - Pattern matching with glob support
//   - Media download and storage
//   - On-demand history loading
//   - Timezone-aware message formatting
//
// Configuration is done via environment variables (see .env.example).
// Authentication uses QR code scanning on first launch.
//
// Usage:
//
//	whatsapp-mcp
//
// The server runs as an MCP stdio server and communicates via JSON-RPC.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"whatsapp-mcp/config"
	"whatsapp-mcp/mcp"
	"whatsapp-mcp/paths"
	"whatsapp-mcp/storage"
	"whatsapp-mcp/storage/messaging"
	"whatsapp-mcp/storage/webhooks"
	"whatsapp-mcp/webhook"
	"whatsapp-mcp/whatsapp"
	whatsmeowadapter "whatsapp-mcp/whatsapp/adapter/whatsmeow"

	"github.com/mark3labs/mcp-go/server"
	"github.com/mdp/qrterminal/v3"
	"github.com/skip2/go-qrcode"
)

// TODO: cleanup main entry
// TODO: move dotenv loading to a separate package
// TODO: move services initialization to a separate package
// TODO: move and improve api/mcp endpoints registration

func main() {
	// Load typed configuration. config.Load() handles .env, env vars, and
	// fail-fast validation in one place (plan 04-06, D-6). Callers receive
	// typed sub-structs instead of os.Getenv sprinkled through main.
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	// Install the process-global slog handler BEFORE spawning any goroutine
	// (Pitfall 5): slog.SetDefault is not safe to race against concurrent
	// readers, and NewWebhookManager.Start(), the whatsmeow adapter, and the
	// HTTP server below all spawn goroutines.
	whatsapp.InitLogging(cfg.Log)
	log.Print(cfg.Banner())

	// API key: a missing value is intentionally non-fatal today (backward
	// compatible with pre-04-06 behaviour) but logged loudly.
	apiKey := cfg.MCP.APIKey
	if apiKey == "" {
		log.Println("Warning: MCP_API_KEY not set, using default (insecure!)")
		apiKey = "change-me-in-production"
	}

	httpPort := cfg.MCP.Port

	// Legacy log level env (informational only until slog migration lands in 04-07).
	logLevel := cfg.Log.Level
	log.Printf("Log level: %s", logLevel)

	timezoneName := cfg.WhatsApp.Timezone
	timezone, err := time.LoadLocation(timezoneName)
	if err != nil {
		log.Printf("Warning: Invalid timezone '%s', using UTC: %v", timezoneName, err)
		timezone = time.UTC
	}
	log.Printf("Timezone: %s", timezone.String())

	// ensure data directories exist
	if err := paths.EnsureDataDirectories(); err != nil {
		log.Fatal("Failed to create data directories:", err)
	}

	// initialize database
	db, err := storage.InitDB()
	if err != nil {
		log.Fatal("Failed to init DB:", err)
	}
	defer db.Close()

	msgRepo := messaging.NewRepository(db)
	log.Println("Message storage initialized")

	whRepo := webhooks.NewRepository(db)
	log.Println("Webhook storage initialized")

	// initialize webhook system — cfg.Webhook is the config.WebhookConfig
	// sub-struct loaded above (single source of truth, plan 04-06).
	webhookConfig := &cfg.Webhook
	webhookLogger := log.New(os.Stdout, "[WEBHOOK] ", log.LstdFlags)
	webhookManager := webhook.NewWebhookManager(whRepo, webhookConfig, webhookLogger)

	// Register primary webhook from env var if configured.
	// Note: Changing WEBHOOK_URL and restarting will update the existing "system:primary" webhook.
	// The old URL will be replaced. To use multiple webhooks, register them via the API instead.
	if webhookConfig.PrimaryURL != "" {
		primaryWebhook := webhooks.Registration{
			ID:         "system:primary",
			URL:        webhookConfig.PrimaryURL,
			EventTypes: []string{"message"},
			Active:     true,
			CreatedAt:  time.Now(),
			UpdatedAt:  time.Now(),
		}
		// Use upsert to create or update the primary webhook
		if err := whRepo.UpsertWebhook(context.Background(), primaryWebhook); err != nil {
			log.Printf("Warning: Failed to register primary webhook: %v", err)
		} else {
			log.Println("Primary webhook registered from WEBHOOK_URL")
		}
	}

	webhookManager.Start()
	log.Println("Webhook manager started")

	// initialize WhatsApp adapter (owns the whatsmeow dependency)
	adapter, err := whatsmeowadapter.New(whatsmeowadapter.Config{
		LogLevel: logLevel,
		DataDir:  paths.WhatsAppAuthDBPath,
		LogPath:  paths.WhatsAppLogPath,
	})
	if err != nil {
		log.Fatal("Failed to initialize WhatsApp adapter:", err)
	}
	log.Println("WhatsApp adapter initialized")

	// initialize WhatsApp client (thin domain orchestrator over the adapter)
	mediaConfig := whatsapp.LoadMediaConfig()
	waClient, err := whatsapp.NewClient(adapter, msgRepo, webhookManager, mediaConfig, adapter.Logger())
	if err != nil {
		log.Fatal("Failed to create WhatsApp client:", err)
	}
	log.Println("WhatsApp client created")

	// check authentication and connect
	if !waClient.IsLoggedIn() {
		log.Println("Not logged in. Please scan QR code:")

		ctx := context.Background()
		qrChan, err := waClient.GetQRChannel(ctx)
		if err != nil {
			log.Fatal("Failed to get QR channel:", err)
		}

		for evt := range qrChan {
			if evt.Event == "code" {
				fmt.Println("\nScan the QR code below:")
				qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)
				if err := qrcode.WriteFile(evt.Code, qrcode.Low, 256, paths.QRCodePath); err != nil {
					log.Printf("Warning: failed to save QR code to %s: %v", paths.QRCodePath, err)
				} else {
					fmt.Println("\nQR Code also saved to qr.png")
				}
			} else {
				log.Println("QR event:", evt.Event)
			}
		}
	} else {
		log.Println("Already logged in")

		if err := waClient.Connect(); err != nil {
			log.Fatal("Failed to connect:", err)
		}
		log.Println("Connected to WhatsApp")
	}

	// initialize MCP server
	mcpServer := mcp.NewMCPServer(waClient, msgRepo, timezone)
	log.Println("MCP server initialized")

	mux := http.NewServeMux()

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if waClient.IsLoggedIn() {
			w.WriteHeader(http.StatusOK)
			if _, err := w.Write([]byte("OK")); err != nil {
				log.Printf("health check write: %v", err)
			}
		} else {
			w.WriteHeader(http.StatusServiceUnavailable)
			if _, err := w.Write([]byte("WhatsApp not connected")); err != nil {
				log.Printf("health check write: %v", err)
			}
		}
	})

	streamableServer := server.NewStreamableHTTPServer(
		mcpServer.GetServer(),
		server.WithEndpointPath("/mcp"),
	)

	// MCP endpoint with API key in path
	mux.HandleFunc("/mcp/", func(w http.ResponseWriter, r *http.Request) {
		// Extract API key from URL path: /mcp/{apiKey}
		path := strings.TrimPrefix(r.URL.Path, "/mcp/")
		providedKey := strings.Split(path, "/")[0] // Get first segment after /mcp/

		if providedKey != apiKey {
			w.WriteHeader(http.StatusUnauthorized)
			if _, err := w.Write([]byte("Unauthorized: Invalid API key")); err != nil {
				log.Printf("unauthorized response write: %v", err)
			}
			return
		}

		// Create a new request with the remaining path
		remainingPath := strings.TrimPrefix(path, providedKey)
		if !strings.HasPrefix(remainingPath, "/") {
			remainingPath = "/" + remainingPath
		}
		r.URL.Path = "/mcp" + remainingPath

		// Serve the MCP request
		streamableServer.ServeHTTP(w, r)
	})

	// Webhook management API
	webhookHandler := webhook.NewHandler(webhookManager, whRepo, apiKey, webhookConfig.AllowPrivateTargets)

	mux.HandleFunc("/api/webhooks", func(w http.ResponseWriter, r *http.Request) {
		if !webhookHandler.ValidateAuth(r) {
			http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}

		switch r.Method {
		case http.MethodPost:
			webhookHandler.CreateWebhook(w, r)
		case http.MethodGet:
			webhookHandler.ListWebhooks(w, r)
		default:
			http.Error(w, `{"error":"Method not allowed"}`, http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/webhooks/", func(w http.ResponseWriter, r *http.Request) {
		if !webhookHandler.ValidateAuth(r) {
			http.Error(w, `{"error":"Unauthorized"}`, http.StatusUnauthorized)
			return
		}

		webhookHandler.HandleWebhookByID(w, r)
	})

	httpServer := &http.Server{
		Addr:    ":" + httpPort,
		Handler: mux,
	}

	// start server in background
	go func() {
		log.Printf("Starting server on http://0.0.0.0:%s", httpPort)
		log.Printf("- Health check: http://0.0.0.0:%s/health", httpPort)
		log.Printf("- MCP endpoint: http://0.0.0.0:%s/mcp/{API_KEY}", httpPort)
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server error: %v", err)
		}
	}()

	log.Println("WhatsApp MCP running. Press Ctrl+C to stop.")

	// wait for interrupt
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)
	<-sigChan

	log.Println("\nShutting down...")

	// graceful shutdown
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// shutdown HTTP server
	if err := httpServer.Shutdown(ctx); err != nil {
		log.Printf("HTTP server shutdown error: %v", err)
	}

	// Disconnect WhatsApp BEFORE stopping the webhook manager so that no new
	// *events.Message callbacks can call webhookManager.EmitMessageEvent after
	// deliveryChan is closed. The fast-path ctx.Err() check in EmitMessageEvent
	// is the primary guard; this ordering is defense in depth.
	waClient.Disconnect()

	// stop webhook manager
	webhookManager.Stop()
	log.Println("Webhook manager stopped")

	log.Println("Shutdown complete")

}
