---
title: "Procy: Fernzugriff und Fernwartung ohne VPN"
draft: false
source_hash: 40a664ca5bad42d86650a2490fe423f79187cfe8dfc335f6a84bc463ed239e2b
---

![Procy: der schlaue Waschbär gräbt einen sicheren Tunnel unter einer Firewall hindurch zu einem Server](/docs/images/procy-hero.svg)

Mit Procy greifen Sie aus der Ferne auf Ihre Server, Router und Arbeitsplatzrechner zu und verwalten sie, ohne VPN,
Jump-Hosts oder Portweiterleitungen. Ein kleiner Client (`rport`) auf jedem Gerät baut eine ausgehende Verbindung zum
Procy-Server (`rportd`) auf und hält sie offen. Über diese Verbindung sehen Sie Ihre gesamte Geräteflotte, führen Befehle
und Skripte aus, planen Aufgaben, öffnen SSH-, Remotedesktop- und Web-Tunnel direkt im Browser und bewahren gemeinsam
genutzte Geheimnisse in einem Tresor auf.

![So funktioniert Procy: Administratoren und Benutzer erreichen den Procy-Server über HTTPS; Clients in privaten Netzwerken bauen durch ihre Firewall eine ausgehende Verbindung zu ihm auf, und die Tunnel laufen über diese Verbindung](/docs/images/procy-principle.svg)

Jede Verbindung geht vom Gerät aus. Im Netzwerk des Geräts muss nichts eingehende Verbindungen annehmen. Benutzer
erreichen Geräte über ihre Anmeldung bei Procy, auf der Website oder mit dem Befehl [`procy`](/docs/api-and-cli/cli/),
ohne einen Port im Internet zu öffnen. Tunnel können auch zwei Geräte direkt verbinden, zum Beispiel Lagerterminals und
ihren ERP-Server an verschiedenen Standorten.

**Neu im Dezember 2026:** Verbindungen standardmäßig über Ihre Anmeldung, eine Einstellung für öffentliche Ports pro
Organisation, Tunnel zwischen Geräten und ein einziges `procy`-Programm für alle Systeme. Siehe [Neuigkeiten](/docs/whats-new/).

## Wählen Sie Ihren Weg {#choose-your-path}

**Gehostetes Procy.** Wir betreiben den Server für Sie auf [procy.sh](https://procy.sh). Registrieren Sie sich mit Google
oder Microsoft, starten Sie eine kostenlose Testphase, laden Sie Ihr Team ein und fügen Sie in wenigen Minuten Geräte hinzu.
{{< button relref="/hosted/getting-started" >}}Auf procy.sh loslegen{{< /button >}}

**Selbst gehostet.** Betreiben Sie denselben Open-Source-Server auf Ihrem eigenen Rechner, mit SQLite oder Postgres und bei
Bedarf auf mehreren Knoten.
{{< button relref="/self-hosting/quick-start" >}}Schnellstart für das Selbsthosting{{< /button >}}

Beide Varianten nutzen dieselbe Software. Die meisten Seiten gelten für beide. Seiten und Abschnitte, die nur für eine
Variante gelten, weisen am Anfang darauf hin.

## Was diese Dokumentation enthält {#whats-in-these-docs}

| Bereich | Inhalt |
| --- | --- |
| [Gehostetes Procy](/docs/hosted/) | Registrierung, Organisationen, Mitglieder, Berechtigungen, Abrechnung und die Firewall-Regeln für procy.sh. |
| [Geräte](/docs/devices/) | Client installieren und koppeln, wer ein Gerät erreichen kann, Gerätegruppen, Tags und Labels, Update-Status und Monitoring. |
| [Tunnel und Fernzugriff](/docs/remote-access/) | SSH-, RDP-, VNC- und Web-Tunnel, bei Bedarf oder dauerhaft, und die Browser-Proxys. |
| [Befehle und Automatisierung](/docs/automation/) | Befehle, Skripte und die Skriptbibliothek, Zeitpläne, Dateien senden und der Tresor. |
| [API und CLI](/docs/api-and-cli/) | API-Tokens und Authentifizierung, die REST-API und die Befehlszeile `procy`. |
| [Selbsthosting](/docs/self-hosting/) | Den eigenen Server installieren, absichern und skalieren: HTTPS, Postgres, Anmeldung mit Google oder Microsoft, 2FA. |

Die REST-API ist in der [API-Referenz](/docs/api/) beschrieben.

{{< hint type=note >}}
Die Programme, Pakete und Konfigurationsdateien tragen weiterhin die Namen von `rport`: `rportd` (Server), `rport` (Client),
`/etc/rport/rportd.conf` und `/etc/rport/rport.conf`.
{{< /hint >}}

## Hilfe und Feedback {#help-and-feedback}

- **Fehler und Funktionswünsche:** [Issue auf GitHub eröffnen](https://github.com/pohcee/procy-server/issues).
- **Fragen und Austausch:** Treten Sie dem [Procy-Discord](https://discord.gg/uyTU7WkCrx) bei.
- **Support für gehostetes Procy:** [support@procy.sh](mailto:support@procy.sh).
- **Sicherheitsmeldungen:** [security@procy.sh](mailto:security@procy.sh). Bitte eröffnen Sie dafür kein öffentliches Issue.

## Warum Procy? {#why-procy}

Jedes Projekt braucht ein Maskottchen, und unseres ist ein Waschbär: geschickt mit den Händen, nachts unterwegs und sehr
gut darin, an Orte zu gelangen, die er nie erreichen sollte. Genau das ist die Aufgabe eines Fernzugriffstunnels.

Der erste Namensvorschlag war **Cannie**. Er klingt wie *canny* (englisch für gewitzt), und genau das ist ein Waschbär;
außerdem klingt er wie *can*, die Mülltonne, die jeder Waschbär zu öffnen weiß. Leider hatte das halbe Internet dieselbe Idee.

Also griffen wir zum Lateinischen. Die Gattung des Waschbären heißt *Procyon*, und *callidus* bedeutet schlau oder geschickt:
***Procyon callidus***, der schlaue Waschbär. Als Zugabe ist Procyon auch der hellste Stern im *Kleinen Hund* (*Canis Minor*),
und so lebt ein wenig von Cannie am Nachthimmel weiter.

*Procyon callidus* ist ein Zungenbrecher, also wurde daraus **Procy** (gesprochen „PRO-ssi“). Es klingt sehr nach *Proxy*,
und für ein Werkzeug für Tunnel und Fernzugriff ist das unserer Meinung nach kein Fehler, sondern ein Feature.

## Lizenz und Danksagungen {#license-and-credits}

Procy ist Open Source unter der [GNU Affero General Public License v3.0](https://github.com/pohcee/procy-server/blob/main/LICENSE)
(AGPL-3.0-only). Wenn Sie eine geänderte Version als Netzwerkdienst betreiben, müssen Sie den Benutzern dieses Dienstes
ihren Quellcode anbieten.

Procy setzt die Open-Source-Projekte rport und OpenRPort fort. Deren Code wurde unter der MIT-Lizenz veröffentlicht und ist
unter seinen ursprünglichen Bedingungen enthalten. Der Lizenzhinweis steht in
[LICENSES/MIT-rport-openrport.txt](https://github.com/pohcee/procy-server/blob/main/LICENSES/MIT-rport-openrport.txt),
und die Datei [NOTICE](https://github.com/pohcee/procy-server/blob/main/NOTICE) enthält die Einzelheiten. Dank an
[jpillora/chisel](https://github.com/jpillora/chisel) für die Grundlagen der Tunnel.
