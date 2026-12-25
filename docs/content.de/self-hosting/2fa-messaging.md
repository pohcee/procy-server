---
title: "E-Mail- und 2FA-Nachrichten"
weight: 90
slug: 2fa-messaging
source_hash: 109dcda1e2965d7ce45d68d211f636b5dd278461961593a062820700ac308973
---
{{< toc >}}

Legen Sie fest, wie ein selbst gehosteter Server Nachrichten sendet: E-Mail über SMTP, Push-Nachrichten über Pushover oder Ihr eigenes Skript bzw. Ihren eigenen Webdienst. Auf [procy.sh](https://procy.sh) ist das bereits für Sie erledigt.

Der Server sendet Nachrichten für:

* die [Zwei-Faktor-Authentifizierung](/docs/self-hosting/user-authentication/#two-factor-auth): den bei der Anmeldung gesendeten Bestätigungscode, über die mit `two_fa_token_delivery` in `[api]` gewählte Methode;
* auf [Postgres](/docs/self-hosting/postgres/): Links zur Registrierung und zur Bestätigung der E-Mail-Adresse, [Löschhinweise](/docs/self-hosting/multi-tenancy/#leaving) und [Abrechnungshinweise](/docs/self-hosting/payment-provider/), immer per E-Mail.

## SMTP {#smtp}

```text
[smtp]
  server = 'smtp.example.com:587'
  sender_email = 'procy@example.com'
  reply_to = 'support@example.com'
  auth_username = 'john.doe'
  auth_password = 'secret'
  secure = false
```

`server`
: Der SMTP-Server und Port, durch einen Doppelpunkt getrennt. Erforderlich.

`sender_email`
: Die Absenderadresse der E-Mails des Servers. Erforderlich.

`reply_to`
: Wohin Antworten auf die E-Mails gehen, etwa von einem Administrator, der [die Änderung eines Betreibers](/docs/self-hosting/multi-tenancy/) nicht erwartet hat. Standard: `sender_email`; setzen Sie es also, wenn niemand dieses Postfach liest. 2FA-Codes enthalten es nicht.

`auth_username`, `auth_password`
: Zugangsdaten, falls der Server sie braucht.

`secure`
: `true` für implizites TLS (meist Port 465). Mit `false` wird STARTTLS verwendet, wann immer der Server es anbietet (meist Port 587).

`rportd` verbindet sich beim Start mit dem SMTP-Server, um die Einstellungen zu prüfen; er muss dann also erreichbar sein.

Eine E-Mail, die der SMTP-Server mit Sicherheit nicht angenommen hat (er ist nicht erreichbar oder antwortet mit einem vorübergehenden 4xx-Fehler), wird nach etwa 10 und 30 Sekunden erneut gesendet, und nach einer 4xx-Antwort noch einmal etwa 5 Minuten später. Bis dahin steht sie nicht im Benachrichtigungsprotokoll. Eine E-Mail, auf die jemand wartet, etwa ein Registrierungslink, bekommt stattdessen einen schnellen zweiten Versuch. 2FA-Codes werden einmal gesendet. Bricht die Verbindung ab, während eine Nachricht übergeben wird, wird sie nicht erneut gesendet, weil sie sonst doppelt ankommen könnte.

Um 2FA-Codes per E-Mail zu senden, setzen Sie `two_fa_token_delivery = 'smtp'` in `[api]`.

## Pushover {#pushover}

[Pushover](https://pushover.net) stellt Push-Nachrichten auf Smartphones und Desktops zu.

1. [Registrieren Sie](https://pushover.net/signup) ein Konto und [legen Sie eine Anwendung an](https://pushover.net/apps/build), um ein API-Token zu erhalten.
2. Fügen Sie beides `rportd.conf` hinzu:

    ```text
    [pushover]
      api_token = "afapzrcv5801jeaw71b4odjyn1m2e5"
      user_key = "pgcjszdyures33k4m4e12e9ggc1syo"
    ```

3. Setzen Sie `two_fa_token_delivery = 'pushover'` in `[api]`.
4. Empfangen Sie die Nachrichten mit einer der [Pushover-Apps](https://pushover.net/clients).

## Skript {#script}

Senden Sie 2FA-Codes mit Ihrem eigenen Skript, zum Beispiel über Telegram oder einen anderen Messenger. Setzen Sie in `[api]` `two_fa_token_delivery` auf den vollständigen Pfad einer ausführbaren Datei:

```text
two_fa_token_delivery = '/usr/local/bin/2fa-sender'
```

Code und Empfänger werden in Umgebungsvariablen übergeben. Um sie zu sehen, legen Sie `/usr/local/bin/2fa-sender` an, machen die Datei mit `chmod +x` ausführbar und melden sich an:

```bash
#!/bin/bash
date > /tmp/2fa-sender.txt
printenv >> /tmp/2fa-sender.txt
```

```text
RPORT_2FA_SENDTO=email@example.com
RPORT_2FA_TOKEN_TTL=600
RPORT_2FA_TOKEN=7SM7j2
RPORT_2FA_USER_AGENT='Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:99.0) Gecko/20100101 Firefox/99.0'
RPORT_2FA_REMOTE_ADDRESS=::1
```

`RPORT_2FA_SENDTO` ist die 2FA-Adresse des Benutzers (das Feld `two_fa_send_to` des Benutzerspeichers). Braucht Ihr Skript ein bestimmtes Format, lassen Sie die API es prüfen, wenn Benutzer es ändern: `two_fa_send_to_type = 'email'` akzeptiert nur E-Mail-Adressen, und `two_fa_send_to_type = 'regex'` mit `two_fa_send_to_regex` akzeptiert, was dem Ausdruck entspricht.

Endet das Skript mit einem anderen Code als `0`, erhält die Anmeldeanfrage HTTP 500 mit der STDERR-Ausgabe des Skripts.

{{< hint type=tip >}}
Übergibt das Skript den Code mit curl an einen Webdienst, verwenden Sie `curl -f`: curl endet dann bei jedem HTTP-Fehler mit einem Code ungleich null, und der Server meldet den Fehlschlag.
{{< /hint >}}

### Telegram-Beispiel {#telegram-example}

[Legen Sie zuerst einen Bot an](https://core.telegram.org/bots#6-botfather) und kopieren Sie sein Token. Benutzer geben ihre Telegram-Chat-ID als 2FA-Adresse ein.

```bash
#!/bin/sh
BOT_TOKEN="<YOUR_BOT_TOKEN>"
URL="https://api.telegram.org/bot${BOT_TOKEN}/sendMessage"
curl -fs -X POST $URL \
  -d chat_id=$RPORT_2FA_SENDTO \
  -d text="Your Procy 2FA token: $RPORT_2FA_TOKEN (valid for $RPORT_2FA_TOKEN_TTL seconds)"
```

## URL {#url}

Senden Sie 2FA-Codes an Ihren eigenen Webdienst. Setzen Sie in `[api]` `two_fa_token_delivery` auf dessen URL; auch `base_url` muss gesetzt sein:

```text
two_fa_token_delivery = 'https://2fa-sender.example.com/send'
```

Der Server sendet einen formularkodierten `POST` mit den Feldern `email` (die 2FA-Adresse des Benutzers, die eine E-Mail-Adresse sein muss), `token`, `ttl` (Sekunden), `user_agent`, `remote_address` und `url` (die `base_url` des Servers). Jede Antwort außer 2xx lässt die Anmeldung fehlschlagen.
