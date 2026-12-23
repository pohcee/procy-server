---
title: "AI agents"
weight: 60
slug: agent-access
---
{{< toc >}}

AI agent access lets an AI agent, such as Claude, an assistant in your editor or your own agent, do a few chosen things on
your devices and nothing else. An administrator publishes named **tools**; the agent connects to the server's
[MCP](https://modelcontextprotocol.io) endpoint with a token and sees and uses exactly the tools published to it. Every call
is in the audit log, risky calls wait for a person's approval, and one switch stops every agent at once.

It is off until an administrator turns it on, and nothing is available to an agent until it is published to it.

## How it fits together

- An **agent** is an AI agent's own identity, with its own tokens and limits. It is not a user: it has no password, no
  rights of a user, and it can't sign in to the web UI or use the API. In access requests and job histories it appears as
  `agent:<name>` (no login may start with `agent:`).
- A **tool** is one thing an agent may do, on devices you pick one by one:
  - a **script** from the library, at the version you pick, with **parameters** you declare (type, length, pattern, allowed
    values), or
  - **HTTP requests** to one service reached through the devices (for example a local web API on `127.0.0.1:8080`),
    limited to the methods and path prefixes you choose, with headers whose values come from the vault.
- A **call** is one use of a tool by an agent. Calls are listed under **AI agents → Activity** and in the audit log.

Agents never see devices, tools or anything else that isn't published to them, not even their names.

## Turn it on

Administrators open **Settings → AI agents**:

1. Turn on **Agent access** for the organization.
2. On **Agents**, create an agent, for example `triage`. Its limits default to 30 calls a minute and 2 at once.
3. Create a **token** for it and copy it: it is shown once. Give it an expiry date if you can.
4. On **Tools**, publish a tool to the agent (below).
5. On **Connect**, copy the setup for the agent's client.

## Publish a script

Pick a library entry, the version to run, the devices and the agents. The tool runs exactly that version: editing the
entry later changes nothing until an administrator publishes the tool again with the new version (the editor offers it).
If the entry or the version is deleted, the tool stops working rather than run something else.

Declare the script's parameters. Each value reaches the script as a variable named `PROCY_PARAM_<NAME>`, set at the top of
the script and quoted for its shell:

| Device | Script | Variable |
|---|---|---|
| Linux, macOS | `sh`, `bash`, `dash`, `zsh`, `ksh` (an empty interpreter with such a `#!` line, too) | `$PROCY_PARAM_SERVICE` |
| Windows | PowerShell | `$PROCY_PARAM_SERVICE` |
| Windows | `cmd` | `%PROCY_PARAM_SERVICE%` |

```sh
#!/bin/sh
# restart one service the agent names (a parameter "service", pattern [a-z0-9-]+)
systemctl restart "$PROCY_PARAM_SERVICE"
```

Procy checks each value against its declaration before anything runs, and refuses values that a shell could read as
code: line breaks and control characters everywhere, characters outside ASCII for PowerShell, and for `cmd` anything but
letters, digits, spaces and `_ . , : @ + = / \ -`. A script whose interpreter Procy can't quote for (for example Python)
can be published only without parameters. Still, write scripts that use the variables as data: quote them, and don't
pass them to `eval`, `Invoke-Expression` or another shell.

Never use parameters for secrets: an agent sends them, and a device keeps the script it ran, values included, in its job
history. Mark a parameter **sensitive** to keep its value out of the audit log and Procy's activity list.

## Publish HTTP requests

Give the service's host and port as the device sees them (`127.0.0.1` by default), HTTPS or not, the **methods** (`GET` and
`HEAD` unless you add more) and the **path prefixes** an agent may use, for example `/api/v1/status/`. Procy refuses paths
that leave the prefixes, also through `..`, encoded characters or a second host, and it never follows a redirect, so a
service can't send the agent's request elsewhere.

Headers from the vault (for example `Authorization: Bearer <value>`) are added by the server. An agent never sees their
values: Procy removes them from what the service answers, also when encoded. A value must be at least 6 characters; Procy
reads it as the vault group it had when the tool was published, so moving the value to another group stops the tool.

Answers are cut at 64 KiB unless you choose more (up to 1 MiB), and a request has 30 seconds unless you choose up to 120.

## Approvals

Each tool says which calls need a person's approval:

- **Every call**, the default for scripts.
- **Writes**, the default for HTTP tools: methods other than `GET` and `HEAD`.
- **Never**: only for scripts and requests that can't harm anything.

