# Any language (HTTP)

How to use OpenConsentry from a language that has no SDK, with plain HTTP and JSON. It is for backend developers. The complete endpoint list is in the [API reference](../reference/api).

Examples use `$KEY` for an application key (`oc_test_…` or `oc_live_…`) and `https://consent.example.com` for your server.

## Authentication

Send the key on every request:

```
Authorization: Bearer oc_test_…
Content-Type: application/json
```

The key belongs to one workspace and one mode. Keep it on your server. Bodies are JSON, and unknown fields are rejected.

## Check a gate

```sh
curl -s https://consent.example.com/v1/gates/signup/check \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{"customer":"user-42","language":"en"}'
```

The answer has `decision` set to `allow` or `consent_required`. When consent is required, `pending` lists the documents to show, each with `title`, `body_html`, `version_id` and `sha256`. `optional_pending` lists optional documents. See [Gates](../system/gates).

Continue only when `decision` is exactly `allow`.

## Record decisions

Send back the `version_id` and `sha256` you were given, with `accept` or `decline`:

```sh
curl -s https://consent.example.com/v1/consents \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{
    "customer": "user-42",
    "gate": "signup",
    "language": "en",
    "idempotency_key": "signup-user-42-1",
    "decisions": [
      { "document": "terms", "version_id": "…", "sha256": "…", "action": "accept" }
    ],
    "ip": "203.0.113.9",
    "user_agent": "Mozilla/5.0 …",
    "metadata": { "screen": "signup" }
  }'
```

The answer is `201` with `{ "events": [...], "replayed": false, "gate": {...} }`. `gate` is the gate's new answer when you named a gate, so you can continue without another check.

`ip`, `user_agent` and `metadata` are optional. `ip` and `user_agent` are the end user's.

## Withdraw

```sh
curl -s https://consent.example.com/v1/consents/withdraw \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{"customer":"user-42","document":"marketing","idempotency_key":"withdraw-marketing-user-42-1"}'
```

## Client tokens

For a browser or mobile app:

```sh
curl -s https://consent.example.com/v1/client-tokens \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{"customer":"user-42"}'
```

The answer is `{ "token": "oc_ct_…", "expires_at": "…", "customer": "user-42", "mode": "test" }`.

## Idempotency

Every write needs an `idempotency_key` (at most 200 characters, scoped to the customer). Generate a random one per user action and **reuse it when you retry** that action.

| Case | Result |
|---|---|
| Same key, same body | The first receipt again, with `"replayed": true` (status 200) |
| Same key, different body | `409 idempotency_mismatch` |

## Errors

```json
{ "error": { "code": "version_mismatch", "message": "…", "details": {} } }
```

| Status | Codes | What to do |
|---|---|---|
| 400 | `invalid_request` | Fix the request. Do not retry. |
| 401 | `unauthorized` | Wrong, revoked or expired key or token. |
| 403 | `forbidden` | Origin not allowed, or the wrong kind of token or key. |
| 404 | `not_found` | Unknown gate, document or customer. |
| 409 | `version_mismatch` | A newer version took effect. Check the gate again, show the new text. |
| 409 | `idempotency_mismatch` | You reused a key with a different body. |
| 409 | `gate_misconfigured` | The gate has no documents, or a required document has no version in effect. Fix it in the panel. Treat as not allowed. |
| 409 | `document_unpublished`, `document_archived` | The document cannot be used right now. |
| 409 | `nothing_to_withdraw` | The customer has no standing acceptance. |
| 409 | `import_conflict`, `import_in_progress` | Import only. |
| 5xx | | Server error. Retry once, then fail closed. |

## Fail closed and retry

- Treat any error, timeout or answer other than `allow` as "not allowed".
- Use a short timeout, 5 s per attempt like the SDKs.
- Retry **once** after a dropped connection, a timeout or a 502/503/504. Never retry a 4xx.
- Do not cache `allow` beyond the current request.

## Python example

```python
import os
import uuid
import requests

BASE = "https://consent.example.com"
HEADERS = {"Authorization": f"Bearer {os.environ['OPENCONSENTRY_KEY']}"}
RETRYABLE = {502, 503, 504}


def call(method, path, body=None):
    """One request with a 5 s timeout and one retry. Raises on failure."""
    last = None
    for _ in range(2):
        try:
            r = requests.request(method, BASE + path, json=body, headers=HEADERS, timeout=5)
        except (requests.ConnectionError, requests.Timeout) as e:
            last = e
            continue
        if r.status_code in RETRYABLE:
            last = RuntimeError(f"status {r.status_code}")
            continue
        if not r.ok:
            raise RuntimeError(r.json().get("error", {}).get("code", r.status_code))
        return r.json()
    raise last


def allowed(customer, gate):
    try:
        res = call("POST", f"/v1/gates/{gate}/check", {"customer": customer})
    except Exception:
        return False, None  # fail closed
    return res["decision"] == "allow", res


ok, res = allowed("user-42", "signup")
if not ok and res:
    key = str(uuid.uuid4())  # keep it if you retry this same action
    decisions = [
        {"document": d["document"], "version_id": d["version_id"], "sha256": d["sha256"], "action": "accept"}
        for d in res["pending"]
    ]
    receipt = call("POST", "/v1/consents", {
        "customer": "user-42", "gate": "signup", "idempotency_key": key, "decisions": decisions,
    })
    ok = receipt.get("gate", {}).get("decision") == "allow"
```

URL-encode the gate key and customer id when they go into a path. Customer ids are your own user ids: 1 to 200 characters, no control characters, and not starting with `erased:`.
