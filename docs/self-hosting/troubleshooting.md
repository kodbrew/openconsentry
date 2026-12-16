# Troubleshooting and recovery

Problems with the first start and with getting back into the panel. For the setup itself, see [Running in production](./production#first-administrator).

## Setup timed out

The panel says *Setup timed out. Restart the container to open it again.*

The first administrator can be created only in the 15 minutes after the server process starts, and only if there was no user when it started. Restart the server and open the panel again within 15 minutes:

```sh
docker restart openconsentry                 # docker run
docker compose restart openconsentry         # Compose
docker service update --force openconsentry  # Swarm: each replica counts from its own start
```

![The timed-out screen](/screenshots/first-run-timed-out.webp){.screenshot}

A running server never opens the setup again, even when every user is deleted later; only a restart with an empty users table does.

## "Open the panel by its address"

The panel says *For the first setup, open the panel by its IP address or over https.*

Until the first administrator exists, the setup screen answers only over https (directly, or through a proxy listed in `OC_TRUSTED_PROXIES` that sends `X-Forwarded-Proto: https`) or at a host that is an IP address or `localhost`. A host name over plain http is refused: a web page you visit during the setup could point its own name at your server's address and create the administrator through your browser. Reach the panel privately: publish the container's port on the server's loopback only (`127.0.0.1:8080:8080`), open an SSH tunnel (`ssh -L 8080:127.0.0.1:8080 <server>`), and open http://localhost:8080. On a private network or over a VPN, `http://<server IP>:8080` works too; do not open the port to the internet for it. After the setup, the panel works at any address.

## The setup screen does not appear

- **The sign-in page shows instead.** A user exists already; the setup is done. If nobody knows the password, see [below](#locked-out-administrator).
- **Single sign-on only.** With `OC_AUTH_LOCAL=false` there is no setup screen; the first administrator comes from the identity provider. See [Connecting Authentik](./authentik#first-admin).
- **"Too many attempts".** Setup attempts are limited per client IP, together with sign-in attempts. Wait 10 minutes.
- **Only single sign-on users exist, and none is an administrator** (the log says `auth.no_admin_possible` at start). Set `OC_OIDC_ADMIN_GROUP` to a group in your identity provider, restart, and sign in as a member of that group: it becomes an instance administrator.
- **The server log says `first-run check failed; the setup screen stays closed`.** The server could not read the users table when it started, for example because the database was not migrated yet. Fix the cause and restart.

The server logs the window at WARN when it opens (`first-run setup open until …`) and the creation at WARN with the new user's pseudonymous id only. The audit log keeps the email, the client IP and the user agent of the creation.

## Locked-out administrator

If the only administrator cannot sign in (a lost password, say), print a one-time password link for that account from the server's host:

```sh
docker exec openconsentry /openconsentry user password-link --email you@example.com
docker compose exec openconsentry /openconsentry user password-link --email you@example.com
```

It needs the server's database settings (`OC_DATABASE_URL` or `OC_DATABASE_URL_FILE`) in its environment, which the container already has. The link is valid for 7 days and works once: open it, choose a new password, and you are signed in. Set `OC_PUBLIC_URL` to have the full address printed; otherwise put your panel's address in front of `/setup#…`.

When another administrator can still sign in, they can issue the link from **Instance administration** instead; no command is needed.
