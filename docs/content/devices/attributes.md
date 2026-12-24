---
title: "Tags and labels"
weight: 40
slug: attributes
aliases:
- /advanced/attributes/
  - /docs/no11-attributes.html
---
{{< toc >}}

Tags and labels describe your devices so you can find, filter and group them. This page shows how to set them in the
web interface, on the device and through the API. It applies to hosted Procy and to self-hosted servers.

- **Tags** are single words: `["win", "server", "vm"]`.
- **Labels** are key-value pairs: `{"country": "France", "city": "Lille", "datacenter": "OVH"}`.

Procy keeps a device's tags and labels on the server. A new device's attributes file sets them when it first connects;
after that you change them on the website or through the API, whether the device is online or not. Use them in
[device group](/docs/devices/client-groups/) rules, for example to give a team access to every device tagged
`workstation`. See [Who can reach a device](/docs/devices/who-can-reach-a-device/).

## In the web interface

Open the device, go to the **Inventory** tab and choose **Edit** on the **Tags & labels** card. You can add, change
and remove tags and labels there, also while the device is offline.

The change takes effect at once, for example on which device groups the device is in. When the device is online, Procy
also writes the change to its attributes file. That is best effort: if it fails, the change on the server stands.

## On the device

A new device's attributes file sets its first tags and labels. The file is a JSON file set with `attributes_file_path`
in the `[client]` section of `rport.conf`. The installer uses `/var/lib/rport/client_attributes.json` on Linux and
`C:\Program Files\rport\client_attributes.json` on Windows, and writes the device's city and country as labels when it
can look them up.

```toml
[client]
  attributes_file_path = "/var/lib/rport/client_attributes.json"
```

```json
{
  "tags": ["win", "server", "vm"],
  "labels": {
    "country": "France",
    "city": "Lille",
    "datacenter": "OVH"
  }
}
```

Without an attributes file you can set first tags, but not labels, with `tags = ['win', 'server']` in the `[client]`
section of `rport.conf`. `attributes_file_path` takes precedence when both are set.

{{< hint type=important title="Only on the first connection" >}}
Procy reads the tags and labels a device reports only the first time it sees the device. After that, editing the
attributes file or `tags =` on the device doesn't change them, also after a restart. Change them on the website or
through the API. Because the device can't change them, tags and labels are safe to use in device groups that give access
or [need approval](/docs/remote-access/access-requests/).
{{< /hint >}}

A device that is deleted on the server and connects again counts as new: its file sets its tags and labels again. Procy
keeps the file close to the server's values by writing changes to it while the device is online.

## Through the API

Send the complete new tags and labels to `PUT /api/v1/clients/{client_id}/attributes`. Partial updates aren't
supported:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/clients/web-01/attributes \
  -H 'Content-Type: application/json' \
  --data-raw '{"tags": ["linux", "web"], "labels": {"city": "Lille"}}'
```

`GET /api/v1/clients/{client_id}/attributes` returns them. Both work whether the device is online or not. The server
saves the change, then sends it to the device if it is connected.

## Filtering

Filter the device list by tags and labels with `filter[tags]` and `filter[labels]`. Labels are matched as
`key: value`. `*` works as a wildcard:

```text
GET /api/v1/clients?filter[tags]=server
GET /api/v1/clients?filter[tags]=ser*
GET /api/v1/clients?filter[tags]=and(Linux,Datacenter 4)
GET /api/v1/clients?filter[labels]=city: Cologne
GET /api/v1/clients?filter[labels]=*: Cologne
```

URL-encode spaces as `%20`. `GET /api/v1/client-tags` lists every tag with the devices that have it. See the
[API reference](/docs/api/) for all filters.
