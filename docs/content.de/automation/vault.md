---
title: "Tresor: Passwörter und Geheimnisse im Team teilen"
weight: 50
slug: vault
source_hash: 74aebd628918ca65a5988a008773f81d6cb5a48e0e37a6f69087cfa5e1b56730
---
{{< toc >}}

Der Tresor speichert Passwörter, Schlüssel und Notizen verschlüsselt auf dem Server, damit Ihr Team sie teilen kann, ohne sie
herumzukopieren. Ein Eintrag kann zu einem Gerät gehören oder global sein und kann auf eine Benutzergruppe beschränkt werden.
Diese Seite gilt für das gehostete Procy und für selbst gehostete Server; nur das
[Entsperren](#self-hosted-initialize-unlock-and-lock) unterscheidet sich.

* **Gehostetes Procy:** Der Tresor ist sofort einsatzbereit. Die Einträge jeder Organisation werden mit dem eigenen Schlüssel
  der Organisation verschlüsselt; es gibt keine Passphrase, und der Tresor ist nie gesperrt.
* **Selbst gehostet:** Ein Administrator legt einmal eine Passphrase fest und entsperrt den Tresor damit nach jedem Neustart
  des Servers (es sei denn, der Server verwendet einen Schlüsselanbieter, siehe unten).

Ihre Benutzergruppe braucht die Berechtigung **vault** (siehe [Berechtigungen](/docs/hosted/permissions-model/)).

## Den Tresor in der Weboberfläche verwenden {#use-the-vault-in-the-web-interface}

Öffnen Sie **Einstellungen → Tresor**. Die Einträge sind in globale Einträge und Einträge pro Gerät gruppiert.

Klicken Sie auf **Eintrag hinzufügen** und füllen Sie aus:

**Schlüssel**
: Ein Name für den Eintrag, etwa `router admin password`.

**Typ**
: `secret` (Standard), `text`, `string` oder `markdown`. Der Typ sagt der Oberfläche, wie der Wert angezeigt wird.

**Client-ID (optional)**
: Das Gerät, zu dem der Eintrag gehört. Lassen Sie das Feld für einen globalen Eintrag leer.

**Erforderliche Benutzergruppe (optional)**
: Ist sie gesetzt, können nur Mitglieder dieser Benutzergruppe den Wert lesen, ändern oder löschen.

**Wert**
: Das Geheimnis selbst. Nur dieses Feld wird verschlüsselt; der Schlüssel, die Client-ID und die anderen Felder werden im
  Klartext gespeichert, tragen Sie dort also keine Geheimnisse ein.

Über das Menü neben einem Eintrag können Sie ihn ansehen, bearbeiten oder löschen.

{{< hint type=tip >}}
Für SSH- und Remotedesktop-Anmeldungen verwenden Sie statt Tresoreinträgen die [Zugangsdaten](/docs/remote-access/terminal/#credentials)
des Geräts: Dann können Personen ein Passwort verwenden, ohne es zu sehen. Für einen Schlüssel, den nur Sie verwenden, siehe
[Ihre eigenen SSH-Schlüssel](/docs/remote-access/terminal/#your-own-ssh-keys), die ebenfalls mit dem Schlüssel des Tresors
verschlüsselt werden. Ein Eintrag `ssh-user` funktioniert weiterhin auf Geräten ohne SSH-Zugangsdaten. `procy-metadata` gibt
alle Tresoreinträge eines Geräts aus.
{{< /hint >}}

## Den Tresor über die API verwenden {#use-the-vault-through-the-api}

Die Beispiele verwenden ein [API-Token](/docs/api-and-cli/api-authentication/) und das gehostete Procy:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Einen Eintrag hinzufügen:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/vault" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "client_id": "client123",
    "required_group": "",
    "key": "asset-tag",
    "value": "A-1042",
    "type": "string"
  }' | jq
```

Die Antwort enthält die `id` des neuen Eintrags.

Einträge auflisten (ohne ihre Werte):

```shell
curl -s -g -u "$CREDS" "$PROCY/vault?filter[client_id]=client123&sort=key" | jq
```

Einen Eintrag mit seinem entschlüsselten Wert lesen:

```shell
curl -s -u "$CREDS" "$PROCY/vault/5" | jq
```

```json
{
  "data": {
    "id": 5,
    "client_id": "client123",
    "required_group": "",
    "key": "asset-tag",
    "value": "A-1042",
    "type": "string",
    "created_at": "2026-11-25T09:46:07Z",
    "created_by": "you@example.com",
    "updated_at": "2026-11-25T09:46:07Z",
    "updated_by": "you@example.com"
  }
}
```

Ändern Sie einen Eintrag mit `PUT /vault/{id}` und dem vollständigen Körper (alle Felder, wie beim Hinzufügen), und löschen Sie
einen mit `DELETE /vault/{id}`.

Listen lassen sich nach `id`, `client_id`, `created_by`, `created_at` und `key` sortieren und filtern, zum Beispiel
`?sort=-created_at` (neueste zuerst) oder `?filter[key]=one,two` (einer der beiden Schlüssel). Übergeben Sie bei curl `-g`, damit
die eckigen Klammern nicht als Muster behandelt werden.

## Den Tresor sichern {#back-up-the-vault}

Geht der Schlüssel des Tresors verloren (auf selbst gehosteten Servern: die Passphrase), können seine Werte nicht mehr gelesen
werden. Bewahren Sie eine Sicherung der Werte auf, zum Beispiel mit diesem Skript. Es braucht ein API-Token eines Mitglieds
einer Gruppe, die jeden Eintrag lesen kann.

```bash
#!/bin/sh
set -e
PROCY=https://procy.sh/api/v1
CREDS='you@example.com:<api-token>'
DIR=./vault-backup
mkdir -p "$DIR"
for ID in $(curl -sf -u "$CREDS" "$PROCY/vault" | jq -r '.data[].id'); do
  curl -sf -u "$CREDS" "$PROCY/vault/$ID" -o "$DIR/$ID.json"
done
tar czf vault-backup.tar.gz "$DIR"
# die Klartextkopien entfernen
find "$DIR" -type f -exec shred -u {} \;
rm -rf "$DIR"
```

Das Archiv enthält die Werte im Klartext. Speichern Sie es verschlüsselt.

## Selbst gehostet: initialisieren, entsperren und sperren {#self-hosted-initialize-unlock-and-lock}

**Nur selbst gehostet.** Auf einem eigenständigen Server ist der Tresor durch eine Passphrase von 4 bis 32 Bytes geschützt. Der
Server hält die Passphrase nur im Arbeitsspeicher, daher ist der Tresor nach jedem Neustart **gesperrt**, bis ein
Administrator ihn entsperrt. Geht die Passphrase verloren, sind die Werte mit ihr verloren.

In der Weboberfläche zeigt **Einstellungen → Tresor** beim ersten Mal **Tresor initialisieren** (Passphrase eingeben und
wiederholen), **Tresor entsperren**, wenn er gesperrt ist, und **Tresor sperren**, solange er entsperrt ist. Über die API (nur
Administratoren):

```shell
# Status: "init" ist "uninitialized" oder "setup-completed", "status" ist "locked" oder "unlocked"
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/vault-admin | jq

# initialisieren, einmalig
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/vault-admin/init \
  -H 'Content-Type: application/json' --data-raw '{"password": "<VAULT_PASSPHRASE>"}'

# nach einem Neustart entsperren
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/vault-admin/sesame \
  -H 'Content-Type: application/json' --data-raw '{"password": "<VAULT_PASSPHRASE>"}'

# sperren
curl -s -u admin:$PASSWORD -X DELETE https://procy.example.com/api/v1/vault-admin/sesame
```

Sichern Sie die Tresordatenbank im Datenverzeichnis des Servers zusammen mit der Passphrase.

Ein Server mit Postgres kann den Tresor stattdessen mit einem Schlüsselanbieter schützen, `[vault] key_provider = "kms"`
(Cloud KMS) oder `"local"` (eine Schlüsseldatei): Jeder Mandant erhält einen eigenen Schlüssel, es gibt keine Passphrase, und
der Tresor ist nie gesperrt. Die Weboberfläche blendet dann die Passphrase-Formulare aus. Siehe
[der Tresor mit Postgres](/docs/self-hosting/postgres/#the-vault).
