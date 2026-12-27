# Backups and upgrades

What to do to keep an OpenConsentry installation safe over time: backups and what a restore means, upgrades, checking the evidence chain, and rotating keys and secrets. It is for whoever operates the server. Setup is in [Running in production](./production).

The server is stateless. Everything that matters is in PostgreSQL.

## Backups

Back up the whole database: point-in-time recovery if you can, at least a daily `pg_dump`.

```sh
# from a host that can reach the database, with the owner or another role that can read everything
pg_dump --format=custom --file=openconsentry-$(date +%F).dump "postgres://oc_owner:…@db:5432/openconsentry"
```

With the Compose setup in [Running in production](./production):

```sh
docker compose exec -T postgres pg_dump -U postgres --format=custom openconsentry > openconsentry-$(date +%F).dump
```

Encrypt backups and store them away from the database host. They contain personal data: customer ids, IP addresses, user agents and metadata.

### What a restore means for erasures

A backup holds personal data as it was when it was taken. **If you restore one, every erasure made after it is undone.** The customers come back with their raw data.

So:
- Keep backups no longer than your erasure promise to users allows.
- Keep the tombstone key (`OC_TOMBSTONE_KEY`) with your secrets, not in the database backup; a restored database needs the same key.
- After a restore, re-apply the erasures. The audit log lists them as `customer.erased`, and the customer ids that were erased after the backup are in your own deletion records. Call `DELETE /v1/customers/{id}` ([API](../reference/api#customers)) again for each.
- Network retention (raw IP and user agent deleted after N days) is re-applied by the hourly job after a restore, as long as the setting is still in the workspace.

See [Personal data](../system/privacy#backups).

### Restoring

```sh
createdb … # as a superuser, with the owner role as OWNER, as in Running in production
pg_restore --no-owner --role=oc_owner --dbname=openconsentry openconsentry-2026-12-15.dump
```

Then:
1. Re-run the grants for the runtime role ([Database roles](../reference/deployment#database-roles)).
2. Start the server, which refuses to start if migrations are pending.
3. [Verify the evidence chain](#verifying-the-evidence-chain) for every workspace and mode.
4. Re-apply erasures.

Test a restore before you need one.

## Upgrades

Migrations are forward-only. There is no down migration, so take a backup before you upgrade.

1. **Back up** the database.
2. **Pull or build the new image.** Tag images by version (`openconsentry:0.2.0`) so you can roll back the code.
3. **Run migrations with the owner role**, using the new image:

   ```sh
   docker run --rm -e OC_DATABASE_URL='postgres://oc_owner:…@db/openconsentry' openconsentry:0.2.0 migrate
   ```

   It prints `applied …` for each migration, or `database is up to date`.
4. **Re-run the grants** for the runtime role, as the owner, if the release added tables (migration 0007, for example, adds `document_renders` and `event_evidence`):

   ```sql
   GRANT USAGE ON SCHEMA public TO oc_app;
   GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO oc_app;
   GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO oc_app;
   REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON schema_migrations FROM oc_app;
   REVOKE UPDATE, DELETE, TRUNCATE ON consent_events, audit_log, consent_requests, import_tombstones FROM oc_app;
   REVOKE DELETE, TRUNCATE ON event_evidence FROM oc_app;
   ```
5. **Roll the servers** one at a time with start-first ordering, so a new instance is ready before an old one stops ([Deployment](../reference/deployment#it-sits-in-the-critical-path)).

The server runs as the runtime role with `OC_AUTO_MIGRATE` off. At startup it checks that no migration is pending and refuses to start otherwise. Each applied migration is recorded with the SHA-256 of its file; if a migration the database already has differs from the one in the image, both `migrate` and `serve` refuse with an error naming it, because the schema would not be what the code expects. That means a new image started before step 3 fails to start, and the old instances keep serving.

Rolling back the **code** is only safe while the old code works with the migrated schema. After a release that changed the schema, roll back by restoring the backup, which also undoes erasures made since: see above.

## Verifying the evidence chain

Every decision is an event in a hash chain, one chain per workspace and mode. Verify it:
- before you hand evidence to an auditor or a court;
- after restoring a backup;
- after any manual database work;
- regularly, since it is read-only.

From the command line, against the database the server uses:

```sh
docker compose exec openconsentry /openconsentry verify --workspace my-app --mode live
```

`--workspace` is the workspace slug; `--mode` is `live` (default) or `test`. It reads the whole chain in one snapshot and prints a JSON report:

```json
{ "mode": "live", "events": 812, "head_seq": 812, "head_hash": "…", "ok": true,
  "personal_checked": 790, "checked_at": "…" }
```

The exit code is 0 when `ok` is true. When it is not, the report names `first_bad_seq` and a `problem`, and the command exits with an error, so you can use it in a cron job or monitor. In the panel, **Verify** does the same for publishers and admins, and a failure is also logged as `event=evidence.chain_broken` ([Logs](./observability#what-to-alert-on)).

Verification proves the chain is internally consistent. To detect a chain **rewritten** by someone with database access, compare against the anchors: every hour each instance logs `event=chain.anchor` with `seq` and `head_hash` for every chain. Keep these logs where database administrators cannot edit them, and compare a logged `head_hash` with the hash of the event at that `seq`. See [Evidence](../system/evidence#against-someone-with-database-access).

## Management tokens

Scripts and provisioning jobs use the management API with a management token (`oc_mgmt_…`); see [Management API](../reference/management-api). The first token has to come from the server itself, since a token cannot create tokens. On a host with the server's configuration (the same environment as `serve`):

```sh
openconsentry token create --instance --name provisioner \
  --scopes read,workspaces:write,documents:write,documents:publish,gates:write,keys:write
```

It prints the token once on standard output: store it in your secret store right away. With the Compose setup, run it in the server's container: `docker compose exec openconsentry /openconsentry token create …`. `openconsentry token list` lists the instance tokens (`--workspace SLUG` for a workspace's) with their last use; `openconsentry token revoke --id ID` revokes one. These commands write to the database directly and are audited with `via: cli`.

The job then uses the token from anywhere that reaches the server:

```sh
export OC_API_URL=https://consent.example.com OC_MGMT_TOKEN=…   # from your secret store
openconsentry whoami
```

Instance administrators can also create instance tokens in the panel, under *Instance administration*.

## Rotating keys and secrets

| What | How |
|---|---|
| **Application keys** (`oc_live_…`, `oc_test_…`) | In the panel under **Developers**, create a new key, deploy it to your app, then revoke the old one. Revoking is immediate and also kills the client tokens that key issued, so users may be asked for a new token once. Do this when someone with access leaves: the remove-member dialog lists the keys they created. |
| **Limited keys** | The same way. Their scopes cannot be changed, so a new key is also how you change them. |
| **Import keys** | Revoke when the import is done. |
| **Management tokens** (`oc_mgmt_…`) | Use **Rotate** (panel: *Tokens* for a workspace token, *Instance administration* for an instance token; or `openconsentry token rotate ID`). It shows the new token once and keeps the old one working for an overlap (7 days by default; `--overlap 72h`, up to 90 days, `0` ends it at once). Put the new token where the job reads `OC_MGMT_TOKEN`, check it with `openconsentry whoami`, then revoke the old one, or let the overlap run out. An instance token's workspaces move to the new token, and the old one still reaches them during the overlap, so no workspace token stopgap is needed. If the old token may have leaked, rotate with an overlap of `0`. A token can also revoke itself (`DELETE /api/v1/tokens/{its id}`). The list shows each token's last use. See [Rotating a token](../reference/management-api#rotating-a-token). |
| **OIDC client secret** | Create a new secret in your identity provider, update the file behind `OC_OIDC_CLIENT_SECRET_FILE`, and restart the instances. |
| **Database passwords** | `ALTER ROLE oc_app PASSWORD '…'`, update the file behind `OC_DATABASE_URL_FILE`, and restart. Rotate the owner password separately; the server does not use it. |
| **Panel sessions** | Changing a password, disabling an account or removing a member ends that account's sessions at once. |
| **Client tokens** | They expire on their own (15 minutes by default, `OC_CLIENT_TOKEN_TTL`). |
| **Tombstone key** (`OC_TOMBSTONE_KEY`) | Don't rotate it. Tombstones made with the old key are no longer recognized, so source ids of customers erased before the change could be imported again; the server refuses to start with a different key. If you must, stop the servers, set the new key and run `openconsentry tombstone-key replace --confirm`. Back it up with your other secrets, separately from the database. See [configuration](../reference/configuration#erasure-and-import). |

The server has no master encryption key to rotate. The tombstone key above is not one: it only lets the server recognize the source ids of erased customers' imported decisions. The keys that protect personal fingerprints in the evidence are random values per customer and per event, stored in the database, and are deleted when a customer is erased or network retention applies. They are part of the data you back up.
