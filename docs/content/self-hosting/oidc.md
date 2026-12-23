---
title: "Sign in with Google or Microsoft (OpenID Connect)"
weight: 80
slug: oidc
aliases:
- /advanced/oidc/
---
{{< toc >}}

Let users of a self-hosted server sign in with Google, Microsoft (work and school accounts of Microsoft Entra ID), or
another OpenID Connect provider instead of, or next to, a password. On [procy.sh](https://procy.sh) Google sign-in is
already on. With `[oidc]` enabled, the login page shows one button per provider, such as **Sign in with Google** and
**Sign in with Microsoft**, next to the password form. The server never sees a Google or Microsoft password: the
provider signs the user in, and the server verifies the ID token it gets back.

One server, and one organization, can have members of every provider at once: Alice signs in with Google, Bob with
Microsoft, and the same person may use both for the same login.

## How accounts are matched

Every provider works the same way: the email address the provider vouches for is matched with an existing login of
this server.

* **A sign-in never creates an account.** It signs in to an existing login whose username is the account's email
  address (case is ignored). Users still come from an administrator, an invitation or
  [self-service signup](/docs/self-hosting/multi-tenancy/#self-service-signup). Adding a member never says which
  provider they will use.
* **The provider must vouch for the address**, and each does that differently:
  * **Google:** only addresses Google manages can be linked: Gmail and Google Workspace accounts. A consumer Google
    account registered with another address (which its holder may no longer control) is refused (`unmanaged_email`).
  * **Microsoft:** only when the user's tenant has verified the domain of the address (the `xms_edov` claim, see
    [below](#create-the-microsoft-app)). Otherwise the sign-in is refused (`unverified_domain`): any tenant
    administrator can put any address on an account, so an unverified one proves nothing. Personal Microsoft accounts
    (outlook.com, hotmail.com) are refused (`personal_account`).
  * **Another provider:** when its ID token says `email_verified`.

  Whoever is refused signs in with the password.
* **The first sign-in pins the provider's account** to the login: Google's issuer and subject; Microsoft's tenant
  and the user's object id (never the email or UPN). Afterwards the login is found by the pin, even if the email
  changes, and a different account of the same provider that later claims the address is refused
  (`account_mismatch`), also the same person's account in another Microsoft tenant. A login has at most one pin per
  provider, so one Google and one Microsoft account. An administrator removes a pin on the **Users** page
  (`DELETE /api/v1/users/{user}/oidc-identity?provider=<id>`; without `provider` every pin) when someone changes
  accounts; `GET /api/v1/users/{user}/oidc-identities` lists them, and members see their own at
  `GET /api/v1/me/oidc-identities`. Renaming a login removes the pins too.
* **No second factor from the server.** The provider enforces its own (Google 2-Step Verification, Microsoft Entra
  MFA or Conditional Access), so a single sign-on asks for no TOTP or 2FA code. To require a second factor for every
  member, enforce it at the provider.
* A member of several organizations gets the same organization picker as after a password. The session is the same as
  after a password login (token, lifetime, permissions), and remembers the provider (`auth_provider` of
  `GET /api/v1/me`).

## Who may sign in how

On a standalone server (SQLite) every user may use both a password and single sign-on. On a server with
`[storage] backend = "postgres"`, each member signs in with a **password**, with **single sign-on** (any provider of
`[oidc]`), or **both** (the default). The setting never names a provider:

* **Platform operators** (members of `_system`) sign in with single sign-on only, and only through the providers with
  `operators = true` (by default the first provider; see [below](#configure-the-server)); another provider gets
  `operator_provider`. A password login is refused even when the account has a password, and
  `rportd org add-admin _system <email>` creates operators without one.
* **An organization can require single sign-on.** Its administrators turn it on with the **Require … sign-in**
  switch on the **Organization** page (API: `PUT /api/v1/organization/sign-in`; operators:
  `PUT /api/v1/operator/organizations/{id}/sign-in`). Password logins then get 403 `oidc_required`, password sessions
  end at their next request (on other nodes within 15 seconds), and new members are created without a password.
  Members keep signing in with whichever provider they use. An administrator can turn it on only while signed in with
  single sign-on (any provider), so they can't lock themselves out.
* **Per member.** An administrator sets a member's method on the **Users** page (API: `sign_in` in
  `POST /api/v1/users` and `PUT /api/v1/users/{user}`). Members change their own on their profile
  (`PUT /api/v1/me/sign-in`); "single sign-on only" needs one single sign-on first. The stored values stay `both`,
  `password`, `oidc` and `service`.
* **API tokens** are not passwords: they keep working.
* **`procy login`** (the CLI) is approved in the web UI and signs in as the approving session did, provider included.
* **Service accounts** are for automation (CI, scripts) in organizations that require single sign-on: they never sign
  in, so they need no provider account and no email login. See
  [service accounts](/docs/api-and-cli/api-authentication/#service-accounts).

The policy applies only while `[oidc]` is enabled, so a provider outage or a configuration mistake can be fixed by
turning `[oidc]` off. Accounts created without a password still can't sign in with one: an empty password never
matches.

## Create the Google OAuth client

1. In the [Google Cloud console](https://console.cloud.google.com/), pick a project, open **APIs & Services → OAuth
   consent screen**, and configure it: user type **External** (or **Internal** to allow only your Workspace), the app
   name, a support email, and the scopes `openid`, `email` and `profile` only.
2. Open **APIs & Services → Credentials → Create credentials → OAuth client ID**, application type **Web
   application**.
3. Under **Authorized redirect URIs** add the server's callback, exactly: `https://<api domain>/api/v1/oidc/callback`.
   Google allows no wildcards: every domain the API is reached under needs its own entry.
4. Save, and copy the client ID and secret. Store the secret in a file only the user `rportd` runs as can read, for
   example `/etc/rport/oidc-client-secret` with mode `0640`, owner `root`, group `rport`.

## Create the Microsoft app

Microsoft sign-in accepts work and school accounts of any Microsoft Entra ID tenant (Microsoft 365 organizations), or
of one tenant only. You need an account that may register apps in a tenant of your own; any tenant works, including
a free one.

1. Open the [Microsoft Entra admin center](https://entra.microsoft.com/), then **Entra ID → App registrations → New
   registration**.
2. Name it (users see the name when they consent). Under **Supported account types** choose **Accounts in any
   organizational directory (Any Microsoft Entra ID tenant - Multitenant)**. For a server of one company only, choose
   **Accounts in this organizational directory only (Single tenant)** and set `tenant` (below).
3. Under **Redirect URI** pick the platform **Web** and enter the server's callback, exactly:
   `https://<api domain>/api/v1/oidc/callback`. Register.
4. From **Overview**, copy the **Application (client) ID**, and for a single tenant the **Directory (tenant) ID**.
5. Open **Token configuration → Add optional claim**, token type **ID**, and tick `email`, `xms_edov` and `acct`.
   Accept turning on the Microsoft Graph `email` permission when asked. Without `xms_edov` nobody can be matched by
   email (`unverified_domain`); `acct` tells members from guests (see `tenant`).
6. **API permissions** needs only the delegated Microsoft Graph permissions `openid`, `email` and `profile` (the
   default `User.Read` may stay).
7. Open **Certificates & secrets → Client secrets → New client secret**, and copy its **Value** (not the secret ID)
   into a file only the user `rportd` runs as can read, for example `/etc/rport/oidc-microsoft-secret` with mode
   `0640`, owner `root`, group `rport`. Secrets expire (at most after 24 months): note the date and replace the file
   before then.

**Approval by each organization.** Many tenants don't let their users consent to apps of an unverified publisher, so
their first sign-in ends with `admin_consent_required`. The page then shows the tenant's administrator a link,
`https://<api domain>/api/v1/oidc/admin-consent?provider=microsoft`, that sends them to Microsoft to approve the app
for their whole organization, and back to the sign-in page. Verifying yourself as a publisher (**Branding &
properties → Publisher verification**, which needs a Microsoft AI Cloud Partner Program ID) makes approval rarer, but
is optional.

A national cloud uses its own authority as `issuer`, for example `https://login.microsoftonline.us/organizations/v2.0`.

## Configure the server

List one `[[oidc.providers]]` table per provider. The order is the order of the buttons.

```toml
[oidc]
  enabled = true
  ## The redirect URI registered with every provider.
  redirect_url = "https://procy.example.com/api/v1/oidc/callback"
  ## The web UI a sign-in returns to (its page /auth/oidc). Default: the scheme and host of redirect_url.
  #ui_url = "https://procy.example.com"

[[oidc.providers]]
  ## A short id: lowercase letters, digits and "-". It is stored with every pin and session: don't change it.
  id = "google"
  ## google, microsoft or generic
  type = "google"
  client_id = "1234-abc.apps.googleusercontent.com"
  ## The client secret is read from this file only, never from the config itself.
  client_secret_file = "/etc/rport/oidc-client-secret"
  ## Only these Google Workspace domains (hd claim).
  #allowed_domains = ["example.com"]
  ## Platform operators may sign in through this provider. Default: true for the first provider only.
  #operators = true

[[oidc.providers]]
  id = "microsoft"
  type = "microsoft"
  client_id = "00000000-0000-0000-0000-000000000000"
  client_secret_file = "/etc/rport/oidc-microsoft-secret"
  ## Default: work and school accounts of any tenant.
  #issuer = "https://login.microsoftonline.com/organizations/v2.0"
  ## One company only: its Directory (tenant) ID.
  #tenant = "11111111-2222-3333-4444-555555555555"
  ## Only these email domains (which the tenant must have verified).
  #allowed_domains = ["example.com"]
  #button_label = "Sign in with Microsoft"
  #operators = false

#[[oidc.providers]]
#  id = "okta"
#  type = "generic"
#  issuer = "https://example.okta.com"
#  client_id = "…"
#  client_secret_file = "/etc/rport/oidc-okta-secret"
#  button_label = "Sign in with Okta"
```

* **`tenant`** (Microsoft only) admits one tenant: any other gets `wrong_tenant`, checked against both the `tid`
  claim and the issuer. Its members' emails then match without `xms_edov`, because that company's own directory
  vouches for them. **Guests** (accounts invited from elsewhere) still need `xms_edov`, and so does everyone when the
  `acct` claim is missing (step 5), since members and guests can't be told apart without it. Without `tenant`,
  `xms_edov` is always required.
* **`operators`** decides which providers platform operators may use. Without it only the first provider allows
  them, so **reordering the providers changes it**. Sessions of an earlier release, which don't record their
  provider, count as the first provider too.
* There may be one `microsoft` provider; a generic provider can't use Google's issuer.

The older single-provider form still works and is the same as one provider (id `google` when `issuer` is Google's or
unset, else id `oidc` of type generic):

```toml
[oidc]
  enabled = true
  #issuer = "https://accounts.google.com"
  client_id = "1234-abc.apps.googleusercontent.com"
  client_secret_file = "/etc/rport/oidc-client-secret"
  redirect_url = "https://procy.example.com/api/v1/oidc/callback"
  #allowed_domains = ["example.com"]
  #button_label = "Sign in with Google"
```

To add Microsoft to it, move `issuer`, `client_id`, `client_secret_file`, `allowed_domains` and `button_label` into
a first `[[oidc.providers]]` with `id = "google"` (or `id = "oidc"`, `type = "generic"` for another issuer), so
existing pins and sessions keep their provider. Mixing both forms is an error.

The server reads the secret files at start-up and refuses to start when one is missing or empty. A provider's
discovery document and keys are fetched on its first sign-in, so the server starts even when a provider can't be
reached. `redirect_url` and the issuers must be `https` (plain `http` only for `localhost` and loopback addresses).

In a [cluster](/docs/self-hosting/postgres/#run-several-nodes), give every API process the same `[oidc]` settings. A
sign-in may start on one node and come back to another: pending sign-ins are kept in the database. To add a provider
to a cluster, first upgrade every node to a release that knows `[[oidc.providers]]`, then the web UI, and only then
change the configuration: an earlier node can't read the new form.

## How a sign-in works

1. The button sends the browser to `GET /api/v1/oidc/login?provider=<id>` (without `provider`: the first one). The
   server stores a pending sign-in (provider, random state, nonce and PKCE verifier; valid for 10 minutes, used once),
   sets a cookie that binds it to this browser, and redirects to the provider.
2. The provider sends the browser back to `GET /api/v1/oidc/callback`. The server checks the cookie, redeems the code
   with the PKCE verifier of the provider the sign-in started with (never one the request names), and verifies the ID
   token: signature, issuer (for Microsoft, the issuer of the token's own tenant), audience (the client ID), expiry
   and nonce. The email must be verified as described above, and `allowed_domains` applies.
3. The server redirects to the UI's page `/auth/oidc` with a one-time sign-in code in the URL fragment (valid for 5
   minutes), or with an error. The page trades the code for a session at `POST /api/v1/oidc/token`. Only the browser
   that started the sign-in can do that (the cookie goes with it), so nobody can sign someone else in to their own
   account with a link.

Failed single sign-ons don't count toward the password-guessing bans; only made-up sign-in codes at
`POST /api/v1/oidc/token` count against the IP address. Every sign-in, failed or successful, is written to the audit
log (application `auth.oidc`, with the provider's id); failures that belong to no organization go to the platform
operators' audit log.

## Managing operators

```shell
# add a platform operator: no password; they sign in through an operators provider as ops@example.com
rportd org add-admin _system ops@example.com -c /etc/rport/rportd.conf
# remove one (sessions and API tokens end; the last one stays unless --force)
rportd org remove-admin _system ops@example.com -c /etc/rport/rportd.conf
```

See [organizations](/docs/self-hosting/multi-tenancy/) for everything else operators do.
