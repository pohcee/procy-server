---
title: "Organizations and members"
weight: 20
slug: organizations
---
{{< toc >}}

On hosted Procy, everything you manage belongs to an organization: its devices, users, groups, tunnels, schedules,
scripts and vault. This page explains members, roles, invitations, how members sign in, and whether the
organization has public ports. It's for organization administrators on procy.sh. A self-hosted server with
[several tenants](/docs/self-hosting/multi-tenancy/) works the same way.

## Organizations

An organization has a name and an ID. You choose the name when you sign up. The ID is generated from it, for example
`acme-k3x9`, and appears in the organization switcher. Organizations are fully separated: a member of one sees
nothing of another.

One account (one login, usually your email address) can belong to several organizations. If yours does, you pick the
organization when you sign in, and you can switch with the organization switcher at the top of the navigation.

## Members and roles

The members of an organization are listed under **Settings → Users**. What each member can do depends on their
**user groups**:

- **Administrators** can do everything in the organization, on every device. They also manage members, billing,
  usage and the organization settings.
- Any other group grants only the permissions you give it under **Settings → User groups**, on the devices you
  allow it to reach.

The [permissions model](/docs/hosted/permissions-model/) explains how groups, permissions and device access fit
together. A member's groups apply to this organization only. In another organization the same account can have
different groups.

To change a member's groups, choose **Edit** in the member's actions menu. To take someone out of the organization,
choose **Remove from organization**. They can no longer sign in to it, and their sessions and API tokens there stop
working. If their account belongs to other organizations, it stays a member there.

A member who also belongs to another organization owns their own password, two-factor settings and login name. You
can change only their groups here. The list marks these members with **Also in other organizations**.

## Invite a member

1. Open **Settings → Users** and choose **Invite member**.
2. Enter their **Email or login**. Use the email address they sign in with.
3. Pick their user groups.
4. Choose **Invite**.

What happens next depends on whether the address already has a Procy account:

