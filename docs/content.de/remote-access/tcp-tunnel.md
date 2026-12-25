---
title: "Eine Anwendung durch einen Tunnel"
weight: 12
slug: tcp-tunnel
source_hash: 1ab4ebe3f3cb7ba12ed6753d5b6a0c6e07d1c4726bdd42c4f906eecd667bc94f
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Tunnel zwischen Geräten sind neu. Testen Sie zuerst mit erfundenen Daten.
{{< /hint >}}

Dieses Beispiel verbindet die Terminals in einem Lager über einen [Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/) mit dem Server einer älteren Branchenanwendung, einem ERP, an einem anderen Standort. Die Terminals bekommen lediglich eine neue Adresse für den Server. Dieselben Schritte passen zu jeder Anwendung, die über TCP mit ihrem Server spricht: ein Programm und seine Datenbank, eine Maschine und ihre Steuerung, eine Anwendung und ihr Lizenzserver. Diese Seite behandelt, worauf Sie bei einer solchen Anwendung achten sollten; die allgemeine Seite enthält die Einrichtungsschritte.

Ein Tunnel überträgt jedes TCP-Protokoll unverändert. Die Anwendung und ihr Server müssen nichts von Procy wissen, und Procy muss ihr Protokoll nicht kennen.

Procy-Server leiten diesen Datenverkehr verschlüsselt weiter und sehen seinen Inhalt nicht. Die beiden anderen Teile des Wegs verschlüsselt Procy nicht: von den Terminals zum Eingangsgerät und vom Ausgangsgerät zum Server. Viele ältere Protokolle sind dort nicht verschlüsselt.

{{< hint type=important >}}
**Sensible Daten bei gehostetem Procy:** Prüfen Sie die Vorschriften, die für Ihre Daten gelten, bevor Sie welche senden.
{{< /hint >}}

## Wo die beiden Geräte stehen {#where-to-put-the-two-devices}

* **Ausgangsgerät: der Server der Anwendung selbst**, mit dem Ziel `127.0.0.1:11112` (verwenden Sie den Port Ihres Servers). Der unverschlüsselte Teil bleibt dann auf diesem Server.
* **Eingangsgerät: am selben Switch oder im selben VLAN wie die Terminals.** Auf den Terminals läuft kein Procy-Client, daher übernimmt das ein kleiner Computer daneben.

## Wie viele Tunnel Sie brauchen {#how-many-tunnels-you-need}

{{< anchor "how-many-doors-you-need" >}}

Ein Tunnel führt in eine Richtung: Von seinem Ziel aus können keine Verbindungen zurück zu den Rechnern im LAN geöffnet werden.

| Was die Anwendung tut | Tunnel |
| --- | --- |
| Die Terminals öffnen jede Verbindung zum Server | einer, von den Terminals zum Server |
| Der Server öffnet auch Verbindungen ins Lager, zum Beispiel um Etiketten zu drucken | zwei: ein zweiter Tunnel führt zurück |

Ein Protokoll, das während des Betriebs neue Ports aushandelt und sich dann mit ihnen verbindet, braucht für jeden solchen Port einen Tunnel. Bei vielen Anwendungen lassen sich diese Ports auf feste Nummern einstellen.

## Den Weg zum Server einrichten {#set-up-the-way-to-the-server}

1. [Richten Sie einen Tunnel zwischen Geräten ein](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices):

   | Einstellung | Beispiel |
   | --- | --- |
   | Eingangsgerät, lauscht auf | `warehouse-gateway`, `192.0.2.20:11112` |
   | Erlaubte Quellen | die Terminals, `192.0.2.0/28` |
   | Ausgangsgerät | `erp-gateway` |
   | Ziel | `127.0.0.1:11112` |

2. Ändern Sie auf den Terminals den **Host** des Servers in `192.0.2.20` und seinen **Port** in `11112`. Alles andere, etwa Benutzernamen und die eigenen Einstellungen der Anwendung, läuft unverändert durch.
3. Prüfen Sie auf dem Server, ob er seine Clients anhand ihrer IP-Adresse unterscheidet, zum Beispiel in einer Zulassungsliste oder mit einer Lizenz pro Adresse. Er sieht jetzt für jedes Terminal die **Adresse des Ausgangsgeräts**, oder `127.0.0.1`, wenn das Ausgangsgerät der Server selbst ist. Passen Sie bei Bedarf die Einstellungen des Servers an. Mehrere Terminals hinter einem Tunnel haben alle diese Adresse, und nur das, was sie senden, unterscheidet sie.
4. Führen Sie den eigenen Verbindungstest der Anwendung aus und arbeiten Sie dann mit erfundenen Daten.

