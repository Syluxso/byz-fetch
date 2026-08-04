package main

import (
	"context"
	"encoding/json"
	"log"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/twmb/franz-go/pkg/kgo"
)

// FetchEvent is emitted on byz.fetch.request (types: fetch.completed | fetch.blocked | fetch.failed).
// Never includes page body — metadata only for audit/observability.
type FetchEvent struct {
	EventID        string  `json:"eventId"`
	Type           string  `json:"type"`
	OccurredAt     string  `json:"occurredAt"`
	OrganizationID string  `json:"organizationId"`
	TenantID       *string `json:"tenantId,omitempty"`
	UserID         string  `json:"userId"`
	ClientID       string  `json:"clientId,omitempty"`
	URL            string  `json:"url"`
	FinalURL       string  `json:"finalUrl,omitempty"`
	Host           string  `json:"host,omitempty"`
	Status         int     `json:"status,omitempty"`
	ContentType    string  `json:"contentType,omitempty"`
	Title          string  `json:"title,omitempty"`
	Format         string  `json:"format,omitempty"`
	BytesRead      int     `json:"bytesRead,omitempty"`
	ContentChars   int     `json:"contentChars,omitempty"`
	Truncated      bool    `json:"truncated,omitempty"`
	LatencyMs      int64   `json:"latencyMs"`
	Error          string  `json:"error,omitempty"`
	Reason         string  `json:"reason,omitempty"` // blocked classification hint
}

type KafkaPublisher struct {
	client  *kgo.Client
	topic   string
	enabled bool
}

func NewKafkaPublisher(brokers []string, enabled bool, topic string) (*KafkaPublisher, error) {
	if !enabled {
		return &KafkaPublisher{enabled: false, topic: topic}, nil
	}
	if topic == "" {
		topic = "byz.fetch.request"
	}
	client, err := kgo.NewClient(
		kgo.SeedBrokers(brokers...),
		kgo.ClientID("byz-fetch"),
		kgo.ProducerBatchMaxBytes(1_000_000),
		kgo.RequiredAcks(kgo.AllISRAcks()),
		kgo.ProduceRequestTimeout(2*time.Second),
		kgo.RecordRetries(3),
	)
	if err != nil {
		return nil, err
	}
	return &KafkaPublisher{client: client, topic: topic, enabled: true}, nil
}

func (p *KafkaPublisher) Close() {
	if p != nil && p.client != nil {
		p.client.Close()
	}
}

func (p *KafkaPublisher) PublishFetch(ev FetchEvent) {
	if p == nil || !p.enabled || p.client == nil {
		return
	}
	if ev.EventID == "" {
		ev.EventID = uuid.NewString()
	}
	if ev.OccurredAt == "" {
		ev.OccurredAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	b, err := json.Marshal(ev)
	if err != nil {
		log.Printf("kafka marshal fetch: %v", err)
		return
	}
	key := ev.OrganizationID
	if key == "" {
		key = ev.EventID
	}
	rec := &kgo.Record{Topic: p.topic, Key: []byte(key), Value: b}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := p.client.ProduceSync(ctx, rec).FirstErr(); err != nil {
		log.Printf("kafka produce %s: %v", p.topic, err)
	}
}

func hostOf(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Hostname()
}

func tenantPtr(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func ownerUserID(c TokenClaims) string {
	if c.UserID != "" {
		return c.UserID
	}
	return c.Subject
}

func isBlockedErr(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "not allowed"),
		strings.Contains(msg, "localhost blocked"),
		strings.Contains(msg, "only http"),
		strings.Contains(msg, "host required"),
		strings.Contains(msg, "url required"),
		strings.Contains(msg, "invalid url"),
		strings.Contains(msg, "address"):
		return true
	default:
		return false
	}
}
