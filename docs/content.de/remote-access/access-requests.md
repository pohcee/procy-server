---
title: "Zugriffsanfragen: Fernzugriff nur nach Genehmigung"
weight: 13
slug: access-requests
source_hash: a92503241853b4ccdab5af53b17a5666f65b6048c8002ba5260f56ec17419a4c
---
{{< toc >}}

Mit Zugriffsanfragen entscheidet ein Standort, wann jemand seine Geräte erreichen darf. Schalten Sie sie für eine [Gerätegruppe](/docs/devices/client-groups/) ein (in der API eine Client-Gruppe) und benennen Sie die Benutzergruppe, deren Mitglieder genehmigen. Von da an erreichen Personen, die keine Administratoren sind, diese Geräte nur, solange jemand aus dieser Gruppe eine Anfrage genehmigt hat: für eine festgelegte Zeit, aus einem angegebenen Grund und mit jedem Schritt im Audit-Protokoll.

Das eignet sich für Geräte, die ein Hersteller oder ein Supportteam wartet, die aber dem Standort gehören, zum Beispiel Maschinen in einer Fabrik oder einer Bankfiliale: Der Hersteller behält sein Konto und seine üblichen Rechte, und der Standort behält das Sagen darüber, wann er sie nutzt.

## Für eine Gerätegruppe einschalten {#turn-it-on-for-a-client-group}

Administratoren öffnen **Einstellungen → Gerätegruppen**, bearbeiten eine Gruppe und setzen **Genehmigung nötig** mit:

