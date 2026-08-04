package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/MicahParks/keyfunc/v3"
)

func main() {
	port := env("PORT", "8104")
	bind := env("BIND", "0.0.0.0")
	jwksURL := env("IAM_JWKS_URL", "https://iam.byzantineapp.dev/.well-known/jwks.json")
	timeoutSec := envInt("FETCH_TIMEOUT_SEC", 15)
	maxBytes := envInt("FETCH_MAX_BYTES", 2_000_000)
	defaultMaxChars := envInt("FETCH_DEFAULT_MAX_CHARS", 12000)
	userAgent := env("FETCH_USER_AGENT", "byz-fetch/1.0 (+https://byzantineapp.dev)")
	kafkaEnabled := envBool("KAFKA_ENABLED", true)
	kafkaBootstrap := env("KAFKA_BOOTSTRAP", "localhost:9092")
	kafkaTopic := env("KAFKA_TOPIC_FETCH", "byz.fetch.request")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	jwks, err := keyfunc.NewDefaultCtx(ctx, []string{jwksURL})
	if err != nil {
		log.Fatalf("jwks: %v", err)
	}

	kafka, err := NewKafkaPublisher(splitCSV(kafkaBootstrap), kafkaEnabled, kafkaTopic)
	if err != nil {
		log.Fatalf("kafka: %v", err)
	}
	defer kafka.Close()

	fetcher := NewFetcher(timeoutSec, maxBytes, defaultMaxChars, userAgent)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", withCORS(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "UP"})
	}))
	mux.HandleFunc("/actuator/health", withCORS(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"status":          "UP",
			"timeoutSec":      timeoutSec,
			"maxBytes":        maxBytes,
			"defaultMaxChars": defaultMaxChars,
			"jsRendering":     false,
			"modes":           []string{"static"},
			"kafka":           kafkaEnabled,
			"kafkaTopic":      kafkaTopic,
			"auth":            "jwt",
		})
	}))
	mux.HandleFunc("/api/v1/fetch", withCORS(withJWT(jwks, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		claims, ok := claimsFrom(r.Context())
		if !ok {
			writeProblem(w, http.StatusUnauthorized, "Unauthorized", "missing claims")
			return
		}
		var req FetchRequest
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
			writeProblem(w, http.StatusBadRequest, "Bad Request", "invalid JSON body")
			return
		}

		started := time.Now()
		callCtx, cancel := context.WithTimeout(r.Context(), time.Duration(timeoutSec+2)*time.Second)
		defer cancel()
		out, err := fetcher.Fetch(callCtx, req)
		latencyMs := time.Since(started).Milliseconds()

		base := FetchEvent{
			OrganizationID: claims.OrganizationID,
			TenantID:       tenantPtr(claims.TenantID),
			UserID:         ownerUserID(claims),
			ClientID:       claims.ClientID,
			URL:            req.URL,
			Host:           hostOf(req.URL),
			Format:         req.Format,
			LatencyMs:      latencyMs,
		}

		if err != nil {
			log.Printf("fetch org=%s url=%q: %v", claims.OrganizationID, req.URL, err)
			ev := base
			ev.Error = err.Error()
			if isBlockedErr(err) {
				ev.Type = "fetch.blocked"
				ev.Reason = err.Error()
				kafka.PublishFetch(ev)
			} else {
				ev.Type = "fetch.failed"
				kafka.PublishFetch(ev)
			}
			writeProblem(w, http.StatusBadRequest, "Bad Request", err.Error())
			return
		}

		ev := base
		ev.Type = "fetch.completed"
		ev.FinalURL = out.FinalURL
		ev.Host = hostOf(out.FinalURL)
		if ev.Host == "" {
			ev.Host = hostOf(out.URL)
		}
		ev.Status = out.Status
		ev.ContentType = out.ContentType
		ev.Title = out.Title
		ev.Format = out.Format
		ev.BytesRead = out.BytesRead
		ev.ContentChars = utf8.RuneCountInString(out.Content)
		ev.Truncated = out.Truncated
		kafka.PublishFetch(ev)

		log.Printf("fetch org=%s status=%d url=%s final=%s bytes=%d truncated=%v",
			claims.OrganizationID, out.Status, out.URL, out.FinalURL, out.BytesRead, out.Truncated)
		writeJSON(w, http.StatusOK, out)
	})))

	addr := bind + ":" + port
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Printf("byz-fetch listening on http://%s jwks=%s kafka=%v topic=%s auth=jwt",
			addr, jwksURL, kafkaEnabled, kafkaTopic)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http: %v", err)
		}
	}()

	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	log.Printf("shutdown")
}
