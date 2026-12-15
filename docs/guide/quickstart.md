# Quick start

This runs OpenConsentry on your machine with Docker, creates your first workspace, and makes a first gate check. Plan for about ten minutes.

## 1. Start PostgreSQL and the server

```sh
git clone https://github.com/kodbrew/openconsentry
cd openconsentry
docker compose up -d --wait        # PostgreSQL on 127.0.0.1:5453
docker build -t openconsentry .
docker run -d --name openconsentry -p 8080:8080 \
  -e OC_DATABASE_URL='postgres://openconsentry:openconsentry@host.docker.internal:5453/openconsentry?sslmode=disable' \
  -e OC_TOMBSTONE_KEY="$(openssl rand -hex 32)" \
  -e OC_AUTO_MIGRATE=true \
  openconsentry
```

`OC_TOMBSTONE_KEY` is a server secret used when customers are erased; a random one is fine for a trial. For a real installation, generate it once and keep it, see [configuration](../reference/configuration#erasure-and-import).

On Linux, add `--add-host=host.docker.internal:host-gateway` to `docker run`.

## 2. Create the first admin

```sh
docker exec openconsentry /openconsentry user create --email you@example.com --superadmin --password-link
```

Open the printed link, choose a password, and sign in at http://localhost:8080.

## 3. Set up a workspace

In the panel:
1. **Create a workspace** for your app, and choose its languages.
2. **Documents → New document.** For example key `terms`, "Terms of use". Write the text and **Publish**.
3. **Gates → New gate.** Key `signup`; add `terms` as required.
4. **Developers → New key.** Use **Test** and **Application**, and copy the secret: it is shown once.

## 4. Check the gate

```sh
curl -s localhost:8080/v1/gates/signup/check \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{"customer":"user-1"}'
```

The answer is `consent_required` with the terms in `pending`. Accept them with the `version_id` and `sha256` from that answer:

```sh
curl -s localhost:8080/v1/consents \
  -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' \
  -d '{"customer":"user-1","gate":"signup","idempotency_key":"first-try",
       "decisions":[{"document":"terms","version_id":"…","sha256":"…","action":"accept"}]}'
```

Check again and the answer is `allow`. The decision is now under **Evidence** in the panel.

Next: [add a gate to your app](./integrate) with an SDK.