Um nur den Port von einem Windows-Rechner unter den erlaubten Quellen aus zu testen:

```powershell
Test-NetConnection 192.0.2.20 -Port 11112
```

Das zeigt, dass das Eingangsgerät antwortet, nicht dass der Server antwortet. Sehen Sie sich die Verbindung in der [Tunnelaktivität](/docs/remote-access/tunnel-activity/) an: `allowed` bedeutet, dass das Ausgangsgerät den Server erreicht hat.

## Den Rückweg hinzufügen {#add-the-way-back}

Legen Sie einen zweiten Tunnel in die andere Richtung an, hier damit der Server auf einen Etikettendrucker im Lager drucken kann. Das Eingangsgerät ist jetzt das beim Server:

| Einstellung | Beispiel |
| --- | --- |
| Eingangsgerät, lauscht auf | `erp-gateway`, `127.0.0.1:11113` |
| Erlaubte Quellen | `127.0.0.1` |
| Ausgangsgerät | `warehouse-gateway` |
| Ziel | der Etikettendrucker, `192.0.2.40:515` |

`127.0.0.1` ist richtig, wenn `erp-gateway` der Server selbst ist. Andernfalls lauschen Sie auf der LAN-Adresse dieses Geräts und erlauben die Adresse des Servers.

Stellen Sie auf dem Server den Host des Druckers auf `127.0.0.1` und seinen Port auf `11113` ein. Auch hier verschlüsselt Procy den Teil vom Ausgangsgerät `warehouse-gateway` zum Drucker nicht.

Jedes Gerät ist jetzt Eingangsgerät des einen und Ausgangsgerät des anderen Tunnels. Seine `rport.conf` enthält beide Teile. Auf `erp-gateway`:

```toml
[[doors.exit]]
  # Tunnel Lager zum ERP, vom Eingangsgerät warehouse-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of warehouse-gateway>']

[[doors.entry]]
  # Tunnel ERP zum Etikettendrucker, zum Ausgangsgerät warehouse-gateway
  listen = '127.0.0.1:11113'
  target = '192.0.2.40:515'
  exit_key = 'SHA256:<key of warehouse-gateway>'
  sources = ['127.0.0.1/32']
```

Ein Client der Version 0.33.0 braucht darüber außerdem den [Abschnitt `[doors]`](/docs/remote-access/tunnels-between-devices/#clients-of-version-0330).

Starten Sie beide Clients neu und prüfen Sie, ob beide Tunnel `listening` sind.

## Was zu erwarten ist {#what-to-expect}

* **Eine offene Verbindung endet, wenn sich eines der beiden Geräte neu mit Procy verbindet.** Bei gehostetem Procy ist damit mindestens einmal täglich zu rechnen. Ob unterbrochene Arbeit erneut gesendet wird, hängt von der Anwendung ab; prüfen Sie daher, ob sie sich neu verbindet und ob das, was sie sendet, vollständig ankommt.
* **Es gibt noch kein Failover.** Machen Sie einen Tunnel nicht zum einzigen Weg für dringende Arbeit.
* **Eine Firewall auf dem Eingangsgerät** muss die Terminals hereinlassen, nur auf dem Port des Tunnels. Siehe [Das Eingangsgerät lauschen lassen](/docs/remote-access/tunnels-between-devices/#5-let-the-entry-device-listen). Das Ausgangsgerät braucht keinen offenen Port.
* **Ein Port unter 1024 auf einem Linux-Eingangsgerät**, zum Beispiel wenn die Terminals nur den Standardport des Protokolls verwenden können, erfordert [einen weiteren Schritt](/docs/remote-access/tunnels-between-devices/#5-let-the-entry-device-listen). Oder lassen Sie den Tunnel auf einem höheren Port lauschen: Sein Port muss nicht der Port des Servers sein.

Wenn eine Verbindung fehlschlägt, siehe [Wenn eine Verbindung fehlschlägt](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails). Erscheint die Verbindung in der [Tunnelaktivität](/docs/remote-access/tunnel-activity/) als `allowed`, weist der Server die Anwendung aber ab, prüfen Sie die Einstellungen des Servers für die Adresse des Absenders.