A call that needs approval doesn't run. Procy files an [access request](/docs/remote-access/access-requests/) that names
the agent, the tool and the arguments (sensitive ones hidden), and answers the agent that the call waits for approval,
with a `call_id`. Once a person approves, the agent calls the tool again with exactly the same arguments, and it runs
once: the approval ends after that call. Another call, or the same tool with other arguments, needs its own approval. The
agent can ask the built-in tool `procy_call_status` whether its call was decided.

On a device in a client group that needs approved access requests, an agent also needs an approval before calls that need
none of their own: it asks for an hour on the device (or the service), or the group's longest approval if that is shorter,
and its calls run until the approval ends.

Who approves is set by the client groups' access request settings; on devices without them, administrators decide. Only
a person signed in to the web UI can approve.

An agent's approvals end, and its waiting requests are cancelled, when the agent is disabled or deleted, when its last
token is deleted, and when agent access is turned off. An agent can have at most 10 requests waiting and make 100 a
day; past that, the calls that need an approval are refused, with the reason, for a while.

## Connect an agent

The endpoint is `https://<your server>/api/v1/mcp` (shown on **AI agents → Connect**). Agents send their token as
`Authorization: Bearer <token>`.

**Claude Code**

```sh
claude mcp add --transport http procy https://procy.example.com/api/v1/mcp \
  --header "Authorization: Bearer <token>"
```

**Claude** (web, desktop): in **Settings → Connectors**, add a custom connector with the endpoint as its URL, and add the
header `Authorization` with the value `Bearer <token>` in its advanced settings.

**VS Code** (`.vscode/mcp.json`; VS Code asks for the token once and keeps it):

```json
{
  "inputs": [{ "type": "promptString", "id": "procy-token", "description": "Procy agent token", "password": true }],
  "servers": {
    "procy": {
      "type": "http",
      "url": "https://procy.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer ${input:procy-token}" }
    }
  }
}
```

**Cursor** (`~/.cursor/mcp.json`):

```json
{
  "mcpServers": {
    "procy": {
      "url": "https://procy.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer <token>" }
    }
  }
}
```

Other clients that speak MCP over Streamable HTTP work too: the endpoint serves protocol version `2026-07-28` and the
earlier `2025-03-26` to `2025-11-25`.

## Stop agents

- **Stop all agents**: turn off agent access on **Settings → AI agents**. Every node refuses new calls at once, and calls
  that run are stopped within seconds.
- Disable or delete an agent, or delete its token: the same, for that agent.
- Unpublish a tool, or change it: calls of it that run are stopped.

A script that already started on a device keeps running there until it ends or reaches its time limit: Procy stops
waiting for it and records the call as cancelled, but can't stop it on the device.

## What is recorded

Every call is in the audit log (application `agent.tool`) with the agent (`agent:<name>`), the tool and its version, the
device, the arguments (sensitive ones as `[redacted]`, long ones cut; for HTTP, the method, the path and a hash of the
body), and the outcome. Changes to agents, tokens, tools and the switch are recorded with the administrator who made them.
What an agent got back is kept for a day, so that `procy_call_status` can answer it, and then forgotten.

## The risk that remains

Treat an agent as a user that anyone who can put text in front of it may be steering: a web page, an email, a ticket, or
the output of a device. Procy limits what it can do; it can't make it do the right thing.

- **Output is untrusted.** Procy marks what a device or a service answered as untrusted data, between markers the device
  can't forge, and says so to the agent, but whether a client and its model heed that is up to them.
- **Tools are as safe as you make them.** A script that runs what it is given, or a service endpoint that changes things
  through `GET`, gives that power to the agent. Publish narrow tools, keep **Every call** approval for anything that
  changes a device, and give agents the fewest devices that work.
- **Approvals show what runs, not what it means.** Read the arguments before you approve.
- **Tokens are keys.** Anyone with an agent's token is that agent. Give tokens an expiry, keep them in the client's secret
  store, and delete them when you are done.
- **Secrets inside other encodings.** Procy removes a vault value from answers in the encodings it knows (plain, URL,
  Base64, JSON); a service that returns it transformed some other way, or as part of a larger encoded value, could still
  show it.
- **Device names reach the agent.** A tool lists its devices by name (letters, digits, spaces and `. _ : ( ) -` only), so
  whoever names a device can put words in front of the agent.
- **Parameters are visible on the device**, in the job history and to anyone who can read the device's processes.
