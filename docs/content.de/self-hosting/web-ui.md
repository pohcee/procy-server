---
title: "Weboberfläche installieren"
weight: 20
slug: web-ui
source_hash: 8f5d0504f0acbb5357c22700ef98deac7c7d121f53070c34de411f70c0c47650
---
{{< toc >}}

Installieren Sie die Procy-Weboberfläche auf Ihrem eigenen Server. Diese Seite gilt nur für selbst gehostete Server: Auf [procy.sh](https://procy.sh) ist die Oberfläche bereits vorhanden.

Die Oberfläche ist ein Paket aus statischem HTML, JavaScript und Assets, das getrennt vom Server veröffentlicht wird. `rportd` liefert sie aus seinem `doc_root` auf der API-Adresse aus, sodass Oberfläche und API eine URL teilen und keinen weiteren Webserver brauchen. Wie der Server ist sie Open Source unter der AGPL-3.0: Der Code liegt im [Repository procy-ui](https://github.com/pohcee/procy-ui).

## Installieren {#install-it}

1. Lassen Sie im Abschnitt `[api]` von `rportd.conf` auf einer Adresse lauschen, die Ihr Browser erreicht, und legen Sie das Dokumentverzeichnis fest:

   ```text
   [api]
     address = "0.0.0.0:3000"
     doc_root = "/var/lib/rport/docroot"
   ```

2. Laden Sie die neueste `procy-ui-<version>.zip` aus den [Releases der Oberfläche](https://github.com/pohcee/procy-ui/releases/latest) herunter und entpacken Sie sie in das Dokumentverzeichnis:

   ```shell
   sudo mkdir -p /var/lib/rport/docroot
   cd /var/lib/rport/docroot
   UI_TAG=$(curl -fsSL https://api.github.com/repos/pohcee/procy-ui/releases/latest \
     | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
   sudo curl -fsSL -o procy-ui.zip \
     "https://github.com/pohcee/procy-ui/releases/download/${UI_TAG}/procy-ui-${UI_TAG#v}.zip"
   sudo unzip -qq procy-ui.zip && sudo rm -f procy-ui.zip
   cd ~
   sudo chown -R rport:rport /var/lib/rport/docroot
   ```

3. Starten Sie `rportd` neu, öffnen Sie die API-URL im Browser und melden Sie sich mit einem [API-Benutzer](/docs/api-and-cli/api-authentication/) an.

{{< hint type=caution >}}
Der Server ist meist aus dem Internet erreichbar. Stellen Sie API und Oberfläche nie über unverschlüsseltes HTTP bereit: [Schalten Sie zuerst HTTPS ein](/docs/self-hosting/securing-rportd-with-https/).
{{< /hint >}}

## Aktualisieren {#update-it}

Entpacken Sie ein neueres Release auf dieselbe Weise über das Dokumentverzeichnis; ein Neustart ist nicht nötig. Entfernen Sie zuvor die alten Dateien, wenn Sie eine saubere Kopie möchten. Halten Sie Oberfläche und Server auf zueinander passenden Releases: Eine neue Oberfläche ruft möglicherweise API-Routen auf, die ein älterer Server nicht hat.

## Was angezeigt wird {#what-shows-up}

Die Oberfläche fragt den Server, was er unterstützt (`GET /api/v1/status`), und zeigt nur diese Seiten. Ein eigenständiger Server mit SQLite zeigt Geräte, Tunnel, Befehle, Skripte, Zeitpläne, die Bibliothek, den Vault, Benutzer und das Audit-Protokoll. Ein Server mit [Postgres](/docs/self-hosting/postgres/) kann außerdem Organisationen, Mitglieder und Einladungen, Nutzung, Abrechnung und die Betreiberkonsole anzeigen, je nachdem, was Sie einschalten. Mit [Anmeldung über Google oder Microsoft](/docs/self-hosting/oidc/) zeigt die Anmeldeseite neben dem Passwortformular eine Schaltfläche pro Anbieter.

## Analyse (standardmäßig aus) {#analytics-off-by-default}

Die Oberfläche sendet nichts an Dritte, sofern Sie es nicht einschalten. Um Besuche der öffentlichen Seiten mit Ihrem eigenen [Google-Tag-Manager](https://tagmanager.google.com/)-Container zu messen, setzen Sie dessen ID im Abschnitt `[api]`:

```text
[api]
  gtm_container_id = "GTM-XXXXXXX"
```

Ist sie gesetzt, und nur dann:

* Tag Manager wird nur auf den öffentlichen Seiten geladen, solange niemand angemeldet ist: die Startseite, die Anmeldeseite (und ihre Rückkehrseite von Google) und die Registrierungsseiten. Seiten für angemeldete Benutzer laden ihn nie. Der Wechsel von einer Seite, die ihn geladen hat, zu einer Seite für angemeldete Benutzer (zum Beispiel bei der Anmeldung) ist ein vollständiger Seitenaufruf, sodass aus der App nichts gesendet wird.
* Seitenaufrufe übermitteln nur den Pfad der Seite, nie ihre Abfragezeichenfolge oder ihr Fragment, in denen Anmeldecodes und Tokens aus E-Mail-Links übertragen werden. Eine Seite, die mit einer Abfragezeichenfolge oder einem Fragment geöffnet wird, etwa ein E-Mail-Link, lädt Tag Manager nicht. Die einzige Ausnahme ist die Seite, auf der eine Registrierung endet: Sobald sie das Token oder die E-Mail-Adresse aus der Adresszeile entfernt hat und die Registrierung erfolgreich war, lädt sie Tag Manager, um `procy_sign_up` zu senden, und nur bei Besuchern, die schon vorher zugestimmt haben.
* Die Standardwerte von [Consent Mode v2](https://developers.google.com/tag-platform/security/guides/consent) verweigern jede Speicherung (`ad_storage`, `ad_user_data`, `ad_personalization`, `analytics_storage`), bevor der Container lädt. Ein Banner fragt nach Analyse-Cookies: *Annehmen* gewährt nur `analytics_storage`, die Einwilligung für Werbung bleibt verweigert. Der Browser merkt sich die Wahl 12 Monate lang, und *Cookie-Einstellungen* in der Fußzeile der Seite ändert sie.
* `rportd` sendet keine Content-Security-Policy, es gibt also keine zu ändern. Fügt Ihr Reverse Proxy eine hinzu, erlauben Sie auf den Seiten der Oberfläche `https://www.googletagmanager.com` (script, img, connect) sowie `https://*.google-analytics.com` und `https://*.analytics.google.com` (connect, img).

Die Tags selbst, etwa ein Google-Analytics-4-Tag, das `analytics_storage` voraussetzt, richten Sie im Tag-Manager-Container ein. Bei jedem öffentlichen Seitenaufruf, auch dem ersten, legt die Oberfläche ein Ereignis `procy_page_view` mit `page_path`, `page_location` und `page_title` in `dataLayer` ab.

Zwei weitere Ereignisse sind als Schlüsselereignisse gedacht. Sie werden nur nach *Annehmen* gesendet, mit denselben drei Seitenfeldern:

* `procy_sign_up`: Eine Registrierung war erfolgreich, auch wenn sie noch auf Freigabe wartet. `method` ist `google`, `microsoft`, `generic` (ein anderer Anbieter) oder `email`. Wer sich registriert hat, steht nie darin.
* `procy_generate_lead`: ein Klick auf die Kontaktadresse unter den Tarifen der Startseite. `lead_type` ist `sales`.
