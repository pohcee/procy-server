---
title: "Device groups"
weight: 30
slug: client-groups
aliases:
- /get-started/client-groups/
  - /docs/no04-clients-groups.html
  - /docs/get-started/no04-client-groups.md
---
{{< toc >}}

A device group is a named set of devices. The API and configuration call it a **client group** (`/client-groups`).
Use groups to [give user groups access](/docs/devices/who-can-reach-a-device/) to many devices at once, to run commands
and schedules on many devices, and to filter the device list. A group can list chosen devices or select them by rules,
such as all Linux devices with a tag. Devices that match the rules join the group by themselves. This page applies to
hosted Procy and to self-hosted servers.

## Manage groups

Administrators see the groups under **Settings → Device groups**, with how many devices each one has, how many of them
are online, its rules in words and its **Allowed user groups**. A group with no allowed user groups shows
**Administrators only**: nobody else reaches its devices through it. On the **Devices** page, the group picker filters
the list by group.

**Add group** opens the editor. Give the group an ID and a description, then choose its devices:

- **Chosen devices**: pick devices from a list. The group has exactly those devices, and you can add or remove one at a
  time, also from the device's **Access** card (**Add to group**).
- **Devices with a tag**: every device with a tag, for example `ci`.
- **Custom rules**: one row per rule, such as OS family, name or a label, with "Devices that match **all** of these".
  Values are chips; `*` is a wildcard. A tag rule can require **any** or **all** of its tags.

While you edit, the **preview** lists the devices that would match, with the rule values that matched each one. When a
change would take devices out of the group, the preview lists them. Saving a group that matches no device asks you to
confirm.

Under **Allowed user groups**, pick from your existing user groups. Their members reach every device in the group. You
can also set this from the user group: see [Who can reach a device](/docs/devices/who-can-reach-a-device/#the-user-groups-side).

Changing a group's rules in the editor sends the new rules. Changing only its description or allowed user groups keeps
the rules as they are.

## Rules

The `params` of a group decide which devices belong to it. Each parameter takes a list of values:

- an exact value, ignoring case: `"client_id": ["web-01", "web-02"]` selects these two devices;
- a value with `*` wildcards, ignoring case: `"os_family": ["linux*", "*win*"]` selects devices whose OS family starts
  with `linux` or contains `win`.

A device matches a parameter if it matches any of its values. With several parameters, a device must match all of
them:

```json
"params": {
  "tag": ["QA", "my-tag*"],
  "os_family": ["linux*", "ubuntu*"]
}
```

selects devices that have the tag `QA` or a tag starting with `my-tag`, **and** whose OS family starts with `linux`
or `ubuntu`. For a parameter with several values on the device, such as tags or IP addresses, one matching value is
enough.

To require several tags at once, use `and`:

```json
"params": {
  "tag": { "and": ["Linux", "Datacenter 3"] }
}
```

`or` works the same way and is the default for a plain list.

A label rule lists label keys and the values each may have:

```json
"params": {
  "label": { "site": ["lab-*"], "role": ["web", "db"] }
}
```

selects devices with a `site` label starting with `lab-` **and** a `role` label of `web` or `db`. Every listed key must
be on the device.

Three things to keep in mind:

- A group **without rules** (`"params": {}`) matches no device.
- A rule that is left out doesn't limit the group, so **removing a rule widens it**. A rule with an empty list
  (`"client_id": []`) matches no device.
- Tags and labels are [kept by Procy](/docs/devices/attributes/) and can't be changed from the device. Name, hostname,
  OS, addresses and version come from the device each time it connects.

The parameters are `client_id`, `name`, `hostname`, `os`, `os_arch`, `os_family`, `os_kernel`, `ipv4`, `ipv6`,
`tag`, `label`, `version` (client version), `address`, `client_auth_id` (the
[device credential](/docs/devices/who-can-reach-a-device/#device-credentials-are-not-access) the device connects with)
and `connection_state`.

A group's `client_ids` lists the devices that belong to it. It's read-only.

## Manage groups through the API

The `/client-groups` endpoints create, change, list and delete device groups. Changing a group needs an administrator.
Replace `https://procy.sh` with your own server's address if you self-host, and see
[API authentication](/docs/api-and-cli/api-authentication/) for tokens.

### Create a group

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### Change a group

A change replaces the description and the allowed user groups. Leave out `params` to keep the group's rules as they
are, or send `"params": {}` to remove them. This change sets all three:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/client-groups/qa-linux \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA", "my-tag*"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### Show a group

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/client-groups/qa-linux
```

```json
{
  "data": {
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "os_family": ["linux*", "ubuntu*"],
      "tag": ["QA", "my-tag*"]
    },
    "allowed_user_groups": ["QA"],
    "client_ids": ["qa-ubuntu-16", "qa-ubuntu-20"]
  }
}
```

The answer lists every parameter; the ones not set are `null` (left out above). `GET /api/v1/client-groups` lists
all groups.

### Preview a group's rules

`POST /api/v1/client-groups/preview` returns the devices that rules would match, without saving anything. Add
`group_id` when you edit a group, to also see the devices that would leave it:

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/preview \
  -H 'Content-Type: application/json' \
  --data-raw '{"params": {"tag": ["ci"]}, "group_id": "ci-runners"}'
```

```json
{
  "data": {
    "total": 2,
    "connected": 1,
    "clients": [
      { "id": "runner-01", "name": "runner-01", "hostname": "runner-01", "connection_state": "connected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci", "linux"],
                    "matched": true, "matched_values": ["ci"] }] },
      { "id": "runner-02", "name": "runner-02", "hostname": "runner-02", "connection_state": "disconnected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci"],
                    "matched": true, "matched_values": ["ci"] }] }
    ],
    "truncated": false,
    "leaving": [{ "id": "web-01", "name": "web-01" }]
  }
}
```

`clients` lists at most 200 devices, sorted by name; `total` counts them all. Rules that saving would refuse give a 400
with the same message.

### Add or remove one device

For a group of chosen devices (its only rule is `client_id`, or it has no rules), add or remove one device without
sending the whole group:

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/ci-runners/clients \
  -H 'Content-Type: application/json' \
  --data-raw '{"client_id": "web-01"}'

curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/ci-runners/clients/web-01
```

A group that selects devices by other rules answers 409 (`group_has_rules`). Removing the last device leaves
`"client_id": []`, which matches no device.

### Delete a group

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/qa-linux
```

The devices themselves aren't affected.
