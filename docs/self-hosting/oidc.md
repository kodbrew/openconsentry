# Other OIDC providers

How to connect Keycloak, Google or any OpenID Connect provider to the OpenConsentry panel. It is for whoever runs the server. Authentik has its own page: [Connecting Authentik](./authentik).

Single sign-on only affects who can sign in to the **panel**. Your applications talk to OpenConsentry with API keys and client tokens, not through your identity provider.

## What every provider needs

OpenConsentry uses the OIDC authorization code flow with PKCE, as a confidential client.

1. In the provider, register a client with the redirect URI `${OC_PUBLIC_URL}/auth/oidc/callback` (for example `https://consent.example.com/auth/oidc/callback`), type confidential, with a client secret.
2. Make sure the ID token (or the UserInfo response) carries `email` and `email_verified: true`. Accounts are matched by verified email.
3. Set the variables:

| Variable | |
|---|---|
| `OC_OIDC_ISSUER` | Issuer URL. Discovery is read from `/.well-known/openid-configuration` under it. It must equal the `issuer` the provider reports. |
| `OC_OIDC_CLIENT_ID` | Required |
| `OC_OIDC_CLIENT_SECRET` or `OC_OIDC_CLIENT_SECRET_FILE` | Required; prefer the file |
| `OC_OIDC_SCOPES` | Default `openid email profile`. Add a scope here when your provider needs one to send groups. |
| `OC_OIDC_GROUPS_CLAIM` | Default `groups` |
| `OC_OIDC_ADMIN_GROUP` | Optional. Members are superadmins and nobody else is; checked at every sign-in. |
| `OC_OIDC_AUTO_CREATE` | Default `false`. Create accounts (without workspaces) for unknown verified emails. |
| `OC_OIDC_LINK_EXISTING` | Default `false`. Let SSO take over an account that has a password or has signed in. |
| `OC_OIDC_BUTTON_LABEL` | Default `Single sign-on` |
| `OC_AUTH_LOCAL` | Set `false` to turn off email and password sign-in |

See [Configuration](../reference/configuration#oidc-authentik-keycloak-google) for the full text, and the [first-admin flow](./authentik#first-admin), which is the same for every provider. The server makes outbound calls only to the provider (discovery, token, keys) and honors `HTTPS_PROXY` and `NO_PROXY`.

## Keycloak

1. In your realm open **Clients** and create a client of type **OpenID Connect**. Give it a client ID, for example `openconsentry`.
2. Turn **Client authentication** on. That makes it a confidential client, and a **Credentials** tab with the client secret appears.
3. Under **Valid redirect URIs** add `https://consent.example.com/auth/oidc/callback`. Keycloak compares redirect URIs as exact, case-sensitive strings.
4. The issuer is the realm URL:

   ```
   OC_OIDC_ISSUER=https://keycloak.example.com/realms/myrealm
   ```

   The discovery document is at `/realms/myrealm/.well-known/openid-configuration`; its `issuer` shows the exact value. On older Keycloak versions (before 17, the WildFly distribution) the path starts with `/auth/realms/…`; use the issuer from the discovery document.
5. Groups: Keycloak does not put groups in tokens by default. Open **Clients** > your client > **Client scopes** > the dedicated scope `openconsentry-dedicated` > **Add mapper** > **By configuration** > **Group Membership**. Set **Token Claim Name** to `groups`, switch on **Add to ID token** (and **Add to userinfo**), and turn **Full group path** off if you want plain names. Then `OC_OIDC_ADMIN_GROUP` is the group name (`openconsentry-admins`), or with the full path on, the path (`/openconsentry-admins`). The comparison is exact.
6. Users need a verified email: in **Users**, switch **Email verified** on, or enable email verification in the realm.

## Google

Google sign-in works for panel accounts, with these limits:

1. In the Google Cloud console create an **OAuth client ID** of type **Web application**, and add `https://consent.example.com/auth/oidc/callback` as an authorized redirect URI. Copy the client ID and secret.
2. Set the issuer to Google's:

   ```
   OC_OIDC_ISSUER=https://accounts.google.com
   ```
3. Google sends `email` and `email_verified` with the default scopes.

**Google has no groups claim**, so `OC_OIDC_ADMIN_GROUP` does not apply. Leave it unset. Create the first administrator on the panel's [first-run setup screen](./production#first-administrator) (password sign-in stays on for it), add an instance administrator account for your Google address under **Instance administration**, and sign in with Google using that address: the first sign-in claims the account. Invite everyone else from the panel. Because anyone with a Google account can reach the sign-in, keep `OC_OIDC_AUTO_CREATE=false`, so that only invited people get in.

## Any other OIDC provider

Anything that offers standard OIDC discovery works. Checklist:

- Discovery at `${OC_OIDC_ISSUER}/.well-known/openid-configuration` (OpenConsentry appends the path; a trailing slash on the issuer is fine only if the provider's own `issuer` also has it).
- Authorization code flow, PKCE (S256), confidential client, `client_secret` at the token endpoint.
- `email` and `email_verified` claims, `sub` stable per user.
- Groups as a JSON array of strings in the claim named by `OC_OIDC_GROUPS_CLAIM`, if you use `OC_OIDC_ADMIN_GROUP`. If the claim is not in the ID token, OpenConsentry also looks in the UserInfo response.

## Troubleshooting

The login page shows an error code, and the log has `event=auth.oidc_failed` with a `reason`. The table in [Connecting Authentik](./authentik#troubleshooting) applies to every provider. The usual causes:

| Code | Cause |
|---|---|
| `sso_unavailable` | Discovery failed: wrong `OC_OIDC_ISSUER`, DNS, TLS, or no route to the provider |
| `sso_failed` | Issuer mismatch, wrong client secret, bad redirect URI |
| `sso_email_unverified` | No `email`, or `email_verified` not true |
| `sso_not_invited` | Unknown person and `OC_OIDC_AUTO_CREATE` is off |
| `sso_link_refused` | Existing account with a password or earlier sign-in; see `OC_OIDC_LINK_EXISTING` |
| Admin group ineffective | Claim missing from the token, or name differs from `OC_OIDC_ADMIN_GROUP` |