- **New address.** An account is created and is a member right away. If the organization
  [requires single sign-on](#require-single-sign-on), the account has no password: the person signs in with the
  Google or Microsoft account of that address. Otherwise the dialog shows a one-time password. Pass it on safely. It is shown
  only once, and the person must change it at their first sign-in. If it's lost, remove the member and invite them
  again.
- **Existing account.** The person gets an invitation. They become a member when they accept it. Until then it's
  listed under **Pending invitations** on the Users page, where you can withdraw it.

Procy emails the person when the login is an email address: a new member gets a "You were added to …" email
that says how to sign in (never a password), and an existing account gets an "Invitation to join …" email with a
link to its Invitations page. The dialog says whether the email went out; if it didn't, tell them yourself.

### Accept an invitation

If another organization invites you, an **Invitations** link appears in your user menu. On the Invitations page,
choose **Accept** or **Decline**. Accepting makes you a member with the groups of the invitation. Your password and
two-factor settings stay the same. You then switch to the new organization with the organization switcher.

To accept an invitation, your account's email address must be confirmed. If it isn't, the Invitations page and your
**Profile** show how to confirm it. A Google or Microsoft sign-in confirms it too.

## How members sign in

Organizations created by signing up on procy.sh require single sign-on from the start (see
[below](#require-single-sign-on)), so their members always sign in with Google or Microsoft. In other
organizations, members can sign in with a password, with Google or Microsoft, or both. A Google or Microsoft account
is linked to a login the first time someone signs in with it using the login's email address. The Users list shows
which are linked, for example **Google linked** or **Google and Microsoft linked**.

One login can have one Google and one Microsoft account: both are ways to sign in as the same user, and either one
works. A member adds the other one under **Settings → Profile → Ways to sign in**. Procy shows which account it
would add and to which login before anything is linked, and asks to confirm when the account's address isn't the
login. An account that already signs in as another user can't be added.

Each member chooses how they sign in under **Settings → Profile → How you sign in**: **Password and single
sign-on**, **Password only** or **Single sign-on only**. "Single sign-on only" is available once a Google or
Microsoft account is linked. Administrators can also set a member's sign-in method when they edit the member.

If someone links the wrong account, choose **Ways to sign in** in the member's actions menu and unlink it. Their
next sign-in with that provider links one again. That also deletes the member's
[SSH keys](/docs/remote-access/terminal/#who-can-use-a-key) without a passphrase, as resetting the password does.

Procy doesn't ask for its own two-factor code after a Google or Microsoft sign-in. The provider's own second factor
protects those sign-ins: Google's 2-Step Verification, or Microsoft's multifactor authentication. Google Workspace
and Microsoft 365 administrators can enforce it for their organization.

### Require single sign-on

Administrators can make Google and Microsoft sign-in the only way into the organization. This is the recommended
setting: nobody has a password to lose or reuse.

1. Open **Settings → Organization**.
2. Under **Sign-in**, turn on **Require Google or Microsoft sign-in** and confirm.

From then on:

- Members sign in with the Google or Microsoft account of their email address. Passwords don't work in this
  organization.
- Password sessions end at once, and members with only a password can't sign in until they use Google or
  Microsoft.
- New members you invite get no password.
- [API tokens](/docs/api-and-cli/api-authentication/) keep working.

The setting belongs to the organization. If a member also belongs to another organization that allows passwords, they
can still use their password there.

## Public ports

A [port tunnel](/docs/remote-access/managing-tunnels/) is a public port: anyone on the internet can try to connect to
it, and only its IP list keeps them out. Nobody in your organization needs one to use `procy` or the website:
[`procy forward`](/docs/remote-access/connecting-with-procy/), `procy ssh`, `procy rdp`, the browser terminal and
remote desktop all go through a sign-in. Under **Settings → Organization → Public ports** you choose whether your
organization has public ports at all:

| Public ports | What it means |
| --- | --- |
| **Off** | No public ports. People connect with procy or the website. |
| **With an IP list** | Every tunnel needs a list of addresses, none wider than /8 (for IPv6, /32). |
| **Open to everyone** | As before: a tunnel may be open to any address. |

Every member sees the setting. Only administrators can change it.

**Organizations that existed before the setting came keep Open to everyone** until an administrator changes it. New
organizations start with **Off**: people connect through a sign-in. The web page of a device, such as a router's
admin page, opens with `procy forward` on your computer, and a UDP port still needs a public port, so for those an
administrator turns ports on. While ports are on, the page suggests turning them off, and says so when nobody has
opened a public port in the last 30 days.

The setting covers every way a port opens: the tunnel form, the API, `procy tunnel`, saved tunnels, a changed IP list,
the tunnels a device opens itself (its `remotes`), and the tunnels it gets back when it reconnects. It is checked on
the server that holds the device, right before the port opens. A device always connects, whatever the setting:
only its refused tunnels are left out.

An IP list allows by address. Everyone whose connection comes from an allowed address gets in. When your office's
NAT address is in a list, so is every computer behind it.

**With ports off**, the website shows the `procy` command that works instead of the tunnel form: `procy ssh NAME` for a
terminal on a device that isn't Windows, `procy rdp NAME` for a remote desktop and for any Windows device, and
`procy forward NAME PORT` for anything else. UDP isn't possible without a public port.

### Turning public ports down

Going from Open to everyone to With an IP list, or to Off, first shows what changes:

- **open tunnels that will close**, with the device, the port, who opened it and its open connections;
- **saved tunnels that won't start**;
- **devices whose own tunnels** (`remotes`) will no longer open;
- **people and scripts who opened public ports** in the last 30 days, so you know whom to tell.

Groups with nothing in them are left out. When you confirm, the tunnels that are no longer allowed close at once, with
their open connections; [tunnel activity](/docs/remote-access/tunnel-activity/#why-a-connection-ended) shows those as
"Closed: public ports were turned down". Saved tunnels stay, marked as unable to start. If something changed while the
list was open, such as a new tunnel, Procy says "Something changed since you opened this." and shows the new list to
confirm. Raising the setting needs no confirmation and opens nothing by itself.

The audit log has each change: application `organization.public_ports`, action `update`, with the setting before and
after and the number of closed tunnels. Each closed tunnel has its own entry, `client.tunnel` `delete`, with the reason
`public_ports`.

On a self-hosted server, its administrator may allow less than Open to everyone; choices above that are shown but
can't be picked, with "Your server allows at most …". See
[public ports on your own server](/docs/self-hosting/fine-tuning-the-server/#public-ports).

Through the API, any member reads the setting with `GET /api/v1/organization/public-ports`. Administrators see what a
change would close with `GET /api/v1/organization/public-ports/impact?mode=off`, and change it with
`PUT /api/v1/organization/public-ports` and `{"mode": "off", "confirm": "<etag>"}`, where `etag` comes from the impact.
Without it, a change that closes something is answered with `409` and `ERR_CODE_PUBLIC_PORTS_CONFIRM`, and the impact.

## Move a device to another organization

If you belong to several organizations, you can move a device from one to another, for example from a test
organization to production. You must be an **Administrator** of both. Open the device and choose **Move to
organization…**, or use the action in the device list, then pick the target organization.

The device keeps working without changes on the device itself: its credential moves with it, and it reconnects into
the target organization by itself. A connected device drops its connection for a moment. It reconnects within about
half a minute.

What moves:

- the device, with its name, tags and reported details
- its client login (client ID and password)
- its stored tunnels

What stays in the old organization as history:

- command and script results, schedules and job history
- monitoring data, tunnel activity and connection history
- usage up to the move, and the audit log

The device's access rules (the user groups allowed to reach it) are cleared, because they name the old
organization's groups. Set them again in the target. Device groups in the old organization no longer include it.
Its saved [credentials](/docs/remote-access/terminal/#credentials) and remembered SSH host keys are deleted. Add the
credentials again in the target.
Both organizations' audit logs record the move. When a platform operator moves the device, the entry in the
organization it goes to doesn't say which organization it came from.

The move is refused when:

- the target organization is suspended, or it has reached its device limit
- the target already has a device with the same ID
- other devices log in with the same credential. A credential moves with only one device, so give the device a
  credential of its own first.

Platform operators can move a device between any two organizations with the operator API.

The API call is `POST /api/v1/clients/{client_id}/move` with `{"organization": "<target id>"}`. It needs a sign-in
session: API tokens belong to one organization and can't move devices.

## Platform operators

Platform operators run the service: on procy.sh the Procy team, on a self-hosted server its operators. Without being
members of your organization they see **metadata only**, in their console: its name, status, device count and limit,
usage, members with their groups and sign-in methods, device names, versions, operating systems and online state,
pending invitations, and who did what in the audit log, without the contents. They never see device contents, command
output, files, vault values, device addresses or tags this way. The one exception is
[Procy storage](/docs/remote-access/shared-storage/#security-and-privacy): its files are kept in a bucket that the
operators run, and they can read them. They can suspend or reactivate the organization, set
its device limit, require single sign-on, add or remove administrators, move a device to another organization, and
download the organization's export (configuration without account passwords or stored credentials; scripts and
settings may still contain secrets someone typed into them).

To help you with something inside the organization, an operator has to become a member of it, usually an
administrator. Then they see and can do everything an administrator can, including terminal recordings where they are
on. **Whenever an operator gains access to your organization's data or devices, you are told:**

- when an operator joins, accepts an invitation (also one of yours), gets more groups, or one of your members becomes
  an operator;
- when an operator adds anyone to your organization, operator or not, or invites them: when invited, and again when
  they accept. Only the first administrator of a new organization is added without telling anyone, as there is nobody
  yet;
- when an operator moves one of your devices to another organization, moves a device into your organization (the
  email names the device, not where it came from), or downloads your organization's export;
- when an operator removes one of your administrators or takes **Administrators** away from one, also on the website
  as a member of your organization: that administrator gets the email too;
- when an operator who is a member adds, invites or changes members on the website or with your organization's API
  tokens, as with the operator tools. An operator leaving your organization isn't emailed about;
- when an operator who is a member changes how one of your members signs in: renames their login, sets a new
  password, second factor or sign-in method, removes their second factor, unlinks their Google or Microsoft sign-in,
  makes or revokes a service account's API token, or deletes their SSH key. That member gets the email too (a renamed
  one at their first and their new address), which says what changed but never the password, token or key.

**If an operator pushes your administrators out.** Administrators an operator removed, demoted or renamed in the last
30 days (a renamed one at the address they had first) keep getting these emails while you have no **independent
administrator** left: a current administrator with an email login who isn't an operator, whom no operator ever added or
renamed, and who was already an administrator when the first of them was pushed out. While you have
one, the administrators who were pushed out only get the email about their own removal, demotion or rename, not what
follows, so you can ask an operator to remove a former employee.

What someone does while signed in as another account an operator added (one the operator holds, say) isn't treated as
the operator's change. Adding that account is emailed, and **Settings → Users** marks it **Added by an operator**.

A change of what a group may do isn't emailed, also when an operator makes it; it is in the audit log.

Every administrator the organization had before, apart from the person added, gets an email (one for all the
notices of one change): who, when, with which
groups (or which device went where), the reason the operator gave, what that lets them see, and where to review and
remove members. The organization's audit log records it (`organization.operator_access`, or `client.move` for a move),
and **Settings → Users** marks members as **Platform operator** or **Added by an operator** (it says
administrators were emailed only when a notice went to some).

It still happens if the operator leaves again right away, and operators can't turn it off. If you didn't expect it,
remove them with **Remove from organization** and reply to the email. The email is sent at least once; you don't get it
if the server can't send email, if delivery fails for good, or if your organization has no administrator with an
email login. The audit log has the entry either way (a move in its own entries). While the service is being updated
there are a few minutes when a move, an export or an added administrator may not be told; operators are asked not to
do these then. Like anyone who runs the servers and the database, operators could get around this outside the
product; the email tells you what happens through it.

## Export your organization

Under **Settings → Organization**, **Download export** gives you the organization's configuration as JSON: users and
their groups, user groups, devices, device groups, device profiles, stored tunnels, schedules and the script library.

The export leaves out account passwords and stored credentials: passwords, two-factor secrets, API tokens, device
credentials, SSH keys and vault values. Scripts and settings may still contain secrets someone typed into them.
Each export is recorded in the platform's audit log.

## Delete your organization

Under **Settings → Organization**, **Delete this organization** asks for the organization ID to confirm. Then:

- The organization is suspended at once. Nobody can sign in, and its devices stop connecting.
- Billing stops, and any subscription is canceled.
- Every administrator with an email address gets a link to cancel the deletion within 30 days.
- After 30 days everything is deleted for good, and the organization's vault key is destroyed. The ID is never given
  out again.
- Files in [Procy storage](/docs/remote-access/shared-storage/#when-the-organization-is-deleted) are deleted 30 days
  after that. Files in your own Google Cloud Storage buckets are never deleted by Procy.

Download an export first if you want to keep the configuration. To cancel, use the link in the email before the
deletion date.
