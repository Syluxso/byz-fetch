# byz-fetch

Light **static** web fetch + text extraction service for Byzantine (agent tools / admin testing).

- JWT required (same IAM JWKS as other services)
- SSRF protections (http/https only, block localhost/private IPs)
- Readability-style HTML → markdown/text
- No JS rendering (blocked/challenge pages return as-is)
- Kafka audit on `byz.fetch.request`: `fetch.completed` / `fetch.blocked` / `fetch.failed` (no page body)

| Setting | Default |
|---------|---------|
| HTTP | `8104` |
| Fetch API | `POST /api/v1/fetch` |
| Kafka topic | `byz.fetch.request` |

```bash
curl -s http://127.0.0.1:8104/actuator/health
curl -s -X POST http://127.0.0.1:8104/api/v1/fetch \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"url":"https://example.com","format":"markdown","maxChars":8000}'
```
