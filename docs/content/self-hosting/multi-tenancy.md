---
title: "Organizations"
weight: 70
slug: multi-tenancy
aliases:
- /get-started/multi-tenancy/
- /docs/no11-multi-tenancy.html
---
{{< toc >}}

Serve several separate customers or teams (organizations) from one self-hosted Procy installation. On
[procy.sh](https://procy.sh) every account already belongs to an organization, and
[organizations and members](/docs/hosted/organizations/) explains how to manage yours; this page is for running
such a server yourself.

There are two ways:

* **Organizations on Postgres.** One server (or [cluster](/docs/self-hosting/postgres/#run-several-nodes)) on
  Postgres serves many organizations behind one URL for the UI and one for devices. Platform operators create and
  suspend organizations; each organization's administrators manage their own users and devices. This is what
  procy.sh runs.
* **Separate instances.** Several isolated `rportd` processes on one host, each with its own config, data directory
  and ports. Simple, and works on SQLite, but nothing is shared: every instance has its own URL, users and fingerprint.

## Separate instances

Store this systemd template as `/etc/systemd/system/rportd@.service` (the `@` matters):

```text
[Unit]
Description=Procy server instance %i
ConditionFileIsExecutable=/usr/local/bin/rportd

[Service]
ExecStart=/usr/local/bin/rportd -c /etc/rport/instances/rportd.%i.conf
LimitNOFILE=1048576
User=rport
Restart=always
RestartSec=120

[Install]
WantedBy=multi-user.target
```

Put one config file per instance in `/etc/rport/instances/`, each with its own `data_dir`, log file, client listener
and API ports. Start an instance with `systemctl enable --now rportd@<name>`.

## Organizations on Postgres

Set up [Postgres storage](/docs/self-hosting/postgres/) first. On SQLite none of this exists.

Every organization is a tenant: its users, devices, jobs, vault and audit log are kept apart by the server and by
row-level security in Postgres. All organizations' devices connect to the same client listener. Client auth ids are
unique across the server, so the id a device logs in with tells the server its organization; creating a credential
whose id another organization uses fails (HTTP 409).

### Platform operators

Platform operators manage the organizations. They are the administrators of the reserved organization `_system`,
which `rportd migrate` creates. In `_system` they see only their own account, the operators, the `_system` audit log
and the operator console; they can't see devices or data of other organizations unless they join one, which its
administrators are told about (see [Operators joining an organization](#operators-joining-an-organization)). No device
can belong to `_system`.

Operators sign in with single sign-on only, so turn on [Sign in with Google or Microsoft](/docs/self-hosting/oidc/)
first. Then add the first operator by the email address of their account at a provider that allows operators
(`operators = true`). An operator who signs in through a provider with `operators = false` is refused with
`operator_provider`: set `operators = true` on that provider and restart the server.

```shell
rportd org add-admin _system ops@example.com -c /etc/rport/rportd.conf
```

With `[oidc]` on, the operator gets no password at all. They open the UI, choose that provider's button (such as
**Sign in with Google** or **Sign in with Microsoft**), and find the
**Operator console**: an overview, the organizations with their members, devices, usage and activity, pending signups
and invitations, deletions, platform usage and billing, the servers of a cluster, and the operators' audit log.

**Servers** lists the nodes of a [cluster](/docs/self-hosting/postgres/#run-several-nodes) that hold device
connections: each node's status from its heartbeat (*live* up to a minute, *stale* up to a day, *gone* after that,
still listed at the bottom), version, role, devices online and their organizations, connects and disconnects of the
last 24 hours, and its traffic today and over the period. A node's page adds a daily chart, the organizations on it,
its devices and its recent connections. Traffic is counted per node with [usage
metering](/docs/self-hosting/payment-provider/) on, from the release that added this view; older traffic isn't
attributed to a node. A node on an older release shows no version or role until it is upgraded.

Traffic out, here and in the overview's **Out**, is tunnel bytes to the users plus API bytes, without the bytes that
ended at the server and went on as API bytes (terminals, desktops and drives on the website, `procy connect`): those
count once. Servers of 0.37 and before don't meter that part, so days before the upgrade, and the traffic of 0.37
nodes in a mixed cluster, still count it twice; the figures already shown for those days don't change.

**Platform usage** lists every organization's usage for a month: transfer, website and API traffic, recordings
stored, and an estimated cost at the rates of `[metering]`, with your fixed monthly costs apart. The page can try
other rates and export the figures as CSV. See [cost estimates for
operators](/docs/self-hosting/payment-provider/#cost-estimates-for-operators): they are for the operators only.

### Manage organizations

From the CLI (`--dsn` is the schema owner or the application role; default `[storage] dsn`):

```shell
rportd org add acme "Acme Corp" --device-limit 50 -c /etc/rport/rportd.conf
rportd org add-admin acme alice@example.com -c /etc/rport/rportd.conf
rportd org list -c /etc/rport/rportd.conf                     # --json for JSON
rportd org set-limit acme 100 -c /etc/rport/rportd.conf       # or "unlimited"
rportd org suspend acme -c /etc/rport/rportd.conf
rportd org activate acme -c /etc/rport/rportd.conf
rportd org remove-admin acme alice@example.com -c /etc/rport/rportd.conf
```

* `add-admin` adds a login to the organization's Administrators group. A new login gets a generated password,
  printed once, that must be changed at the first login, unless it has to use single sign-on (operators, and
  organizations that require single sign-on): then it gets none. A login that already has an account is invited, and becomes
  an administrator when it accepts.
* `add-admin --reason "…"` gives a reason (one line, at most 500 characters) that the organization's administrators
  see in the email about it (see [Operators joining an organization](#operators-joining-an-organization)).
* `remove-admin` removes the membership, with its sessions and API tokens there, and the account too when it was its
  last organization. The last administrator stays unless you add `--force`. The removed administrator and the
  remaining ones are emailed about it (see [Operators joining an organization](#operators-joining-an-organization)).
* With the organization `_system`, `add-admin` and `remove-admin` add and remove operators: every operator is
  emailed about it (see [The operators are told of new operators](#the-operators-are-told-of-new-operators)).
* `suspend` applies on the next request: the organization's users can't sign in, their sessions and API tokens stop
  working, and its devices are refused when they connect (connected ones stay until they reconnect). `activate` undoes
  it.

The same actions are in the operator console and the operator API under `/api/v1/operator` (tag *Operator* in the
[API reference](/docs/api/)). Only operators may use it: other organizations get 404, other `_system` users 403.
Every change, from the API or the CLI, is written to the `_system` audit log.

The console's views are **metadata only**: counts, usage, names, device versions and operating systems, audit log
applications, actions, users and addresses. Never device contents, command output, files, vault values, device
addresses or tags, or audit request and response bodies.

### Operators joining an organization

An operator who needs to see more than metadata makes themselves (or another operator) a member of the organization,
usually an administrator: in the console, with `POST /api/v1/operator/organizations/{id}/admins`, or with
`rportd org add-admin`. An operator who adds themselves joins at once; any other existing account is invited and joins
when it accepts. As an administrator they then see everything in the organization.

The organization's administrators learn of every way an operator gains access to the organization's data or devices:

* **When:**
  * an operator joins (at once, or by accepting an invitation, also one an administrator of the organization sent),
    an operator who is a member gets more groups, or a member of the organization becomes an operator (joins
    `_system`). Every member of `_system` counts as an operator here;
  * the operator API or `rportd org add-admin` adds **any** login, operator or not (a new account, or an existing one),
    or invites one: when the invitation is made, and again when it is accepted. Making a new organization and its
    first administrator tells nobody (there is nobody before them), but any later addition is told to the
    administrators there were;
  * an operator moves a device out of the organization (`POST /api/v1/operator/organizations/{id}/clients/{client_id}/move`,
    with an optional `reason`): the email names the device and the organization it went to. The organization it went
    to is emailed too, naming the device but not where it came from ("another organization");
  * an operator downloads the organization's export (`GET /api/v1/operator/organizations/{id}/export`, with an
    optional `?reason=`): the notice is written before the export is handed out, and without it there is no export
    (nor an audit entry of one). Account passwords and stored credentials are left out of an export, but scripts and
    settings may contain secrets someone typed into them;
  * `rportd org remove-admin` removes a member: the removed member and the remaining administrators are emailed
    (see [Administrators an operator pushed out](#administrators-an-operator-pushed-out));
  * an operator who is a member changes members on the website or with the organization's API (a session switched
    into it, or one of its API tokens): adding, inviting, changing groups and removing members count like the operator
    API's. Taking **Administrators** from someone emails them too. An operator leaving the organization tells nobody
    (they give up access), and the operator who makes a change isn't emailed about it. An operator who is also an
    ordinary administrator of their own organization can do all of this as before: it is told, not refused. While the
    server can't check whether the signed-in user is an operator (the database doesn't answer), it refuses these
    member changes (`POST /users`, `PUT` and `DELETE /users/{id}`, `POST /organization/members`, `PUT` and
    `DELETE /user-groups/{name}`, and the sign-in changes below) rather than make them untold;
  * an operator who is a member changes how **another** member signs in: renames their login (`PUT /users/{id}`), sets
    a new password, a second factor or where its codes go (`PUT /users/{id}`), changes their sign-in method, removes
    their second factor (`DELETE /users/{id}/totp-secret`), unlinks their Google, Microsoft or other sign-in
    (`DELETE /users/{id}/oidc-identity`), makes, extends or revokes a service account's API token
    (`/users/{id}/tokens`), or deletes their SSH key (`DELETE /users/{id}/ssh-keys/{key_id}`). The member is
    emailed with the administrators; a renamed member at the old and the new address. The email and the audit entry
    say what changed (`login`, `password`, `second_factor`, `second_factor_address`, `sign_in_method`, `identity`,
    `token`, `ssh_key`), never the password, token, key or code itself. After several renames the email goes to the
    first address, not the ones in between (those may be the operator's, or a mistyped stranger's). Changes to the
    operator's own account tell nobody. Marking a password as expired and ending someone's sessions
    (`DELETE /users/{id}/sessions`) aren't told: they give nobody a way in.
* **Email:** to every administrator the organization had before the change, apart from the login itself (for a
  removal or a sign-in change: and the member), whose login is an email address: who, when, with which groups (or which device to where),
  who added them, the reason if one was given, what that lets them see, and links to the member list and audit log. The links use `[signup] public_url`, or
  else `[api] base_url`; without either the email names the pages instead. It is sent through `[smtp]` and shows in the
  organization's notification log. The notices of one change (deleting a group of many members, say) go out as one
  email to each recipient, listing them all.
* **Audit log:** an entry `organization.operator_access` (`join`, `add`, `invite`, `update`, `operator`, `export`,
  `remove` or `sign_in`) in the organization's own audit log, by whoever made the change (the operator, or the login that accepted an invitation),
  with the groups, reason, who invited them and whom the email is for. It is written before the email goes out and
  doesn't say whether it arrived; the notification log does. A move has its own entries (`client.move`) in both
  organizations.
* **Member list:** `GET /api/v1/users` marks a member who is an operator with `"operator": true` and a member the
  operator API added with `"added_by_operator": true`; the UI shows **Platform operator** or **Added by an
  operator**. `"operator_notice": true` says a notice about the member went to other administrators with an email
  address; the UI says administrators are emailed only then (not for a new organization's first administrator, nor
  for members from before the server had these notices). Only the organization's own members are marked; no list of
  operators is shown. If the marks can't be read, the list comes without them.

The notice is written by the database in the same transaction as the change, so every way in (API, console, CLI,
invitations, group changes, moves, removals) makes one (an export writes it before it is handed out), and an operator
who leaves again doesn't take it back. Whether the operator API made a change is known only from its transaction,
never from what a login or an invitation reads (invitations from before the upgrade whose inviter reads
`operator:…` count as the operator API's). Each API node sends due notices every few seconds; a notice made while no
node runs, or lost by a restart, is sent when one runs.
The email goes out **at least once**: a node that stops between handing it to `[smtp]` and recording that may make it
go out again. A failure the mail server certainly refused (no connection, a temporary refusal) is tried again, up to 6
sends over about 9 hours, counting sends that got lost; any other failure is logged as failed at once, since sending
again could deliver it twice. When the audit log entry can't be written or the notification log can't be read, that
counts as a try too, with an error in the server log, so every notice comes to an end. The change never waits for the
email, and nothing turns the email off.

Without a usable `[smtp]` nobody is emailed: the server logs it at startup and for each notice, and the operator's
answer says so (`access_notice.email` = `no_mail`). An organization without another administrator with an email login
gets the audit log entry only (`no_recipients`). Standalone servers have no operators and none of this.

#### Administrators an operator pushed out

An operator could remove, demote or rename the administrators before doing something else, so that nobody who
would object hears of it. So the administrators an operator removed, took **Administrators** from, or renamed in the
last 30 days (a renamed one at the address they had before the first rename; one demoted and then renamed counts too)
keep getting the organization's notices while no **independent administrator** is left. An independent administrator
is a current administrator with an email login who is no operator, whom no operator ever added or renamed,
and who was already an administrator when the first of those administrators was pushed out.

While an independent administrator is left, the ones pushed out don't hear of what follows: an organization may ask an
operator to remove a former employee, who shouldn't keep getting its emails. The email about their own removal,
demotion or rename still goes to them.

What someone does while signed in as another account that an operator added (an administrator account the operator
holds, say) isn't treated as the operator's change: only the operator's own account is. Adding that account is told,
and the member list marks it **Added by an operator**.

**During an upgrade.** Until every node runs this release, operators shouldn't move devices, download exports or add
or remove administrators: a node on an older release that takes such a request writes no notice of a move or an
export and doesn't mark the change as the operator API's, so it isn't told. Joins of operators are told whichever node
takes them (the database writes those notices).

**Notices held up for long.** Nodes on a release without this feature don't send notices (the database still writes
them). After a downgrade and an upgrade again, or nodes that were all down for long, notices older than 7 days when a
node first handles them each get their audit log entry, but go out as one summary email per organization instead of
one each, to whoever is an administrator then (and the members those notices say were removed).

**What this doesn't cover.** A change of what an existing group may do (`PUT /user-groups/{name}`: its permissions and
tunnel or command restrictions) isn't told, also when an operator widens it; it is in the audit log as
`auth.user.group` `update`. Organization-wide sign-in settings (`PUT /organization/sign-in`), device credentials
(`/clients-auth`) and withdrawn invitations aren't told either. A sign-in change made in several transactions (such
as removing SSH keys without a passphrase before unlinking an identity) can come as more than one email.

Whoever runs the servers or the database can get around it: they can change the database directly, run `rportd`
commands that write to it (`rportd user`, `rportd tenant`), or change the code. The notices tell an organization what
happens through the product, not what someone with that access does.

### The operators are told of new operators

Every platform operator is emailed when an operator is added, invited, renamed or removed, whichever way it happens:
**Add operator** and **Remove operator** in the console, the operator API (`POST /api/v1/operator/organizations/_system/admins`,
`DELETE /api/v1/operator/organizations/_system/admins/{username}`), the user API inside `_system`, accepting an
invitation, and the command line (`rportd org add-admin` / `remove-admin _system`, `rportd user --tenant _system`).
Giving a member of `_system` the **Administrators** group, or taking it, counts too: only administrators of `_system`
are operators. Nothing turns it off.

* **Who is emailed:** every operator except the one who made the change; the operator removed as well. A change from
  the command line is emailed to every operator, since it is nobody's own. The first operator tells nobody.
* **A rename** (the user API inside `_system`, `PUT /users/{id}` with a new `username`) is emailed to the other
  operators and to both addresses, the old and the new one. The account keeps its operator powers under the new
  login, but not its link to a Google or Microsoft account: whoever has the new address links theirs the first time
  they sign in, and the old owner's account no longer signs in. A password of the account stays with it. Renamed and
  renamed back in one request: nothing is emailed.
* **A signup that takes over an operator's account.** An account that nobody has proven to own (an operator or the
  command line made it, and its owner never signed in with Google or Microsoft or confirmed the address) can be
  taken over by whoever signs up with its address. An operator's membership then becomes an invitation they can
  accept, and the operators are emailed that it did. The last operator's account is never taken over: the signup is
  told that the address has an account.
* **Not through an import:** `rportd postgres import --tenant _system` is refused; add operators with
  `rportd org add-admin _system`.
* **What it says:** whom, who did it (the operator, or "the server's command line" with the system user that ran it),
  when, the reason if one was given, what an operator can do (a rename: the old login too), and how to undo it, with
  a link to the **Operators**
  page (`[signup] public_url`, else `[api] base_url`). An invitation is emailed once when it is made and once when it is
  accepted; resending or revoking one isn't.
* **Audit log:** an entry `organization.operator_access` (`add`, `invite`, `sign_in` for a rename, or `remove`) in
  the `_system` audit log, with whom the email is for, besides the operator API's own entry.

It works like the notices to an organization's administrators: the database writes the notice in the change's
transaction, the API nodes send it at least once through `[smtp]` (shown in the `_system` notification log), and
without a usable `[smtp]` nobody is emailed (the server logs it, and the console's dialogs don't say that operators
are emailed). Servers that email the operators report the capability `operator_change_emails`.

**During an upgrade.** Nodes of 0.37 beside this release don't send these emails; the nodes of this release do, also
for changes a 0.37 node made. A change in the user API of `_system` on a 0.37 node doesn't say which operator made it:
the email says so, and goes to every other operator. With only 0.37 nodes running, the notices wait (and after 7 days
go out as one summary).

### Device limits

An organization's device limit is the most devices it may have (unlimited when not set). It counts the devices that
are connected or were connected within `keep_disconnected_clients`, across all nodes. The device list shows these,
and also the entry and exit devices of tunnels between devices that have been offline longer, which aren't counted.
A device the organization already has always reconnects; a new one is refused once the limit is reached. A tunnel's
device that was offline longer than `keep_disconnected_clients` counts as a new one when it connects again: at the
limit it is refused, a standby exit device too. The device
logs `connection refused: the organization's limit of 10 clients is reached` and retries after its
`max_retry_interval`, but not sooner than a minute. With [billing plans](/docs/self-hosting/payment-provider/) the
limit follows the organization's plan.

### Public ports

Each organization's administrators choose whether it has [public ports](/docs/hosted/organizations/#public-ports):
Off, With an IP list, or Open to everyone. Operators see each organization's choice in the console, but can't change
it. `[public_ports] max` in `rportd.conf` caps what organizations may choose, and `new_organizations` is what an
organization made by `rportd org add`, signup or the console starts with (`open` unless you change it). Upgrading
changes nothing: organizations that existed before keep Open to everyone. A lowered `max` closes, at the next start,
the tunnels it no longer allows. See [public ports](/docs/self-hosting/fine-tuning-the-server/#public-ports).

### Operator-enabled features

Some features cost you, the operators, per organization: you store their data in your own bucket. So you turn them on
for each organization, and organizations can ask for them. Server 0.45.0 and later. There are two:

| Feature | What it is | In the API and `procy operator` |
| --- | --- | --- |
| **Procy storage** | [shared storage](/docs/remote-access/shared-storage/) in your [Procy storage bucket](/docs/self-hosting/fine-tuning-the-server/#procy-storage), with a size limit per organization | `procy_storage`, `procy-storage` |
| **Desktop recordings** | [recordings of remote desktops](/docs/remote-access/session-recording/#remote-desktops), kept in your desktop recordings store | `desktop_recordings`, `desktop-recordings` |

Only a server with platform operators (a Postgres server with administrators in `_system`) works this way. A standalone
server, or one without operators, has every feature on and never offers to ask for one. Organizations that recorded
remote desktops when the server was updated to 0.45 have desktop recordings on; the others ask for them. Terminal
recordings, and features that don't cost you per organization, need no operator.

**Turning a feature on or off.** In the operator console, open the organization's **Settings** tab: **Operator-enabled
features** has a switch for each, and for Procy storage the **Size limit** with **Save limit** (empty: the server's
`procy_default_limit`) and this month's usage. Or with [`procy operator`](/docs/api-and-cli/cli/#procy-operator):

```shell
procy operator org show example-org
procy operator org set example-org procy-storage on --limit 50GB
procy operator org set example-org desktop-recordings off
```

The organization's administrators are emailed when you turn a feature on or off. Turning **Procy storage** off stops
its access at once, and its folder is deleted after 30 days. Turning it on again before then keeps the folder if the
organization's shared storage is still on in Procy storage; a folder is never deleted while the organization uses it. A
change of the limit alone also takes effect at once: the organization is found full, or no longer full, and its
devices are told. A limit is at least 1 byte; in the API (`limit_bytes`), less is refused with 400 `invalid`. If a
change is saved but applying it fails (500 `not_applied` in the API), it stays saved, and the hourly jobs of Procy
storage apply it. Turning **desktop recordings** off doesn't stop recording the desktops that are recorded now. The
organization's administrators can turn that recording off, but can't change it otherwise.

**Requests.** Where a feature is off, the organization's administrators see **Turned on by Procy's operators** and
**Ask for it**, with an optional message. Each request is emailed to the operators, in English, and listed under
**Feature requests** in the console and by `procy operator requests`. An organization has at most one open request per
feature, and can withdraw it. Turning the feature on approves it; **Decline** takes an answer that the administrators
are emailed:

```shell
procy operator requests
procy operator requests --decline REQUEST-ID --answer "Please use your own bucket for now."
```

Every change and request is in the organization's audit log and in the operators' (`organization.feature` and
`operator.organization.feature`). Usage stays metered per feature, whether or not you bill for it.

### Members of several organizations

A login (normally an email address) is one **account** with one password, two-factor settings and single sign-on links (at most one per provider), and can
be a **member** of several organizations, with its own user groups in each. An organization's administrators are the
members of its Administrators group.

* **Signing in.** A member of several organizations picks one after the password (or single sign-on), before any 2FA code.
  The UI shows an organization switcher; switching needs no new 2FA.
* **Inviting.** An administrator adds a member on the **Users** page (API: `POST /api/v1/organization/members`). A
  new login gets an account at once. An existing account gets a pending invitation, which its owner accepts or
  declines on the **Invitations** page.
* **Removing.** Removing a member ends its sessions and API tokens in this organization; its other memberships stay.
* **Ownership.** For a member of several organizations, the password, 2FA settings and login name belong to its
  owner: an administrator can change only its groups.
* **API tokens** belong to the organization they were created in. HTTP basic auth with a password works only for a
  login of a single organization.

`GET /api/v1/status` reports `capabilities.organizations: true` on Postgres servers.

### Languages of the emails

The emails to customers are in English, German, French, Spanish, Brazilian Portuguese, Japanese or Italian: signup
and email confirmation, sign-in codes, two-factor codes, invitations, access requests, billing notices, deletion
notices and the notices of what a platform operator changed in an organization.

* **A member** gets them in the language chosen in their profile (`language` in their preferences: `de`, `pt-BR`,
  ...; `auto` or none: the organization's).
* **The organization's language** is the language of the members who chose none and of addresses that are no
  member's, such as the billing address. Administrators set it (API: `GET`/`PUT /api/v1/organization/language`,
  `{"language": "de"}`, `""` for English; audited as `organization.language`). A signup in another language makes it
  the new organization's language. Without one, English.
* **A signup** is in the language of the signup page (or the browser's), also through Google or Microsoft.
* Emails with several recipients go out once per language.

The emails to platform operators, the audit log, the server's logs and API errors stay in English. A server without
Postgres has no organization language: members who chose none get English.

## Self-service signup

With `[signup]` on, visitors create their own organization and become its first administrator. Off by default;
Postgres only. Turning it off closes signup without touching existing organizations.

```toml
[signup]
  enabled = true
  public_url = "https://procy.example.com"   # the web UI the links in the emails point to
  require_approval = true                    # hold verified signups for an operator
  # notify_email = "support@example.com"     # told "New signup waiting" when a signup awaits approval
  captcha = "turnstile"                      # or "hcaptcha", or "" (none)
  captcha_secret_file = "/run/secrets/turnstile"
  captcha_site_key = "0x4AAAA..."            # public, given to the UI
  blocked_domains_file = "/etc/rport/disposable-domains.txt"
  # allowed_domains_file = ""                # only these domains (private servers)
  # check_mx = false                         # refuse domains without a mail server
  max_per_ip_per_day = 3                     # a negative value turns a limit off
  max_per_domain_per_day = 10
  max_per_email_per_day = 3
  # unlimited_domains = [...]               # no per-domain limit (default: large shared mail providers)
  # token_ttl = "24h"                        # how long a verification link is valid
  # deletion_hold = "720h"                   # how long a deleted organization is kept suspended
  # mail = "smtp"                            # "log": only log the emails and links (development)
  # email_notice = "Preview: features and plans may change."  # added to every signup email
```

The emails go through [`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp).

How a signup works:

1. The visitor enters an email address and an organization name. The captcha, the domain lists and the daily limits
   (counted in the database, so they hold across nodes) are checked, then a single-use link is emailed. The answer is
   the same whatever the address, so the form doesn't reveal who has an account. A link that the mail server didn't
   accept for now doesn't count for the limit per email address, only for those per IP address and domain.
2. The visitor opens the link and chooses a password. The organization is created with an id made from its name and a
   random suffix (`acme-corp-x7k2m9`), and the visitor becomes its administrator. With
   [billing](/docs/self-hosting/payment-provider/) on, it starts on the trial of the plans file, or the free plan.
3. With `require_approval`, the signup waits in the operators' **Signups** queue instead. The queue shows how the email
   was proven, whether its domain has a mail server, whether it is a free mail provider, and earlier signups or denials
   of the same email or domain. Approving mails a "you're in" email; denying mails the operator's reason, if given.

With [`[oidc]`](/docs/self-hosting/oidc/) on, the signup page also offers one button per provider, such as
**Continue with Google** and **Continue with Microsoft**: the email the provider vouches for replaces the emailed link
(for Google, Gmail and Google Workspace addresses only; for Microsoft, a domain the tenant has verified), and the
account signs in with single sign-on and has no password. The signup queue shows which provider proved the email.

Every step is written to the `_system` audit log. Signups expire after `token_ttl`; verified ones waiting for approval
after 30 days.

**Email confirmation.** Signup confirms the account's email. Accounts an administrator creates by inviting a new login
start unconfirmed, and members confirm their address from their profile. While `[signup]` is on, an unconfirmed
account can't be invited into further organizations or accept invitations, and a signup for its address takes it
over: proving the mailbox is the stronger claim to an email login.

### Leaving

An organization's administrators can, on the **Organization** page or through the API:

* **Export** the configuration as JSON (`GET /api/v1/organization/export`): users and groups, clients and client
  groups, device profiles, stored tunnels, schedules and library entries. No passwords, TOTP secrets, API tokens, client credentials,
  sign-ins saved for devices or vault values.
* **Delete** the organization (`POST /api/v1/organization/deletion`). It is suspended at once, its administrators get
  an email with a link to cancel, and after `deletion_hold` it is deleted with all its data; its vault key is
  destroyed and its id is never given out again. An operator who reactivates the organization during the hold calls
  the deletion off. Operators can start, cancel or expedite deletions in the console.
