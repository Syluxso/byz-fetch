# byz-fetch

Light **static** web fetch + text extraction service for Byzantine (agent tools / admin testing).

- Auth: **IAM JWT only** (user password grant or service `client_credentials`)
- SSRF protections (http/https only, block localhost/private IPs)
- Readability-style HTML → markdown/text
- No JS rendering (blocked/challenge pages return as-is)
- Kafka audit on `byz.fetch.request`: `fetch.completed` / `fetch.blocked` / `fetch.failed` (no page body)

| Setting | Default |
|---------|---------|
| HTTP | `8104` |
| Fetch API | `POST /api/v1/fetch` |
| Kafka topic | `byz.fetch.request` |
| JWKS | `IAM_JWKS_URL` |

```bash
# User JWT
curl -s -X POST http://127.0.0.1:8104/api/v1/fetch \
  -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/json" \
  -d '{"url":"https://example.com","format":"markdown","maxChars":8000}'

# Service JWT (byz-agent uses the same path)
curl -s -X POST http://127.0.0.1:8082/api/v1/oauth/token \
  -H "Content-Type: application/json" \
  -d '{"grantType":"client_credentials","clientId":"byz-agent","clientSecret":"YOUR_SECRET"}'
```

Agent configures `IAM_CLIENT_ID` / `IAM_CLIENT_SECRET` and calls this API with the resulting Bearer token — no shared internal key.
