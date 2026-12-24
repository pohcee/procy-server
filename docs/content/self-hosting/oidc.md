---
title: "Sign in with Google or Microsoft (OpenID Connect)"
weight: 80
slug: oidc
aliases:
- /advanced/oidc/
---
{{< toc >}}

Let users of a self-hosted server sign in with Google, Microsoft (work and school accounts of Microsoft Entra ID), or
another OpenID Connect provider instead of, or next to, a password. On [procy.sh](https://procy.sh) Google and Microsoft
sign-in are already on. With `[oidc]` enabled, the login page shows one button per provider, such as **Sign in with Google** and
**Sign in with Microsoft**, next to the password form. The server never sees a Google or Microsoft password: the
provider signs the user in, and the server verifies the ID token it gets back.

One server, and one organization, can have members of every provider at once: Alice signs in with Google, Bob with
Microsoft, and the same person may use both for the same login.

## How accounts are matched

Every provider works the same way: the email address of the provider's account is matched with an existing login of
this server, either because the provider vouches for the address or because a code mailed to it confirms it.

* **A sign-in never creates an account.** It signs in to an existing login whose username is the account's email
  address. Addresses compare in ASCII lower case only; an address with any other character (a look-alike letter such
  as the Kelvin sign for K) matches no login. Users still come from an administrator, an invitation or
  [self-service signup](/docs/self-hosting/multi-tenancy/#self-service-signup), where Google and Microsoft accounts
  sign up the same way. Adding a member never says which provider they will use.
* **The provider vouches for the address**, each in its own way:
  * **Google:** only addresses Google manages: Gmail and Google Workspace accounts. A consumer Google account
    registered with another address (which its holder may no longer control) is refused (`unmanaged_email`), and so is
    an unverified one (`email_unverified`). Google never gets a code.
  * **Microsoft:** only a **member** of the token's tenant (`acct` 0, and no `idp` naming another issuer) whose
    tenant verified the domain of the address (`xms_edov` true). With `tenant` set, also a member's address of a
    domain in that provider's `allowed_domains`. Never a guest's address (`acct` 1): for a guest, `xms_edov` only
    says how the guest signed in at home, and the inviting tenant's administrator can set any address on a guest.
    Personal Microsoft accounts (outlook.com, hotmail.com) are refused (`personal_account`).
  * **Another provider:** when its ID token says `email_verified`.
* **Otherwise a code confirms the address.** See [below](#when-the-provider-doesnt-vouch-for-the-address). A
  Microsoft account without an email address types its work address, which is then confirmed the same way.
* **The first sign-in pins the provider's account** to the login: Google's issuer and subject; Microsoft's tenant
  and the user's object id (never the email or UPN). Afterwards the login is found by the pin, even if the email
  changes, without a code, and a different account of the same provider that later claims the address is refused
  (`account_mismatch`), also the same person's account in another Microsoft tenant and also after a code. A login has
  at most one pin per provider, so one Google and one Microsoft account. The organization's sign-in policy is checked
  before anything is pinned, so a refused sign-in links nothing.
* **An address links a login only while it has no pin of another configured provider.** Someone who signs in with
  Google and then tries Microsoft gets `other_provider` ("Sign in with Google, then add your Microsoft account
  under Ways to sign in in your profile"), shown only once the address is vouched for or confirmed. They connect it from their profile
  ([below](#connect-another-provider)); the addresses need not match.
* **Pins of a provider no longer configured don't lock anyone out, and don't open the account either.** When a
  login's only pins are of providers removed from `[oidc]` (for example one generic provider replaced by another
  issuer), a sign-in through a configured provider links it by the address only after a **code mailed to the
  address**, whichever provider it is and whatever it vouches for; the new link is mailed to the account and audited.
  Without `[smtp]` such a sign-in is refused (`email_confirmation_unavailable`); the person signs in with their
  password, or an administrator removes the old pins (below). Briefly removing a provider therefore never lets
  another one take its accounts by email alone.
* **One exception keeps an unchanged configuration working:** pins written by the release before several providers
  (they have no issuer group), for example of an issuer replaced back then. The **legacy provider** (below) links
  such a login by the address without a code, as that release did, when it vouches for the address by that
  release's rules (a verified email; for Google, a Gmail or Workspace address), and only when **every** old pin of the
  login is of that kind. The link is audited and, when the server can send email, mailed to the account. Another
  provider, or a pin written by this release (even of a provider removed since), still needs the code.
* **Google's issuer is one with or without `https://`**: Google's ID tokens may name it `accounts.google.com`, and
  earlier releases pinned it as the token had it. Such pins are the same Google account.
* **Removing old pins on a server that can't send email:** an administrator opens the member on the **Users** page
  and removes its sign-in accounts, or calls `GET /api/v1/users/{user}/oidc-identities` to see them and
  `DELETE /api/v1/users/{user}/oidc-identity` (every pin; with `?provider=<id>` one configured provider's). Pins of a
  provider no longer configured go only with the call without `provider`. The next sign-in then links the login by
  its address, through a provider that vouches for it.
* An administrator removes a pin on the **Users** page (`DELETE /api/v1/users/{user}/oidc-identity?provider=<id>`;
  without `provider` every pin) when someone changes accounts; `GET /api/v1/users/{user}/oidc-identities` lists them,
  and members see their own at `GET /api/v1/me/oidc-identities`. Renaming a login removes the pins too. Every new
  pin is written to the audit log and mailed to the account (when the server can send email).
* **No second factor from the server.** The provider enforces its own (Google 2-Step Verification, Microsoft Entra
  MFA or Conditional Access), so a single sign-on asks for no TOTP or 2FA code. To require a second factor for every
  member, enforce it at the provider.
* A member of several organizations gets the same organization picker as after a password. The session is the same as
  after a password login (token, lifetime, permissions), and remembers the provider (`auth_provider` of
  `GET /api/v1/me`).

## When the provider doesn't vouch for the address

A Microsoft account whose tenant didn't verify the domain, a guest, an account whose token lacks `acct` or `xms_edov`,
or a generic provider without `email_verified`: instead of refusing, the server mails a code to the address and the
page asks for it. A Microsoft account that sends no address first asks for the person's work address (`POST
/api/v1/oidc/confirm/email`); a typed address is never trusted before its code comes back.

* **The mailbox is what proves the address.** Entering the code lets the provider account that asked sign in as the
  owner of the address, so the page (`POST /api/v1/oidc/confirm/info`, from the server's data, never from the URL) and
  the email both name that account (its sign-in name and display name as the provider sent them, and for Microsoft its
  tenant id) and say so plainly. The email also gives the time, client address and browser of the request. Someone
  who gets a code they didn't ask for ignores it: nothing changes without the code.
* The code has 6 digits, works for 10 minutes and 5 attempts, once, and only in the browser that started the sign-in
  (`POST /api/v1/oidc/confirm`, with the confirmation's cookie). It is stored as a hash. A valid code page opened in
  another browser is refused, but isn't counted as a guess for the IP ban; a made-up one is.
* At most 5 codes an hour per address and per provider account, and 20 per client address (an IPv6 address counts
  by its /64), also for a typed address. Each count and its new code are one step under a database lock, so parallel
  requests on any number of nodes never pass a limit.
* The page and the email are the same whether or not the address has a login; only after the right code does the
  sign-in say "There is no account for …".
* The email names the server and the provider account that asked (for Microsoft, its tenant id), and says never to
  pass the code on.
* With the right code the sign-in or signup goes on as if the provider had vouched: the identity is pinned, so later
  sign-ins need no code. In a signup, the code is a step of the same signup (the organization name stays).
* Every step is in the audit log (`confirmation_sent`, `confirmation_wrong_code`, `confirmation_confirmed`), and
  works across the nodes of a cluster.
* **The server must be able to send email:** `[smtp]`, or the signup mailer. Without one these sign-ins are refused
  with `email_confirmation_unavailable` (or `email_required` when Microsoft sent no address); members sign in with
  their password instead.

## Connect another provider

A member who signs in with one provider adds another on their **Profile**, under **Ways to sign in** (**Add a
Microsoft account**). Every account listed there opens the same user, and the row of the one this session used
says so. It works only
from a session signed in **on the website**: a session made by a password sign-in (with its second factor, when one
is required) or a provider sign-in on the website, or made from such a session by switching organization. Never a
`procy login` session (even one a website session approved), an API token, or a session from before this release.
The session must be from the last 15 minutes (`reauth_required` otherwise; sign in again), and only for that
session **and browser**:

1. `POST /api/v1/me/oidc-connect {provider}` sets a cookie binding the connection to this browser and returns the
   address the browser goes to (`GET /api/v1/oidc/login?connect=…`, good once for 2 minutes and only with the
   cookie: in any other browser it does nothing).
2. The provider signs the person in and sends the browser back to the web UI with a connection code.
3. The web UI shows the provider account from the server (`POST /api/v1/me/oidc-connect/pending {code}`) and the
   login it will open, and asks **Add this way to sign in?**; it never connects by itself. When the account's
   address isn't the login, the person first confirms that both addresses are theirs.
4. On the click, `POST /api/v1/me/oidc-connect/finish {code}` pins that account.

A connection started by another session, account or browser is refused (`connect_mismatch`), so a link someone else
sends can't attach their account to yours. The provider account's address need not be the login's. The account gets
an email about it, and the audit log an entry (`connected`). The access log (`access_log_file`) leaves out the
one-time values of these addresses (`connect`, the provider's `code` and `state`).

## Who may sign in how

On a standalone server (SQLite) every user may use both a password and single sign-on. On a server with
`[storage] backend = "postgres"`, each member signs in with a **password**, with **single sign-on** (any provider of
`[oidc]`), or **both** (the default). The setting never names a provider:

* **Platform operators** (members of `_system`) sign in with single sign-on only, and only through the providers with
  `operators = true` (set on every provider of the list; see [below](#configure-the-server)); another provider gets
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
5. Add the optional claims of the **ID** token (table below). Accept turning on the Microsoft Graph `email`
   permission when asked.
6. **API permissions** needs only the delegated Microsoft Graph permissions `openid`, `email` and `profile` (the
   default `User.Read` may stay).
7. Open **Certificates & secrets → Client secrets → New client secret**, and copy its **Value** (not the secret ID)
   into a file only the user `rportd` runs as can read, for example `/etc/rport/oidc-microsoft-secret` with mode
   `0640`, owner `root`, group `rport`. Secrets expire (at most after 24 months): note the date and replace the file
   before then.

**Optional claims.** As of December 2026:

| Claim | What it does here | How to add it | Without it |
| --- | --- | --- | --- |
| `email` | the address matched | **Token configuration → Add optional claim**, type **ID** | the person types their address and confirms it with a code |
| `acct` | tells members (0) from guests (1) | the same | every first sign-in needs a code |
| `xms_edov` | the domain is verified | in **Manifest** (see below) | every first sign-in needs a code unless `tenant` and `allowed_domains` vouch |
| `idp` | names a guest's home issuer | nothing: Microsoft sends it when it differs from the issuer | — |

The portal no longer lists `xms_edov`: open **Manifest**, and add `{"name": "xms_edov", "essential": false}` to
`optionalClaims.idToken`. The portal may warn that it isn't a valid optional claim; the claim is still sent.

The server doesn't use `upn`, `preferred_username`, `verified_primary_email` or `verified_secondary_email`. Never
turn on **`acceptMappedClaims`** in the manifest, and don't assign the app a claims-mapping policy: either lets a
tenant administrator rewrite claims such as `email` in the tokens this server trusts.

**Approval by each organization.** Many tenants don't let their users consent to apps of an unverified publisher, so
their first sign-in ends with `admin_consent_required`. The page then shows the tenant's administrator a link,
`https://<api domain>/api/v1/oidc/admin-consent?provider=microsoft`, that sends them to Microsoft to approve the app
for their whole organization, and back to the sign-in page (with `&signup=1`, back to the signup page, where the
person finishes their signup later with the organization name they entered). Verifying yourself as a publisher (**Branding &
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
  ## Platform operators may sign in through this provider: required, and true for at least one provider.
  operators = true

[[oidc.providers]]
  id = "microsoft"
  type = "microsoft"
  client_id = "00000000-0000-0000-0000-000000000000"
  client_secret_file = "/etc/rport/oidc-microsoft-secret"
  ## Default: work and school accounts of any tenant.
  #issuer = "https://login.microsoftonline.com/organizations/v2.0"
  ## One company only: its Directory (tenant) ID.
  #tenant = "11111111-2222-3333-4444-555555555555"
  ## Only these email domains. With tenant, a member's address of one of them counts as vouched for.
  #allowed_domains = ["example.com"]
  #button_label = "Sign in with Microsoft"
  operators = true

#[[oidc.providers]]
#  id = "okta"
#  type = "generic"
#  issuer = "https://example.okta.com"
#  client_id = "…"
#  client_secret_file = "/etc/rport/oidc-okta-secret"
#  button_label = "Sign in with Okta"
#  operators = false
```

* **`tenant`** (Microsoft only) admits one tenant: any other gets `wrong_tenant`, checked against both the `tid`
  claim and the issuer. Its members' addresses of a domain in `allowed_domains` then count as vouched for without
  `xms_edov`, because that company's own directory vouches for them. Other addresses, guests (accounts invited from
  elsewhere) and everyone when the `acct` claim is missing need `xms_edov` or a code.
* **`operators`** must be set on every `[[oidc.providers]]` entry, and be true for at least one, or the server
  doesn't start. The start-up log lists the providers operators may use. The older single-provider form allows
  operators, as before.
* **The legacy provider** is the one earlier releases, which had a single provider, used: their sessions, pending
  sign-ins and `procy login` approvals don't record a provider and count as its, and its sessions and sign-in codes
  keep the forms those releases accept. It is fixed, never the first of the list by position: the provider of the
  single-provider form, else the one with `legacy = true` (at most one), else the `google` type provider. Mark your
  former provider `legacy = true` when it isn't Google. Without a legacy provider, sessions naming none end, every
  session has the newer form, and logins only earlier releases pinned need an emailed code; the server logs a
  warning at start-up. Reordering the list changes nothing.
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
a `[[oidc.providers]]` with `id = "google"` (or `id = "oidc"`, `type = "generic"` and `legacy = true` for another
issuer), so existing pins and sessions keep their provider. Mixing both forms is an error.

The server reads the secret files at start-up and refuses to start when one is missing or empty. A provider's
discovery document and keys are fetched on its first sign-in, so the server starts even when a provider can't be
reached. `redirect_url` and the issuers must be `https` (plain `http` only for `localhost` and loopback addresses).

In a [cluster](/docs/self-hosting/postgres/#run-several-nodes), give every API process the same `[oidc]` settings. A
sign-in may start on one node and come back to another: pending sign-ins and codes are kept in the database. Removing
a provider from `[oidc]` stops its sessions from their next request on: they are refused while the provider isn't
configured. If you configure it again with the same ID before they expire, they work again. To end them for good, delete
the sessions of the people concerned (`DELETE /api/v1/users/{user_id}/sessions`).

### Upgrading and rolling back a cluster

To add a provider, first upgrade every node to a release that knows `[[oidc.providers]]`, then the web UI, and only
then change the configuration: an earlier node can't read the new form. While nodes of both releases run, the earlier
ones refuse what only the newer ones should take:

* a session of any provider but the legacy one is signed with HS384, and earlier nodes accept HS256 only: they answer
  401, and the web UI signs in again on whichever node it reaches;
* its sign-in code is looked up in a form earlier nodes don't find, so they can't turn it into a session of their one
  provider;
* a pending sign-in of another provider that comes back to an earlier node fails its checks (the wrong provider
  redeems the code).

* over https the sign-in cookie is now `__Host-procy_oidc` (set by this host only, path `/`), where earlier releases
  used `procy_oidc`. A sign-in started on an earlier node still finishes on a newer one, which accepts the old cookie
  for that only: a pending sign-in or a sign-in code that an earlier node wrote (it names no provider), never one a
  newer node wrote, a confirmation or a connection. One started on a newer node and finished on an earlier one fails
  with "started in another browser", and the person signs in again. The old cookie can be dropped in the release
  after this one, once every node runs this one.

Sessions of the legacy provider, password sessions and API tokens work on every node. **Upgrade notes:**

* Pins of a provider you remove no longer block other providers; such accounts link by email only after an emailed
  code, except pins earlier releases wrote, which the legacy provider still links by email as before (see
  [How accounts are matched](#how-accounts-are-matched)). Without `[smtp]`, remove old pins as described there.
* With the list form, keep a legacy provider (`legacy = true` on your former provider unless it is Google). The
  server logs a warning at start-up when there is none.
* A sign-in, a confirmation and a connection each have their own cookie (`procy_oidc`, `procy_oidc_confirm`,
  `procy_oidc_connect`, over https with `__Host-`), kept per browser, so a second tab doesn't break the first.

To roll back:

1. Put the single-provider configuration (or a list with the legacy provider only) back on every node and restart
   them: the sessions of the other providers end at their next request.
2. Install the earlier release. It refuses any session of another provider that is left (HS384); those people sign in
   again with the legacy provider or their password.
3. Pins, codes and connections stay in the database for the next upgrade; the earlier release ignores them.

## How a sign-in works

1. The button sends the browser to `GET /api/v1/oidc/login?provider=<id>` (without `provider`, as earlier web UIs
   send it: the first provider of the list). The server stores a pending sign-in (provider, random state, nonce and
   PKCE verifier; valid for 10 minutes, used once), binds it to this browser with a cookie (over https
   `__Host-procy_oidc`, which no other host, not even a sibling subdomain, can set or shadow; a request with two such
   cookies is refused), and redirects to the provider. The browser keeps one such value for all its sign-ins (a
   confirmation and a connection have their own cookie), so a sign-in in a second tab doesn't break the first.
2. The provider sends the browser back to `GET /api/v1/oidc/callback`. The server checks the cookie, redeems the code
   with the PKCE verifier of the provider the sign-in started with (never one the request names), and verifies the ID
   token: signature, issuer (for Microsoft, the issuer of the token's own tenant), audience (the client ID), expiry
   and nonce. The email must be verified as described above, and `allowed_domains` applies.
3. When the provider doesn't vouch for the address, the server mails a code and the page asks for it (above).
   Otherwise, and after the right code, the server checks the sign-in policy, pins the account, and redirects to the
   UI's page `/auth/oidc` with a one-time sign-in code in the URL fragment (valid for 5 minutes), or with an
   error. The page trades the code for a session at `POST /api/v1/oidc/token`. Only the browser
   that started the sign-in can do that (the cookie goes with it), so nobody can sign someone else in to their own
   account with a link.

**Keep other web pages off this host name.** Cookies don't keep ports apart: a page served on the server's own host
name at another port, such as a device's web page through a tunnel, receives the binding cookies and can set its own.
With one it could sign a visitor in to the page owner's own account (login CSRF); it can't take over a sign-in or a
connection, which also need the one-time values that only the server's own pages see. Give tunnels another host name
(`[server] tunnel_host`).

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

Operators can also add and remove operators on the **Operators** page of the website, with a Google or a Microsoft
account alike. However it is done, the other operators (and one removed) are emailed about it, naming who did it and
how to undo it; a change from the command line is emailed to every operator. Renaming an operator's login is emailed
too, to both addresses: the rename unlinks their Google or Microsoft account, and whoever has the new address links
theirs at the first sign-in. See [the operators are told of new
operators](/docs/self-hosting/multi-tenancy/#the-operators-are-told-of-new-operators).

See [organizations](/docs/self-hosting/multi-tenancy/) for everything else operators do.
