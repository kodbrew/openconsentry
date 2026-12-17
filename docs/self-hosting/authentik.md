# Connecting Authentik

Step-by-step setup of single sign-on for the OpenConsentry panel with [Authentik](https://goauthentik.io). It is for whoever runs both systems. Menu names follow the current Authentik documentation and can move between Authentik releases.

Hostnames below are examples: `consent.example.com` is OpenConsentry and `auth.example.com` is Authentik.

## What you need

- OpenConsentry running with `OC_PUBLIC_URL=https://consent.example.com` ([Running in production](./production)).
- Authentik with an administrator account.
- Redirect URI: `${OC_PUBLIC_URL}/auth/oidc/callback`, here `https://consent.example.com/auth/oidc/callback`.

## 1. Create the application and provider

1. In the Authentik Admin interface open **Applications** > **Applications** and click **New Application**.
2. Give it a name (`OpenConsentry`) and a **slug** (`openconsentry`). The slug becomes part of the issuer URL. Click **Next**.
3. Choose **OAuth2/OpenID Connect** as the provider type, then **Next**.
4. On **Configure Provider**:
   - **Authorization flow**: pick an authorization flow, for example the default explicit or implicit consent flow.
   - **Client type**: **Confidential**.
   - **Client ID** and **Client Secret**: Authentik generates them. Copy both; you need them below.
   - **Redirect URIs/Origins**: add `https://consent.example.com/auth/oidc/callback` with matching mode **Strict**.
   - **Signing Key**: select a signing key, for example the `authentik Self-signed Certificate` Authentik generates. OpenConsentry verifies the ID token with the provider's published keys.
   - **Scopes**: keep `openid`, `email` and `profile` selected (the default scope mappings).
5. Click **Create Application**. Under **Bindings** you can restrict which users or groups may use the application.

Redirect URI matching is exact, so scheme, host and path must equal `OC_PUBLIC_URL` plus `/auth/oidc/callback`.

## 2. The issuer URL

By default each provider has its own issuer, based on the application slug:

```
https://auth.example.com/application/o/openconsentry/
```

The OpenID discovery document is at that URL plus `.well-known/openid-configuration`. Open it in a browser to check. The `issuer` value in it must match `OC_OIDC_ISSUER` **exactly**, including the trailing slash. If you change the provider's **Issuer mode** (under **Advanced protocol settings**) to "Same identifier is used for all providers", the issuer becomes the root `https://auth.example.com/`, but discovery stays at the per-application path; leave the default unless you know you need it.

## 3. Groups claim (only for `OC_OIDC_ADMIN_GROUP`)

`OC_OIDC_ADMIN_GROUP` makes membership of an Authentik group the source of truth for instance superadmins. It needs a `groups` claim.

Authentik's default `profile` scope mapping already returns the user's group names in a `groups` claim, so a provider with the default scope mappings usually works without anything else. To check, or to add it explicitly:

1. Create the group: **Directory** > **Groups** > **Create**, for example `openconsentry-admins`, and add your administrators.
2. **Customization** > **Property Mappings** > **Create** > **Scope Mapping**. Name it `OpenConsentry groups`, set **Scope name** to `groups`, and use this expression:

   ```python
   return {
       "groups": [group.name for group in request.user.ak_groups.all()],
   }
   ```
3. Edit the provider, open **Advanced protocol settings**, and add this mapping to **Scopes**. Authentik only returns a mapping's claims when the client requests that scope **and** the mapping is assigned to the provider.
4. Set `OC_OIDC_SCOPES=openid email profile groups` so OpenConsentry requests the scope.

Claims of scope mappings are returned from the UserInfo endpoint; OpenConsentry reads the groups claim from the ID token and falls back to UserInfo, so it works either way. If your provider has **Include claims in id_token** switched off, UserInfo is used.

## 4. Configure OpenConsentry

| Variable | Value |
|---|---|
| `OC_OIDC_ISSUER` | `https://auth.example.com/application/o/openconsentry/` |
| `OC_OIDC_CLIENT_ID` | The client ID from step 1 |
| `OC_OIDC_CLIENT_SECRET_FILE` | Path of a file holding the client secret (or `OC_OIDC_CLIENT_SECRET`) |
| `OC_OIDC_SCOPES` | `openid email profile` (add `groups` if you did step 3 with a separate scope) |
| `OC_OIDC_ADMIN_GROUP` | `openconsentry-admins` (optional) |
| `OC_OIDC_BUTTON_LABEL` | Text of the sign-in button, for example `Sign in with Authentik` |
| `OC_OIDC_AUTO_CREATE` | `true` to let any user with a verified email in without an invitation (accounts have no workspaces) |
| `OC_AUTH_LOCAL` | `false` to turn off email and password sign-in |

All of them are described in [Configuration](../reference/configuration#oidc-authentik-keycloak-google). A Compose example:

```yaml
    environment:
      OC_PUBLIC_URL: https://consent.example.com
      OC_OIDC_ISSUER: https://auth.example.com/application/o/openconsentry/
      OC_OIDC_CLIENT_ID: your-client-id
      OC_OIDC_CLIENT_SECRET_FILE: /run/secrets/oc_oidc_secret
      OC_OIDC_ADMIN_GROUP: openconsentry-admins
      OC_OIDC_BUTTON_LABEL: Sign in with Authentik
    secrets: [oc_database_url, oc_tombstone_key, oc_oidc_secret]
```

Restart the server. The login page now shows the SSO button.

## First admin

How the first person gets in:

- **With `OC_OIDC_ADMIN_GROUP` set:** a member of the admin group who signs in for the first time is created as a superadmin automatically, even without `OC_OIDC_AUTO_CREATE`. Nothing else to do.
- **Without it:** leave password sign-in on (`OC_AUTH_LOCAL=true`, the default) for the first start and create the administrator on the panel's [first-run setup screen](./production#first-administrator). Then, under **Instance administration**, add an account with the email address Authentik will send and make it an instance administrator. Sign out and sign in with SSO using that email: the first SSO sign-in with that **verified** email claims the account. If you want single sign-on only, set `OC_AUTH_LOCAL=false` afterwards and restart.

Other people are invited in the panel (**Team**) and claim their account the same way. Without `OC_OIDC_AUTO_CREATE`, an unknown identity is refused with "ask an administrator to invite you".

Rules to know:

- **The admin group is authoritative.** When `OC_OIDC_ADMIN_GROUP` is set, members of the group are superadmins and nobody else is. It is checked at every sign-in, so removing someone from the group removes the rights at their next sign-in, and a superadmin created on the setup screen or in the panel who is not in the group loses the role the first time they sign in with SSO.
- **Linking an existing account.** An identity may claim an account by email only if that account has no password and has never signed in. To let SSO take over an account that already signs in with a password, set `OC_OIDC_LINK_EXISTING=true`; linking removes the password.

## Turning off local sign-in

Set `OC_AUTH_LOCAL=false` once SSO works. The server refuses to start if both local sign-in and OIDC are off. Keep a way back: if SSO breaks you can set `OC_AUTH_LOCAL=true` again and restart.

## Troubleshooting

The login page shows an error code. The server log has a line with `event=auth.oidc_failed` and a `reason`.

| Symptom | Likely cause and fix |
|---|---|
| The button gives `sso_unavailable` (log: `auth.oidc_error`) | Discovery failed. It runs when someone first uses the button, not at startup. Open `${OC_OIDC_ISSUER}.well-known/openid-configuration` from the OpenConsentry host. Check DNS, TLS and `HTTPS_PROXY`/`NO_PROXY` (outbound calls honor them). |
| `sso_failed` or `sso_unavailable` with an issuer error in the log | **Issuer mismatch.** `OC_OIDC_ISSUER` must equal the `issuer` in the discovery document exactly, including the trailing slash and the slug. |
| Authentik says the redirect URI is invalid | The Strict redirect URI must equal `OC_PUBLIC_URL` + `/auth/oidc/callback`. Check scheme, host and port. |
| `sso_failed` after the redirect back | Wrong client secret, or the provider has no signing key. Check the log's `err.message`. |
| `sso_expired` | The sign-in took too long, or the browser blocked the flow cookie. Try again. |
| `sso_email_unverified` | The ID token has no `email`, or `email_verified` is not true. OpenConsentry matches accounts by verified email only. In Authentik, make sure the user has an email address and the `email` scope mapping is assigned to the provider, then check what the ID token carries. |
| `sso_not_invited` | Unknown identity, and `OC_OIDC_AUTO_CREATE` is off. Invite the person or create the user first. |
| `sso_link_refused` | The account already has a password or has signed in before. Set `OC_OIDC_LINK_EXISTING=true` if you want SSO to take it over. |
| `sso_conflict` | That email is already linked to a different SSO identity. |
| `account_disabled` | An admin disabled the account. |
| Admin group has no effect, nobody becomes superadmin | **Groups missing.** The claim name must equal `OC_OIDC_GROUPS_CLAIM` (default `groups`). Decode the ID token or call the userinfo endpoint and look for it; check step 3 and `OC_OIDC_SCOPES`. Group names are compared exactly. |
| Everyone lost superadmin | `OC_OIDC_ADMIN_GROUP` is set but the claim is missing, so nobody is in the group. Fix the claim, or unset the variable. |