- **Genehmiger**: die Benutzergruppe, deren Mitglieder über Anfragen entscheiden. Administratoren können immer ebenfalls entscheiden. Bleibt das Feld leer, entscheiden nur Administratoren.
- **Längste Genehmigung**: die längste Zeit, die eine Genehmigung gewähren darf, von 5 Minuten bis 7 Tage (4 Stunden, sofern Sie es nicht ändern).
- **Nur aufgezeichnete Sitzungen** (optional): Genehmigungen für die Geräte der Gruppe erlauben ein aufgezeichnetes Terminal im Browser, einen aufgezeichneten Remotedesktop auf der Website oder beides, und sonst nichts. Siehe [Nur aufgezeichnetes Terminal](#recorded-terminal-only) und [Nur aufgezeichneter Remotedesktop](#recorded-remote-desktop-only).

Gruppen ohne diese Einstellung verhalten sich genau wie bisher. Ein Gerät in mehreren Gruppen mit der Einstellung braucht nur einmal eine Genehmigung; es gilt die kürzeste längste Genehmigung dieser Gruppen, und nur jemand, der in der Genehmigergruppe jeder dieser Gruppen ist (oder ein Administrator), darf entscheiden. Nur diese Personen erhalten die E-Mail.

Nur Administratoren sehen, wer die Genehmiger einer Gruppe sind und wer die Einstellung gesetzt hat; andere sehen, welche Gruppen eine Genehmigung brauchen und für wie lange höchstens.

### Die Gruppe an etwas festmachen, das das Gerät nicht ändern kann {#match-the-group-on-something-the-device-cant-change}

Gerätegruppen ordnen Geräte nach dem zu, was die Geräte über sich selbst melden (Name, Hostname, Betriebssystem, Adressen, Client-Version), oder nach dem, was Procy verwaltet (Client-ID, Gerätezugangsdaten, Tags und Labels). Zugriff auf das ganze Gerät (eine Shell, Befehle, eine Genehmigung für SSH oder Remotedesktop) erlaubt es, zu ändern, was ein Gerät meldet, zum Beispiel seinen Hostnamen. Tags und Labels werden [von Procy verwaltet](/docs/devices/attributes/): Die Attributdatei des Geräts setzt sie nur bei seiner ersten Verbindung, und spätere Änderungen daran bewirken nichts. Für eine Gruppe, die eine Genehmigung braucht, **ordnen Sie nach Client-IDs, Gerätezugangsdaten, Tags oder Labels zu**, nicht nach Name, Hostname, Betriebssystem, Adressen oder Version. Der Gerätegruppen-Editor warnt, wenn eine Gruppe, die eine Genehmigung braucht, nur nach dem zuordnet, was Geräte melden.

Procy lässt nicht zu, dass eine solche Änderung ein Gerät aus der Gruppe nimmt. Sobald ein Gerät einer Gruppe zugeordnet war, die eine Genehmigung braucht, braucht es weiterhin eine Genehmigung nach der Einstellung dieser Gruppe, auch wenn das, was es meldet, nicht mehr passt, bis ein Administrator es freigibt. Das gilt über Neuverbindungen, Serverneustarts und Knoten hinweg, für ein Gerät, das bei der Änderung offline war, und für ein Gerät, das gelöscht wird und mit derselben Client-ID zurückkommt. Der Server hält fest, welchen Gruppen ein Gerät entspricht, wenn es sich verbindet, bevor er einen öffentlichen Port öffnet, und jede Minute, sodass auch ein Gerät festgehalten wird, das zwischen zwei dieser Prüfungen in eine Gruppe eintritt und sie wieder verlässt.

Auch die Zugangsdaten des Geräts (seine Client-Authentifizierungs-ID) halten fest. Jemand mit root auf einem festgehaltenen Gerät könnte den Client unter einer neuen Client-ID mit denselben Zugangsdaten starten, als ein Gerät, das keiner Gruppe entspricht, und ein unter einer neuen Client-ID neu installiertes Gerät meldet sich auf dieselbe Weise an. Ein später hinzugefügtes Gerät mit den Zugangsdaten eines Geräts dieser Gruppe wird festgehalten, bis ein Administrator es freigibt: jede Client-ID, die sich zum ersten Mal mit diesen Zugangsdaten anmeldet, nachdem das Gerät Mitglied wurde, ab ihrer ersten Prüfung. Zugangsdaten, die beim Beitritt des Geräts bereits von anderen Geräten verwendet wurden, halten niemanden fest: Procy kann diese Geräte nicht auseinanderhalten. Geben Sie jedem Gerät in einer Gruppe, die eine Genehmigung braucht, eigene Zugangsdaten. **Gerät hinzufügen** auf der Website tut das: Es erstellt für jedes Gerät neue Zugangsdaten. Zugangsdaten werden geteilt, wenn Sie mit vorhandenen installieren (**Installieren** bei Zugangsdaten unter „Gerätezugangsdaten“), das einzelne `auth =` der Serverkonfiguration verwenden (siehe [Client-Authentifizierung](/docs/self-hosting/client-authentication/)) oder viele Geräte per Skript mit denselben Zugangsdaten installieren. Der Gerätegruppen-Editor erinnert Sie daran, wenn Sie die Genehmigung einschalten. Mehrere über dieselben Zugangsdaten festgehaltene Geräte können im Gerätegruppen-Editor gemeinsam freigegeben werden.

Jede Minute sucht der Server nach Geräten, die einer Gruppe, in der sie festgehalten werden, nicht mehr entsprechen oder die über Zugangsdaten festgehalten werden. Er hält jedes im Audit-Protokoll fest (`client.access_request` `hold`, höchstens 10 Einträge pro Tag, Gerät und Gruppe, für ein Gerät, das ständig hin- und herwechselt) und benachrichtigt die Administratoren per E-Mail: eine E-Mail pro Prüfung mit der Liste der Geräte, und jedes Gerät und jede Gruppe höchstens einmal täglich. Administratoren sehen solche Geräte im Gerätegruppen-Editor und auf der Karte **Zugriff** des Geräts („Passt nicht mehr zur Gruppe und braucht weiterhin Genehmigung“), mit **Freigeben**: Danach braucht das Gerät eine Genehmigung unter der Gruppe nur noch, solange es ihr entspricht. Die Freigabe wird als `release` festgehalten. Ein Gerät, das der Gruppe wieder entspricht, braucht keine Freigabe.

Was Administratoren selbst ändern, wirkt sofort, ohne Freigabe, überall dort, wo Procy es von einer Änderung durch das Gerät unterscheiden kann:

- **Bearbeiten der Regeln der Gruppe**: Ein Gerät, das den alten Regeln entsprach und den neuen nicht entspricht, verlässt die Gruppe. Ein Gerät, das den alten Regeln schon von sich aus nicht mehr entsprach, bleibt festgehalten;
- **Tags und Labels, die ein Administrator auf der Website oder über die API ändert**: Das Gerät verlässt die Gruppen, denen es vor der Änderung entsprach und danach nicht mehr entspricht;
- **Ausschalten der Einstellung oder Löschen der Gruppe**: Jedes Gerät verlässt sie. Wird sie wieder eingeschaltet, beginnt sie mit den Geräten, die dann passen.

Beide Bearbeitungen halten die Geräte, die sie freigeben, im Audit-Protokoll als `release` fest. Alles andere, was dazu führt, dass ein Gerät nicht mehr passt, etwa ein neuer Name, Hostname oder eine neue Adresse, zählt als Änderung durch das Gerät.

Über Procy selbst kann jemand, der kein Administrator ist, die Tags oder Labels eines Geräts nicht so ändern, dass es eine Gruppe verlässt, die eine Genehmigung braucht: Der Server lehnt die Änderung ab. Die eigene Liste der Benutzergruppen des Geräts, seine Gerätezugangsdaten, Gerätegruppen und das Verschieben eines Geräts in eine andere Organisation sind Administratoren vorbehalten.

Eine Gruppe, die nach dem Verbindungsstatus zuordnet, braucht für ihre Geräte auch dann eine Genehmigung, wenn sie offline sind. Zugriffsanfragen richten sich nicht nach dem Verbindungsstatus, daher umfasst eine Gruppe, deren einzige Regel der Verbindungsstatus ist, jedes Gerät der Organisation: Der Gerätegruppen-Editor warnt davor.

Auf einem Server mit mehreren Knoten aktualisieren Sie jeden Knoten und erteilen der Geräterolle ihr neues Recht mit `rportd migrate --grant-device-to` (siehe [Postgres](/docs/self-hosting/postgres/#upgrades)), bevor Sie die Einstellung einschalten: Bis dahin weigert sich der Server, sie zu speichern, weil ein Knoten, der sie nicht lesen kann, sie auch nicht prüfen würde. Der Server erfährt innerhalb etwa einer Minute, dass der letzte Knoten aktualisiert wurde; Knoten eines früheren Release prüfen weder Genehmigungen noch halten sie fest, welchen Gruppen Geräte entsprechen.

Geräteprozesse bedienen die Geräte aller Organisationen, daher nimmt das Recht der Geräterolle die Organisation als Argument: Es liest, welche Client-Gruppen einer Organisation eine Genehmigung brauchen und ob ein Gerät festgehalten wird, und hält fest, dass ein Gerät einer solchen Gruppe entspricht. Es liest nie Anfragen oder Genehmigungen, beendet keine Mitgliedschaft und gibt kein Gerät frei. Ein übernommener Geräteprozess könnte höchstens bewirken, dass Geräte einer anderen Organisation eine Genehmigung brauchen, bis ein Administrator sie freigibt.

## Was eine Genehmigung braucht {#what-needs-an-approval}

Für eine Person, die kein Administrator ist, prüft der Server auf einem Gerät, das eine Genehmigung braucht, vor jedem der folgenden Schritte, ob eine laufende Genehmigung vorliegt:

- Fernsitzungen im Browser (Terminal, Remotedesktop, VNC), Laufwerke und der Dateibereich;
- `procy connect` und alles, was darauf aufbaut (`procy ssh`, `procy scp`, `procy rdp`, `procy forward`, `procy mount`);
- Befehle, Skripte und Bibliothekseinträge, die auf dem Gerät ausgeführt werden, und Datei-Uploads dorthin;
- die Tunneleinstellungen des Geräts und andere Aktionen auf dem Gerät;
- die im Vault für das Gerät gespeicherten Werte (seine Passwörter): Eine Person, die kein Administrator ist, sieht, ändert oder ergänzt sie nur mit einer Genehmigung für das ganze Gerät. Werte, die zu keinem Gerät gehören, und die anderer Geräte verhalten sich wie bisher. Solange irgendeine Client-Gruppe der Organisation eine Genehmigung braucht, sind die Werte, die für ein nicht mehr existierendes Gerät gespeichert sind, Administratoren vorbehalten, sofern das Gerät in einer Gruppe festgehalten wurde oder eine Anfrage hatte; die anderer Geräte verhalten sich wie bisher.

Personen sehen das Gerät weiterhin in ihrer Liste und seine Details, damit sie Zugriff anfragen können. Sonst ändert sich für sie nichts: Eine Genehmigung öffnet nur, was ihre üblichen Rechte und ihr Gerätezugriff ohnehin erlauben; sie fügt nie Rechte hinzu.

Eine Genehmigung für einen Dienst erlaubt es, sich bei diesem Dienst anzumelden, auch mit einem für das Gerät gespeicherten Passwort, aber nicht, ein Passwort zu speichern oder einen Hostschlüssel für das Gerät zu akzeptieren: Dafür ist eine Genehmigung für das ganze Gerät nötig. Das gilt auch für den ersten Hostschlüssel (oder das erste Remotedesktop-Zertifikat), den Procy für einen Dienst sieht: Eine Genehmigung für einen Dienst kann ihm nicht vertrauen, daher hält die Sitzung an und meldet das. Lassen Sie einen Administrator sich zuerst einmal mit dem Gerät verbinden, damit Procy den Schlüssel kennt, oder fragen Sie das ganze Gerät an. Eine Genehmigung für SSH oder Remotedesktop ist faktisch Zugriff auf das ganze Gerät, da sie eine Shell oder einen Desktop auf dem Gerät gibt.

Manches kann keine Genehmigung prüfen und wird daher auf Geräten, die eine brauchen, abgelehnt:

- **Öffentliche Tunnel** (ein Port auf dem Server, offen für jeden in seiner ACL, angemeldet oder nicht) sind für diese Geräte ausgeschaltet, für alle, Administratoren eingeschlossen, ebenso die Tunnel, die die eigene Konfiguration eines Geräts anfordert. Das Einschalten der Einstellung schließt die bereits offenen (die Antwort listet sie auf), und der Server schließt alle, die sich später öffnen, innerhalb einer Minute, zum Beispiel wenn ein Gerät der Gruppe beitritt. Jeder steht im Audit-Protokoll als `client.tunnel` `delete` mit dem Grund `access_requests`. Verwenden Sie stattdessen `procy forward` oder `procy connect`, die die Genehmigung bei jeder Verbindung prüfen.
- **Zeitpläne**, die von Personen angelegt wurden, die keine Administratoren sind, können diese Geräte nicht als Ziel haben, und ein Zeitplan, der eines erreicht, wird zum Ausführungszeitpunkt abgelehnt und hält den Grund fest.

[Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/), die Administratoren einrichten, funktionieren weiter: Sie sind eine dauerhafte Verbindung zwischen zwei Geräten, keine Nutzung durch eine Person. Wer jedoch den Eingang eines Tunnels erreicht, erreicht den Dienst hinter einem Gerät, das eine Genehmigung braucht, ohne zu fragen. Das Einschalten der Einstellung listet solche Tunnel auf (`doors_into_devices`), und Procy warnt bei ihnen und wenn Sie einen neuen anlegen. Überprüfen Sie sie. Ein Tunnel mit [Failover](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices) wird aufgeführt, wenn eines seiner Ausgangsgeräte eine Genehmigung braucht, auch ein weiteres (`exit_client_ids`).

Administratoren behalten den Zugriff ohne Anfrage, abgesehen von öffentlichen Tunneln.

## Nur aufgezeichnetes Terminal {#recorded-terminal-only}

Eine Genehmigung kann **nur für ein aufgezeichnetes Terminal** gelten. Damit darf die Person das Terminal des Geräts im Browser öffnen und sonst nichts auf dem Gerät: kein Dateibereich, keine Befehle, Skripte, Bibliothekseinträge, Zeitpläne, Uploads, Laufwerke, kein Remotedesktop oder VNC, kein `procy connect` (auch kein `procy ssh`, `procy scp`, `procy forward`, `procy mount`), keine Tunnel, keine Vault-Werte des Geräts, kein Ansehen oder Speichern eines Passworts, kein Vertrauen in einen neuen Hostschlüssel und nicht das Skript, das einen SSH-Schlüssel hinzufügt. Das Terminal kann sich mit einem für das Gerät gespeicherten Passwort anmelden, ohne es anzuzeigen, oder mit dem eigenen SSH-Schlüssel der Person, wie jedes Terminal. Eine Genehmigung für das ganze Gerät lässt das aufgezeichnete Terminal jeden SSH-Server erreichen, den das Gerät erreicht und dessen Hostschlüssel ein Administrator für dieses Gerät bereits als vertrauenswürdig eingestuft hat; eine für einen SSH-Server nur diesen Server.

Das Terminal wird immer [aufgezeichnet](/docs/remote-access/session-recording/), unabhängig von der Aufzeichnungseinstellung der Organisation, auch wenn sie auf **Aus** steht. Kann die Aufzeichnung nicht starten (der Vault ist gesperrt, der Platz für Aufzeichnungen ist voll, ihr Speicher antwortet nicht), startet das Terminal nicht; stoppt die Aufzeichnung, endet das Terminal. Eine Aufzeichnung behält die ID der Genehmigung, und die Seite der Anfrage verlinkt auf ihre Aufzeichnungen, für diejenigen, die sie wiedergeben dürfen.

Fragen Sie es auf der Geräteseite an (**Zugriff anfragen**, dann **Nur aufgezeichnetes Terminal**), für das ganze Gerät oder für einen SSH-Server. Ein Genehmiger, der eine Anfrage für das ganze Gerät erhält, darf sie als nur aufgezeichnetes Terminal genehmigen; nie umgekehrt. Eine Gerätegruppe kann es vorschreiben (**Nur aufgezeichnetes Terminal** in ihrer Einstellung): Dann gilt jede Anfrage für ihre Geräte einem aufgezeichneten Terminal. Anfragen für das Gerät, die auf seinen Geräten warten oder laufen, werden beim Speichern der Einstellung in aufgezeichnete Terminals umgeschrieben, und innerhalb einer Minute bei einem Gerät, das der Gruppe später beitritt; jede steht im Audit-Protokoll als `narrow`, durch `(procy-server)`, und die Person sieht es auf der Geräteseite. Das Ausschalten der Einstellung erweitert sie nicht wieder: Die Personen fragen erneut an. Ein Gerät in mehreren Gruppen braucht es, wenn eine davon es vorschreibt.

Wer eine Genehmigung für das Gerät und eine für ein aufgezeichnetes Terminal hat, bekommt die weiter gefasste, außer eine Gruppe schreibt aufgezeichnete Terminals vor. Endet die weiter gefasste Genehmigung und bleibt nur die für das aufgezeichnete Terminal, endet ein unter der weiter gefassten geöffnetes Terminal (es wurde nicht aufgezeichnet); öffnen Sie ein neues.

Seien Sie sich bewusst, was dies leistet und was nicht. Es beschränkt die Zugänge über Procy auf ein aufgezeichnetes Terminal. Eine Aufzeichnung zeigt den Bildschirm, nicht alles, was getan wird: Wer eine Shell auf dem Gerät hat, kann andere Programme starten, Dinge vom Bildschirm fernhalten oder vom Gerät aus einen eigenen Zugang öffnen, den Procy nicht sieht. Das Terminal im Browser läuft über den Procy-Server, der sieht, was es anzeigt: So wird es aufgezeichnet. Administratoren behalten ihren Zugriff ohne Anfrage, wie überall auf dieser Seite.

Auf einem Server mit mehreren Knoten können Genehmigungen für ein aufgezeichnetes Terminal und Gruppen, die sie vorschreiben, erst verwendet werden, wenn jeder Knoten dieses Release ausführt: Bis dahin antwortet der Server mit `409` (`ERR_CODE_NODES_UPDATING`), wie bei der Einstellung selbst. Ein Knoten eines früheren Release liest eine Genehmigung für ein aufgezeichnetes Terminal als überhaupt keine Genehmigung, auch eine, die umgeschrieben wurde, weil eine Gruppe es vorschreibt, sodass ein Zurückgehen eine Genehmigung nie erweitert. Ein früheres Release kennt die Einstellung selbst nicht: Dort gelten neue Anfragen für das Gerät wieder dem ganzen Gerät. Genehmigungen für ein aufgezeichnetes Terminal bleiben in einer Postgres-Datenbank, wo ein früheres Release sie als nichts liest; das SQLite-Downgrade löscht sie.

## Nur aufgezeichneter Remotedesktop {#recorded-remote-desktop-only}

Eine Genehmigung kann **nur für einen aufgezeichneten Remotedesktop** gelten: Die Person darf den [Remotedesktop](/docs/remote-access/remote-desktop/) des Geräts auf der Website öffnen, aufgezeichnet, und sonst nichts auf dem Gerät. Ausgeschlossen sind damit, wie bei einem aufgezeichneten Terminal, das Terminal, Dateien, Befehle, Skripte, Zeitpläne, Uploads, Laufwerke, Vault-Werte, Tunnel, `procy connect`, `procy rdp` und `procy forward`: Diese Verbindungen sind bis zum Gerät verschlüsselt, daher kann Procy sie nicht aufzeichnen. Auch VNC wird nicht aufgezeichnet: Es wird mit einer entsprechenden Meldung abgelehnt. Die Zwischenablage ist in beide Richtungen aus, weil sie nicht aufgezeichnet wird: Nichts wird auf den Desktop kopiert oder von dort eingefügt. Ton funktioniert und wird nicht aufgezeichnet; Laufwerke und Drucken sind aus. Der Desktop kann sich mit einem für das Gerät gespeicherten Passwort anmelden, ohne es anzuzeigen, oder mit einem, das die Person eingibt; das Vertrauen in ein neues Zertifikat bleibt einem Administrator überlassen.

Der Desktop wird immer [aufgezeichnet](/docs/remote-access/session-recording/#remote-desktops), unabhängig von der Einstellung der Organisation, auch wenn sie auf **Aus** steht. Kann die Aufzeichnung nicht starten (der Server hat keinen Ort für Desktop-Aufzeichnungen, der Vault ist gesperrt, der Platz für Aufzeichnungen ist voll), öffnet sich der Desktop nicht, und die Person erfährt vor der Anmeldung den Grund; stoppt die Aufzeichnung, endet der Desktop. Er endet auch, wenn die Genehmigung endet.

Eine Genehmigung für **aufgezeichnete Sitzungen** erlaubt beides: ein aufgezeichnetes Terminal und einen aufgezeichneten Remotedesktop. Fragen Sie sie als **Nur aufgezeichnetes Terminal und Desktop** an. Zwei Genehmigungen unterschiedlicher Art für dasselbe Gerät ergeben zusammen nicht mehr als jede einzeln: Ein aufgezeichnetes Terminal und ein aufgezeichneter Desktop erlauben genau diese beiden und nie einen Tunnel.

Eine Gerätegruppe erlaubt **aufgezeichnete Terminals**, **aufgezeichnete Remotedesktops** oder **beides** (ihre Einstellung **Nur aufgezeichnete Sitzungen**). Dann gilt eine Anfrage für ihre Geräte dieser Art oder einem Teil davon. Eine Genehmigung für das Gerät zählt als eine dieser Art, und Anfragen für das Gerät, die warten oder laufen, werden darauf umgeschrieben, wie bei aufgezeichneten Terminals. Ein Gerät in mehreren Gruppen bekommt, was alle zusammen erlauben: Eine Gruppe mit aufgezeichneten Terminals und eine mit aufgezeichneten Desktops erlauben zusammen nichts, und die Geräteseite weist darauf hin. Wo die Gruppen eines Geräts kein aufgezeichnetes Terminal erlauben, enden Genehmigungen für ein aufgezeichnetes Terminal dafür, und ihre Anfragen werden zurückgezogen. Gruppen, die vor diesem Release aufgezeichnete Terminals vorschrieben, schreiben weiterhin aufgezeichnete Terminals vor.

Aufgezeichnete Desktops und Sitzungen können nur dort gewählt werden, wo sie jetzt funktionieren können: Der Server öffnet Remotedesktops, zeichnet sie auf (die Desktop-Aufzeichnung ist in seiner Konfiguration nicht ausgeschaltet), hat einen funktionierenden Ort für ihre Aufbewahrung, den jeder Knoten teilt, und jeder Knoten führt dieses Release aus. Andernfalls ist die Auswahl ausgegraut, mit dem Grund, und die API antwortet mit `409` (`desktop_recording_unavailable`). KI-Agenten erhalten durch keine Genehmigung für Aufzeichnungen etwas.

Ein Knoten der Version 0.37 oder älter liest Genehmigungen für einen aufgezeichneten Desktop oder für aufgezeichnete Sitzungen als überhaupt keine Genehmigung und eine Gruppe mit aufgezeichneten Desktops oder beidem als eine nur mit aufgezeichneten Terminals. Zum Zurückgehen siehe [Postgres](/docs/self-hosting/postgres/#going-back-from-038-to-037) und [SQLite](/docs/self-hosting/quick-start/#going-back-from-038-to-037).

## Zugriff anfragen {#ask-for-access}

Auf der Geräteseite fragt **Zugriff anfragen** das ganze Gerät oder einen Dienst darauf an (einen Host und Port, etwa den Remotedesktop-Port) oder ein aufgezeichnetes Terminal, einen aufgezeichneten Remotedesktop oder beides, für eine Zeit bis zur längsten Genehmigung, mit einem Grund. Die Genehmiger erhalten eine E-Mail, sofern der Server E-Mails senden kann (der Abschnitt `[smtp]` der Serverkonfiguration, siehe [E-Mail- und 2FA-Nachrichten](/docs/self-hosting/2fa-messaging/)), und die Anfrage erscheint auf ihrer Seite **Zugriffsanfragen**.

Eine offene Anfrage pro Gerät und Dienst gleichzeitig, höchstens 10, die auf eine Entscheidung warten, und 30 pro Tag und Person. Eine Anfrage, über die innerhalb von 24 Stunden niemand entscheidet, verfällt. Der Host des Dienstes muss ein Hostname oder eine IP-Adresse sein. Schreiben Sie einen Hostnamen mit Zeichen außerhalb von ASCII in seiner Punycode-Form (`xn--…`), wie DNS ihn führt. Die E-Mail enthält den Grund nicht: Genehmiger lesen ihn in Procy.

## Genehmigen oder ablehnen {#approve-or-deny}

Genehmiger öffnen die Anfrage in Procy im Browser, angemeldet, und genehmigen oder lehnen sie ab. Die E-Mail verlinkt nur auf die Anfrage; sie kann selbst nichts genehmigen, ebenso wenig ein API-Token, ein mit der Anfrage gesendetes Passwort oder eine `procy login`-Sitzung: Für eine Entscheidung muss immer jemand auf der Website angemeldet sein. (Sitzungen von vor diesem Release müssen sich eventuell neu anmelden.) Ein Genehmiger kann weniger Zeit gewähren als angefragt, eine Anfrage für das Gerät nur als aufgezeichnetes Terminal oder aufgezeichneten Desktop genehmigen (und eine für aufgezeichnete Sitzungen als eines der beiden) und einen Kommentar hinzufügen, den die anfragende Person sieht. Niemand kann seine eigene Anfrage genehmigen.

Die Genehmigung läuft ab dem Moment, in dem sie erteilt wird. Ist die anfragende Person bis dahin kein Benutzer mehr oder hat sie über ihre Gruppen keinen Zugriff mehr auf das Gerät, kann die Anfrage nicht genehmigt werden. Wird jemand später entfernt, endet sein Zugriff sofort, mit oder ohne Genehmigung.

## Wann sie endet {#when-it-ends}

Eine Genehmigung endet:

- **zu ihrem Endzeitpunkt**: Sitzungen und `procy connect`-Verbindungen, die sie geöffnet hat, schließen sich in diesem Moment, auf welchem Knoten sie auch laufen. Die Zeit wird von der Datenbank geführt, sodass sie auch gilt, wenn ein Knoten neu startet oder seine Uhr etwas abweicht;
- **wenn ein Genehmiger sie widerruft oder die anfragende Person sie vorzeitig beendet**: Offene Sitzungen schließen sich innerhalb einer halben Minute;
- **wenn die Person auf anderem Weg den Zugriff verliert**, wie bisher;
- **wenn der Benutzer gelöscht oder umbenannt wird oder das Gerät gelöscht oder in eine andere Organisation verschoben wird**: Ihre Anfragen werden zurückgezogen und Genehmigungen beendet, damit ein neuer Benutzer mit demselben Namen oder ein Gerät mit derselben ID ohne beginnt. Der Server prüft außerdem jede Minute auf Anfragen und Genehmigungen für Geräte, die nicht mehr existieren, zum Beispiel weil sie gelöscht wurden, während ein Knoten ausgefallen war, und beendet sie: nur wenn die Datenbank bei zwei mindestens eine Minute auseinanderliegenden Prüfungen meldet, dass das Gerät nicht existiert. Eine fehlgeschlagene Prüfung beendet nichts.

Kann der Server eine Genehmigung zu ihrem Endzeitpunkt nicht prüfen (die Datenbank antwortet nicht), endet die Sitzung oder Verbindung: Sie wird nicht aufgrund einer Prüfung offen gehalten, die keine Aussage treffen kann.

Ein Befehl oder Skript, das während der Genehmigung gestartet wurde, wird nicht abgebrochen; es läuft bis zu seinem eigenen Timeout.

## Wenn die Einstellung nicht gelesen werden kann {#when-the-setting-cant-be-read}

Jede Prüfung liest die Gruppeneinstellungen der Organisation. Antwortet die Datenbank nicht:

- Hat der Knoten seit seinem Start Einstellungen gelesen, entscheidet er nach den zuletzt gelesenen (und protokolliert das);
- hat er noch keine gelesen, kann ein Gerät in keiner Client-Gruppe keine Genehmigung brauchen und wird zugelassen; bei einem Gerät in einer Gruppe schlägt die Prüfung fehl wie jede fehlgeschlagene Prüfung: Sitzungen versuchen es erneut, eine Anfrage wird mit `503` (`access_request_unknown`) beantwortet, und ein öffentlicher Tunnel, den die eigene Konfiguration des Geräts anfordert, wird übersprungen und alle 30 Sekunden erneut versucht.

Ein Knoten, der noch nichts gelesen hat, kennt auch die Geräte nicht, die in einer Gruppe festgehalten werden, der sie nicht mehr entsprechen: Solange seine Datenbank nicht antwortet, wird ein solches Gerät, das jetzt in keiner Client-Gruppe ist, dort zugelassen. Ein Knoten liest die Einstellungen bei seiner ersten Prüfung; das betrifft also nur einen Knoten, der gestartet ist, während seine Datenbank nicht erreichbar war, und dann nur eine Person, die sich dort noch anmelden konnte.

Jede Minute prüft der Server außerdem erneut, was er beim Einschalten der Einstellung geprüft hat (jeder Knoten auf diesem Release, das Recht der Geräterolle erteilt), und protokolliert einen deutlichen Fehler für jede Organisation, bei der die Einstellung eingeschaltet ist, obwohl das nicht zutrifft.

## Audit-Protokoll {#audit-log}

Jeder Schritt steht im Audit-Protokoll unter `client.access_request`: `create`, `approve`, `deny`, `cancel`, `use` (die erste Verwendung einer Genehmigung), `end` (vorzeitig, durch Zeitablauf oder mit dem Benutzer oder Gerät beendet) und `expire` (eine Anfrage, über die niemand entschieden hat). Was der Server selbst tut, wird unter dem Namen `(procy-server)` festgehalten. Änderungen der Gruppeneinstellung werden als `update` und `delete` festgehalten. Ein Gerät, das einer Gruppe, in der es festgehalten wird, nicht mehr entspricht, wird als `hold` festgehalten und seine Freigabe als `release`, beide mit der ID `member:{group_id}/{client_id}`.

## API {#api}

| Methode und Pfad | Was sie tut |
|--------------------------------------------------------------------|-----------------------------------------------------------------------------------------|
| `GET /api/v1/access-requests/policies` | die Client-Gruppen, die eine Genehmigung brauchen (Genehmiger und wer sie gesetzt hat: nur Administratoren) |
| `PUT /api/v1/access-requests/policies/{group_id}` | einschalten oder ändern (Administratoren): `closed_public_tunnels`, `doors_into_devices` |
| `GET /api/v1/access-requests/doors` | Tunnel zwischen Geräten in Geräte, die eine Genehmigung brauchen (Administratoren) |
| `DELETE /api/v1/access-requests/policies/{group_id}` | ausschalten (Administratoren) |
| `GET /api/v1/access-requests/held` | Geräte, die einer Gruppe, in der sie festgehalten werden, nicht mehr entsprechen (Administratoren) |
| `POST /api/v1/access-requests/held/{group_id}/{client_id}/release` | ein festgehaltenes Gerät freigeben (Administratoren); `409`, solange es der Gruppe noch entspricht |
| `GET /api/v1/access-requests/devices` | die Geräte, die Sie sehen können und die eine Genehmigung brauchen, und Ihre Genehmigung |
| `GET /api/v1/access-requests/kinds` | die Arten von Genehmigung, die jetzt gewählt werden können, und warum nicht |
| `GET /api/v1/access-requests?state=pending` | Ihre Anfragen und die, über die Sie entscheiden dürfen (`pending`, `active`, `all`) |
| `POST /api/v1/access-requests` | anfragen: `client_id`, optional `service` (`host`, `port`) und `kind`, `reason`, `minutes` |
| `GET /api/v1/access-requests/{id}` | eine Anfrage |
| `POST /api/v1/access-requests/{id}/approve` | genehmigen, angemeldet: optional `minutes`, `comment`, `kind` (nur enger) |
| `POST /api/v1/access-requests/{id}/deny` | ablehnen, angemeldet: optional `comment` |
| `POST /api/v1/access-requests/{id}/end` | eine wartende Anfrage zurückziehen oder eine laufende Genehmigung vorzeitig beenden |

Eine abgelehnte Aktion wird mit `403` und dem Fehlercode `access_request_required` beantwortet; zu viele Anfragen mit `429`. `kind` ist `device` (der Standard), `recorded_terminal`, `recorded_desktop` oder `recorded_session` (beides). `recorded_terminal_only` einer Richtlinie schreibt aufgezeichnete Sitzungen vor, und ihr `recorded_kind` sagt, welche (`recorded_terminal`, wenn leer); ein Client, der nur `recorded_terminal_only` sendet, behält die Art bei. Aufzeichnungen einer Genehmigung werden mit `GET /api/v1/recordings?access_request_id={id}` aufgelistet.
