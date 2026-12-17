# Quick start

This runs OpenConsentry on your machine with Docker, creates your first workspace, and makes a first gate check. Plan for about ten minutes.

## 1. Start PostgreSQL and the server

```sh
git clone https://github.com/kodbrew/openconsentry
cd openconsentry
docker compose up -d --wait        # PostgreSQL on 127.0.0.1:5453
docker build -t openconsentry .
docker run -d --name openconsentry -p 127.0.0.1:8080:8080 \
  -e OC_DATABASE_URL='postgres://openconsentry:openconsentry@host.docker.internal:5453/openconsentry?sslmode=disable' \
  -e OC_TOMBSTONE_KEY="$(openssl rand -hex 32)" \
  -e OC_AUTO_MIGRATE=true \
  openconsentry
```

`OC_TOMBSTONE_KEY` is a server secret used when customers are erased; a random one is fine for a trial. For a real installation, generate it once and keep it, see [configuration](../reference/configuration#erasure-and-import).

On Linux, add `--add-host=host.docker.internal:host-gateway` to `docker run`.

## 2. Create the first administrator

Within 15 minutes of starting the server, open http://localhost:8080. A server without users shows **Create the first administrator** instead of the sign-in: enter your email, a name and a password of at least 12 characters, twice. The account is the instance administrator and is signed in right away. There is no command to run and nothing to copy from the logs.

![The first-run setup screen](/screenshots/first-run-light.webp){.screenshot .only-light}
![The first-run setup screen](/screenshots/first-run-dark.webp){.screenshot .only-dark}

::: warning Keep the port private until setup is done
Until the first administrator exists, anyone who can reach the panel's port can create it. The `docker run` above publishes the port on `127.0.0.1` only, so only your own machine can. On a server, keep the port private the same way (bound to 127.0.0.1, or reached through a VPN, an SSH tunnel or a firewall rule that admits only you) until you have created the administrator.
:::

If you open the panel later than 15 minutes after the start, it says *Setup timed out. Restart the container to open it again.* Run `docker restart openconsentry` and reload the page. More in [troubleshooting](../self-hosting/troubleshooting#setup-timed-out).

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
