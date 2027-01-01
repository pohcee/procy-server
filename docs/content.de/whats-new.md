---
title: "Neuigkeiten in Procy"
weight: 5
slug: whats-new
source_hash: 82585d8ed390b2e087ca8227098ca4934004b81926919f8e529c7662d18c1cd9
---
{{< toc >}}

Die wichtigsten Änderungen an Procy, die neuesten zuerst. Jeder Eintrag verlinkt auf die Seite mit den Einzelheiten. Ältere
Clients und Geräte funktionieren mit jeder hier aufgeführten Änderung weiter: Wo eine Funktion einen neueren Client braucht,
steht das dabei.

## Januar 2027 {#january-2027}

### Direkte Verbindungen: schneller, und Procy zeigt, wo sie funktionieren (Beta) {#direct-connections-faster-and-procy-shows-where-they-work-beta}

[Direkte Verbindungen](/docs/devices/direct-connections/) sind über große Entfernungen und bei Paketverlusten um ein Mehrfaches
schneller und in einem schnellen lokalen Netzwerk etwa doppelt so schnell. In der Geräteliste und auf der Karte sagt ein Symbol,
welche Geräte sich direkt verbinden können. Procy nutzt, was es dabei gelernt hat, um weniger Zeit zu verlieren, wenn es keinen
direkten Weg gibt. Ein **Geschwindigkeitstest** vergleicht beide Wege von Ihrem Browser aus.

Tunnel von Webseiten können jetzt über Procy laufen, wenn es keinen direkten Weg gibt, von einem Ende zum anderen verschlüsselt, wenn
Sie und die Anwendung es beide erlauben. Und eine solche Anwendung kann ihre Tunnel selbst einrichten: Sie genehmigen sie einmal und
geben keine Schlüssel ein.

Nötig sind der Procy-Client 0.53.0 auf den Geräten, `procy` 1.18.0 auf Ihrem Computer und Server 0.53.0, wenn Sie ihn selbst
betreiben.

## Dezember 2026 {#december-2026}

### Direkte Verbindungen: Tunnel ohne Server dazwischen (Beta) {#direct-connections-tunnels-without-a-server-in-between-beta}

Die Daten eines Tunnels können jetzt direkt zwischen seinen beiden Enden laufen, vom einen zum anderen verschlüsselt und nicht
über den Procy-Server. Procy macht die beiden nur miteinander bekannt. Das funktioniert für Tunnel zwischen Geräten, für
`procy ssh`, `scp`, `rsync`, `sshfs`, `rdp` und `forward` und für eine neue Art von Tunnel: von den Seiten Ihrer eigenen
Webanwendung zu einem Programm auf einem Gerät.

Sie wählen es für jeden Tunnel, und für `procy` für die Organisation oder in einem Befehl: wie bisher über den Server, direkt,
wenn möglich, oder nur direkt. Alles wird in Procy eingestellt, nichts auf den Geräten. Die Karte zeigt direkte Verbindungen als
gerade Linie zwischen den beiden Enden, und jedes Gerät lässt sich von Ihrem Browser aus prüfen und testen. Die meisten Netzwerke
brauchen keine Änderung, bei den anderen kann ein UDP-Port an das Gerät weitergeleitet werden. Solange Sie es nicht wählen,
ändert sich nichts.

Nötig sind der Procy-Client 0.52.0 auf den Geräten, `procy` 1.17.0 auf Ihrem Computer und Server 0.52.0, wenn Sie ihn selbst
betreiben. Siehe [direkte Verbindungen](/docs/devices/direct-connections/).

### Weniger Menüpunkte und Geräte-Tabs {#fewer-menu-items-and-device-tabs}

Was Sie zusammen verwenden, steht jetzt an einer Stelle. Im Menü enthält **Befehle** Ausführen, Zeitpläne und die
Skriptbibliothek, **Tunnel** die Tunnel und ihre Aktivität, **Audit** das Audit-Protokoll und die Aufzeichnungen, und
**Nutzung und Abrechnung** ist ein Punkt. Die Seite eines Geräts hat 7 statt 12 Tabs: **Dateien** enthält das Hochladen,
Laufwerke und Cloud-Speicher, **Befehle** auch die Zeitpläne, **Einstellungen** die Zugangsdaten und Metadaten des Geräts,
und die **Übersicht** zeigt, was auf dem Tab „Inventar“ stand. Die Betreiberkonsole und die Seite „Einstellungen“ sind
ebenso gegliedert. Alte Links und Lesezeichen funktionieren weiter.

### Backups: Backups der Geräte kopieren und eines pro Woche behalten (Beta) {#backups-copy-the-backups-that-devices-make-and-keep-one-per-week-beta}

Der neue Bereich **Backups** kopiert das neueste Backup, das ein Gerät bereits in einem Ordner erstellt, etwa ein
nächtliches Backup, nach Zeitplan in Ihren eigenen Google-Cloud-Storage-Bucket. Procy wartet, bis das Backup fertig ist,
prüft im Bucket, ob jede Datei angekommen ist, behält standardmäßig ein Backup pro Woche für 4 Wochen (oder die neuesten
paar) und löscht nur Backups, die es selbst kopiert hat. Solange das neueste Backup kleiner als üblich ist, wird nichts
gelöscht, bis ein Administrator es annimmt. Administratoren erhalten eine E-Mail, wenn keine Backups mehr ankommen.
Backups gehen an einen Speicherort mit **Geräte können nur Dateien hinzufügen**: Geräte können dort Dateien hinzufügen,
aber nie ändern oder löschen. Ein Speicherort kann jetzt statt eines Schlüssels auch die Wahl **Das Google-Konto von
Procy** nutzen: Sie geben diesem Konto Zugriff auf Ihren Bucket und versehen den Bucket mit der ID Ihrer Organisation als Label.
Zeitpläne können jetzt in einer eigenen Zeitzone laufen, mit `CRON_TZ=`. Procy kopiert Backups; es erstellt sie nicht.
Nötig sind der Procy-Client 0.50.0 auf den Geräten und Server 0.50.0, wenn Sie ihn selbst hosten. Siehe
[Backups](/docs/devices/backups/) und [Zeitpläne](/docs/automation/schedules/#time-zones).

### Geräteprofile: Kopien und Cloud-Laufwerke für jedes Gerät {#device-profiles-copies-and-cloud-drives-for-each-device}

Ein [Geräteprofil](/docs/devices/device-profiles/#cloud-storage) kann jetzt jedem seiner Geräte Kopien in den Cloud-Speicher und
Cloud-Laufwerke geben: einmal eingerichtet, für alle Geräte einer Gruppe und für die, die später dazukommen. Jedes Gerät, das
schreibt, erhält einen eigenen Ordner im Speicherort. Nötig sind Server 0.49.0, wenn Sie ihn selbst hosten, und der
Procy-Client 0.44.0 auf den Geräten.

### Geräteprofile: ein Tunnel für jedes Gerät {#device-profiles-a-tunnel-for-each-device}

Ein [Geräteprofil](/docs/devices/device-profiles/#tunnels) kann jetzt jedem seiner Geräte einen Tunnel zwischen Geräten geben:
von jedem Gerät zu einem Dienst an einem anderen Ort oder von einem Ort zu einem Dienst auf oder hinter jedem Gerät. Procy legt
die Tunnel an, gibt jedem seine Adresse und seinen Port, folgt Änderungen und tut dasselbe für Geräte, die später in eine Gruppe
kommen. Nötig sind Server 0.48.0, wenn Sie ihn selbst hosten, und der Procy-Client 0.46.0 auf den Geräten (0.47.0, um auf der
eigenen Netzwerkadresse jedes Geräts zu lauschen).

### Geräteprofile: Einstellungen für viele Geräte auf einmal {#device-profiles-settings-for-many-devices-at-once}

Wie Geräte überwacht werden, lässt sich jetzt in Procy festlegen statt in der `rport.conf` jedes Geräts. Ein **Geräteprofil**
enthält die Einstellungen und die Gerätegruppen und Geräte, für die es gilt. Procy sendet es ihnen innerhalb von Sekunden,
ohne Neustart, und auch Geräten, die später in eine Gruppe kommen. Der neue Tab **Einstellungen** eines Geräts zeigt jeden Wert
und woher er kommt, und Administratoren können für dieses Gerät allein etwas anderes festlegen. Profile können auch die
Netzwerkkarte mit der Standardroute messen, egal wie sie auf dem jeweiligen Gerät heißt. Auf den Geräten ist der Procy-Client
0.47.0 nötig und Server 0.47.0, wenn Sie ihn selbst hosten; Geräte mit älteren Clients verwenden weiter ihre Datei.
`settings_from_server = false` unter `[client]` lehnt Einstellungen vom Server ab. Siehe
[Geräteprofile](/docs/devices/device-profiles/).

### Tunnel zwischen Geräten werden allein in Procy eingerichtet {#tunnels-between-devices-are-set-up-in-procy-alone}

Einen Tunnel zwischen Geräten anzulegen oder zu ändern braucht keine Zeilen in `rport.conf` und keinen Neustart auf den
Geräten mehr: Sie geben ihn einmal ein, und Procy richtet ihn innerhalb von Sekunden auf beiden Geräten ein. Dafür ist
der Procy-Client 0.46.0 auf den Geräten nötig und Server 0.46.0, wenn Sie ihn selbst hosten. Geräte mit älteren Clients
funktionieren mit ihren Zeilen weiter und brauchen sie auch für neue Tunnel. Ein Gerät, das keine Befehle oder
Verbindungen von Procy annimmt, übernimmt von dort auch keine Tunnel zwischen Geräten, und `from_server = false` unter
`[doors]` legt die Tunnel eines Geräts in seiner eigenen Datei fest. Siehe [Tunnel zwischen
Geräten](/docs/remote-access/tunnels-between-devices/).

### Gemeinsamer Speicher für die ganze Organisation (Beta) {#shared-storage-for-the-whole-organization-beta}

Ein Speicherplatz für alle Standorte und Personen einer Organisation. Geräte kopieren Ordner hinein, jedes in einen
eigenen Ordner, und Personen öffnen ihn mit `procy mount shared` als Laufwerk auf ihrem eigenen Windows- oder
Linux-Computer, statt auf jedem Gerät ein Laufwerk zu verbinden. Administratoren geben Benutzergruppen
schreibgeschützten Zugriff oder Lese- und Schreibzugriff auf Ordner, sehen, wer ihn geöffnet hat, können diese Personen
trennen und gelöschte oder überschriebene Dateien wiederherstellen. Er liegt in Ihrem eigenen Google Cloud
Storage-Bucket oder im **Procy-Speicher**, einem Ordner in einem Bucket, den Procy betreibt, mit einer
Größenbegrenzung, für Organisationen ohne Google-Cloud-Konto; diesen schalten die Betreiber von Procy ein, und
Administratoren können ihn anfragen. Wie beim Cloud-Speicher gehen Dateien direkt zwischen Geräten oder den Computern
der Personen und Google, nie über Procy. Er braucht Server 0.45.0, wenn Sie selbst hosten, und `procy` 1.16.0. Siehe
[Gemeinsamer Speicher](/docs/remote-access/shared-storage/).

### Funktionen, die die Betreiber einschalten {#features-that-the-operators-turn-on}

Funktionen, die die Betreiber pro Organisation kosten, der Procy-Speicher und Aufzeichnungen von Remotedesktops, werden
jetzt von ihnen für jede Organisation eingeschaltet. Organisationen, die bereits Remotedesktops aufzeichnen, tun das
weiterhin. Wo eine solche Funktion ausgeschaltet ist, sehen Administratoren **Wird von den Betreibern von Procy
eingeschaltet** und können sie anfragen. Betreiber antworten in der Konsole oder mit `procy operator`. Selbst gehostete
Server ohne Betreiber haben jede Funktion eingeschaltet. Siehe
[Funktionen, die Betreiber einschalten](/docs/self-hosting/multi-tenancy/#operator-enabled-features).

### Ordner nach Google Cloud Storage kopieren und einen Bucket als Laufwerk verwenden (Beta) {#copy-folders-to-google-cloud-storage-and-use-a-bucket-as-a-drive-beta}

Geräte können jetzt einen Ordner oder ein freigegebenes Laufwerk in ihrem Netzwerk in einen Bucket in Ihrem eigenen Google
Cloud Storage kopieren: in eine Richtung oder in beide Richtungen mit Löschungen, nach Zeitplan, auf Wunsch innerhalb eines
täglichen Zeitfensters. Eine große erste Kopie ist kein Problem: Unveränderte Dateien werden nie erneut gesendet,
unterbrochene Uploads werden dort fortgesetzt, wo sie aufgehört haben, und ein Lauf, der viele Dateien löschen würde, oder
alles, weil ein Ordner plötzlich leer ist, hält an und fragt zuerst nach. Kopien löschen immer nur Dateien, die sie selbst
kopiert haben, und zwei Kopien oder Laufwerke, die schreiben, dürfen sich keinen Ordner eines Buckets teilen. Ein Gerät kann
außerdem ein **Cloud-Laufwerk** haben, einen Laufwerksbuchstaben oder Ordner, dessen Inhalt ein Bucket ist, mit einem lokalen
Cache wie bei gcsfuse, sodass Programme darauf ohne Änderung in die Cloud speichern. Dateiinhalte gehen direkt zwischen Ihrem
Gerät und Ihrem Google Cloud Storage-Bucket; Procy-Server erhalten sie nie. Richten Sie sie unter **Einstellungen →
Cloud-Speicher** und auf dem Tab **Cloud-Speicher** des Geräts ein. Die Seite „Tunnel“ zeigt jetzt verbundene Laufwerke,
Cloud-Laufwerke und Kopien auf der Karte und in einer Liste **Laufwerke**. Es braucht den Procy-Client 0.44.0 auf dem Gerät
(und Server 0.44.0, wenn Sie ihn selbst hosten); `procy` 1.15.0 fügt `procy storage` hinzu. Ältere Clients funktionieren
weiter und erhalten es nicht. Siehe [Cloud-Speicher](/docs/remote-access/cloud-storage/) und [die Seite des
Geräts](/docs/devices/cloud-storage/).

### Verbindungen, die einen Neustart überstehen {#connections-that-survive-a-restart}

`procy ssh`, `scp`, `rsync`, `rdp`, `forward` und `connect` laufen jetzt nach einer kurzen Unterbrechung weiter: wenn der
Server für ein Update neu startet, das Gerät sich neu verbindet oder Ihr Computer das Netzwerk wechselt. Die Shell bleibt
dieselbe, und eine Kopie läuft dort weiter, wo sie war. Das Gerät hält die Verbindung 90 Sekunden lang offen; das lässt sich
in seinen Einstellungen ändern oder abschalten. Jedes Mal wird Ihr Zugriff erneut geprüft wie bei einer neuen Verbindung.
Voraussetzung sind `procy` 1.13.0 und der Procy-Client 0.42.0 auf dem Gerät oder neuer; mit älteren Versionen funktionieren
Verbindungen wie bisher. Laufwerke, Terminals und Desktops auf der Website sowie Tunnel zwischen Geräten laufen noch nicht
weiter. Siehe [Verbindungen, die nach einer Unterbrechung
weiterlaufen](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break).

### procy versucht es selbst erneut {#procy-tries-again-by-itself}

Wenn der Server oder das Gerät kurz nicht erreichbar ist, wartet `procy` 1.13.0 bis zu einer Minute, statt abzubrechen, und
`procy forward` lauscht weiter. Eine verlorene Shell wird als neue Shell wieder geöffnet, und eine Kopie beginnt von vorn. Ein
Befehl wird nie ein zweites Mal ausgeführt. Das funktioniert mit jedem Server und jedem Gerät. Siehe [Wenn der Server oder das
Gerät kurz weg ist](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment).

### Tunnel kommen in einem Cluster zurück {#tunnels-come-back-on-a-cluster}

In einem Cluster kommt ein Tunnel, der auf der Website oder über die API geöffnet wurde, jetzt zurück, wenn sich sein Gerät
neu verbindet, nachdem ein Geräteprozess neu gestartet wurde, etwa bei einem Update, oder wenn das Gerät zu einem anderen
Knoten wechselt. Bisher musste er erneut geöffnet werden. Er behält seinen Port, wo das möglich ist, und wird erneut geprüft,
als würde er jetzt geöffnet: Ein Tunnel, der geschlossen wurde, abgelaufen ist oder den die öffentlichen Ports der
Organisation nicht mehr erlauben, bleibt geschlossen. Siehe [Wenn sich das Gerät neu
verbindet](/docs/remote-access/managing-tunnels/#when-the-device-reconnects).

### Procy in Ihrer Sprache {#procy-in-your-language}

Die Website, die Anmeldung, das Portal und die Bedienelemente der Viewer gibt es jetzt auch auf Deutsch, Französisch,
Spanisch, brasilianischem Portugiesisch, Japanisch und Italienisch. Procy startet in der Sprache Ihres Browsers; eine andere
wählen Sie auf der Anmeldeseite oder unter **Profil**, und sie folgt Ihnen in Ihre anderen Browser. Diese
Dokumentation gibt es in denselben Sprachen, außer der API-Referenz. Die Befehlszeile und die Programme auf Ihren Geräten
bleiben auf Englisch.

Auch die E-Mails von Procy folgen der Sprache: Registrierung, Anmelde- und Zwei-Faktor-Codes, Einladungen, Zugriffsanfragen,
Abrechnungs- und Löschhinweise. Jedes Mitglied erhält die Sprache seines Profils; Administratoren legen die Sprache der
Organisation für alle anderen fest, und eine Registrierung in einer anderen Sprache beginnt mit dieser. Siehe [Sprachen der
E-Mails](/docs/self-hosting/multi-tenancy/#languages-of-the-emails).

### Sehen, wer ein Gerät erreichen kann, und Zugriff mit zwei Klicks gewähren {#see-who-can-reach-a-device-and-give-access-in-two-clicks}

Die Registerkarte Übersicht jedes Geräts hat eine Karte **Zugriff**: wer das Gerät erreichen kann und warum (Administratoren,
Benutzergruppen über eine Gerätegruppe oder die eigene Liste des Geräts), mit **Zugriff gewähren**, um eine Benutzergruppe zur
eigenen Liste des Geräts hinzuzufügen. Die Karte **Gerätegruppen** zeigt, warum das Gerät in der jeweiligen Gruppe ist, und
erlaubt Administratoren, es Gruppen mit ausgewählten Geräten hinzuzufügen oder daraus zu entfernen. Wer kein Administrator
ist, sieht, wie er das Gerät erreicht. Siehe [Wer ein Gerät erreichen kann](/docs/devices/who-can-reach-a-device/).

### Gerätegruppen und Benutzergruppen, bearbeitet dort, wo man sie sucht {#device-groups-and-user-groups-edited-where-youd-look-for-them}

Client-Gruppen heißen auf der Website jetzt **Gerätegruppen** (die API behält „client groups“). Der Editor einer Gruppe wählt
Geräte einzeln, nach Tag oder nach Regeln aus, einschließlich der neuen Label-Regel, und zeigt vor dem Speichern eine Vorschau
der passenden Geräte. Die Seite einer Benutzergruppe zeigt und ändert ihre Mitglieder, ihre Berechtigungen und die
Gerätegruppen, die sie erreichen darf. Das Löschen einer Benutzergruppe entfernt sie aus jeder Gerätegruppe und von jedem
Gerät. Aus **Client-Zugang** wurde **Gerätezugangsdaten**. Siehe [Gerätegruppen](/docs/devices/client-groups/).

### Tags und Labels verwaltet Procy {#tags-and-labels-are-kept-by-procy}

Sie können die Tags und Labels eines Geräts ändern, während es offline ist. Die Attributdatei eines Geräts liefert seine Tags
und Labels jetzt nur noch bei der ersten Verbindung; danach verwaltet Procy sie, und Änderungen an der Datei auf dem Gerät
ändern sie nicht mehr. Ihre Geräte brauchen kein Update. Siehe [Tags und Labels](/docs/devices/attributes/).

### procy ssh meldet sich mit Ihren SSH-Schlüsseln in Procy an {#procy-ssh-signs-in-with-your-ssh-keys-in-procy}

`procy ssh`, `procy scp` und `procy rsync` können sich mit einem SSH-Schlüssel anmelden, den Sie in Procy aufbewahren; ein
Computer braucht dann keine Kopie des privaten Schlüssels. Schalten Sie für den Schlüssel **Mit procy ssh verwenden** ein:
Bei erzeugten Schlüsseln ist es eingeschaltet, bei importierten ausgeschaltet. Der Schlüssel bleibt auf dem Server, der nur eine
Anmeldung an einem Gerät signiert, mit dem Sie sich in diesem Moment verbinden dürfen, und jede Signatur im Audit-Protokoll
festhält. Voraussetzung ist `procy` 1.12.0 oder neuer, angemeldet mit `procy login`; API-Tokens können Ihre Schlüssel nicht
verwenden. Ihre Geräte brauchen kein Update. Siehe [Mit procy ssh verwenden](/docs/remote-access/terminal/#use-with-procy-ssh).

### Aufzeichnungen von Remotedesktops {#recordings-of-remote-desktops}

Eine Organisation kann die auf der Website geöffneten Remotedesktops aufzeichnen und dort wiedergeben, wie bei Terminals: aus,
wenn möglich oder erforderlich. Eine Aufzeichnung enthält Bilder des Bildschirms, etwa einmal pro Sekunde, und den Mauszeiger;
Tastatureingaben, die Zwischenablage und Ton werden nicht aufgezeichnet. Die Person sieht, dass der Desktop aufgezeichnet wird.
Aufzeichnungen werden mit dem eigenen Schlüssel der Organisation verschlüsselt und nach der von Ihnen festgelegten Zeit
gelöscht. Die Funktion ist aus, bis ein Administrator sie einschaltet, und Ihre Geräte brauchen kein Update. Verbindungen mit
`procy rdp`, Tunnel und VNC werden nicht aufgezeichnet. Siehe
[Remotedesktops aufzeichnen](/docs/remote-access/session-recording/#remote-desktops).

### Genehmigungen für einen aufgezeichneten Remotedesktop {#approvals-for-a-recorded-remote-desktop}

Eine Genehmigung kann jetzt für einen aufgezeichneten Remotedesktop auf der Website gelten oder für ein aufgezeichnetes
Terminal und einen aufgezeichneten Desktop zusammen. Der Desktop wird immer aufgezeichnet, auch wo die Organisation Desktops
sonst nicht aufzeichnet, und endet, wenn die Aufzeichnung stoppt oder die Genehmigung endet. Seine Zwischenablage ist in beide
Richtungen aus, da sie nicht aufgezeichnet wird. Nichts anderes öffnet sich damit: kein Tunnel, kein VNC, kein `procy rdp`.
Eine Client-Gruppe kann
aufgezeichnete Terminals, aufgezeichnete Desktops oder beides zulassen. Siehe [Nur aufgezeichneter
Remotedesktop](/docs/remote-access/access-requests/#recorded-remote-desktop-only).

### Betreiber erfahren von neuen Betreibern {#operators-are-told-of-new-operators}

Wenn ein Plattformbetreiber hinzugefügt, eingeladen, umbenannt oder entfernt wird, ob auf der Website, über die API oder auf
der Befehlszeile des Servers, erhält jeder andere Betreiber eine E-Mail: wer es getan hat, wen es betrifft, wann und wie es sich
rückgängig machen lässt. Der entfernte Betreiber wird ebenfalls informiert, ein umbenannter an beide Adressen. Das lässt sich
nicht abschalten. Eine Registrierung übernimmt nie das Konto des letzten Betreibers. Siehe [Die Betreiber erfahren von neuen
Betreibern](/docs/self-hosting/multi-tenancy/#the-operators-are-told-of-new-operators).

**Out** in der Betreiberübersicht und der Datenverkehr jedes Servers zählen Terminals, Desktops und Laufwerke auf der Website
jetzt einmal statt doppelt. Zahlen aus der Zeit vor dem Upgrade bleiben, wie sie waren.

### Betreiber sehen, was jede Organisation kostet {#operators-see-what-each-organization-costs}

Die Betreiberübersicht schätzt die monatlichen Kosten jeder Organisation aus ihrem Datenverkehr und Speicher, Aufzeichnungen
eingeschlossen, zu den von Ihnen festgelegten Preisen, und exportiert sie als CSV-Datei. Siehe [Kostenschätzungen für
Betreiber](/docs/self-hosting/payment-provider/#cost-estimates-for-operators).

### Google und Microsoft gleichberechtigt {#google-and-microsoft-side-by-side}

Alles, was Sie mit einem Google-Konto tun können, können Sie auch mit einem Microsoft-Geschäfts-, -Schul- oder -Unikonto tun:
sich registrieren, anmelden, eine Einladung annehmen und einen Server als Plattformbetreiber betreiben. Ihr Profil listet Ihre
**Anmeldewege** auf; dort können Sie ein zweites Konto hinzufügen, das denselben Procy-Benutzer öffnet. Private
Microsoft-Konten werden nicht akzeptiert. Betreiber fügen andere Betreiber jetzt auf der Website hinzu und entfernen sie dort.
Siehe [Mit Google oder Microsoft anmelden](/docs/self-hosting/oidc/).

### KI-Agenten, in den Grenzen, die Sie festlegen {#ai-agents-within-limits-you-set}

Ein KI-Agent, etwa Claude oder ein Assistent in Ihrem Editor, kann einige ausgewählte Dinge auf Ihren Geräten tun und sonst
nichts. Ein Administrator veröffentlicht für ihn Skripte und Webanfragen, auf einzeln ausgewählten Geräten. Riskante Aufrufe
warten auf die Genehmigung durch einen Menschen, jeder Aufruf steht im Audit-Protokoll, und ein einziger Schalter stoppt alle
Agenten. Die Funktion ist aus, bis ein Administrator sie einschaltet. Siehe [KI-Agenten](/docs/automation/agent-access/).

### Tunnel zwischen Geräten mit Ausfallsicherung {#tunnels-between-devices-can-fail-over}

Ein Tunnel kann mehrere Eingangs- und Ausgangsgeräte haben. Fällt eines aus, laufen neue Verbindungen über ein anderes;
Verbindungen, die darüber offen waren, enden, und die Anwendung muss sich neu verbinden. Voraussetzung ist Client 0.36.0 oder
neuer auf den Geräten des Tunnels. Siehe [Ausfallsicherung](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices).

### Genehmigungen nur für ein aufgezeichnetes Terminal {#approvals-for-a-recorded-terminal-only}

Für eine Client-Gruppe, die eine Genehmigung erfordert, können Administratoren ausschließlich ein aufgezeichnetes Terminal im
Browser zulassen: ohne Aufzeichnung keine Sitzung. Siehe [Nur aufgezeichnetes Terminal](/docs/remote-access/access-requests/#recorded-terminal-only).

### Zugriffsanfragen: zeitlich begrenzter, genehmigter Zugriff {#access-requests-time-limited-approved-access}

Administratoren können für die Geräte einer Client-Gruppe eine Genehmigung verlangen. Wer kein Administrator ist, fragt dann
mit einer Begründung nach Zugriff, jemand aus der Genehmigergruppe erlaubt ihn für eine festgelegte Zeit, und der Zugriff endet
von selbst, wenn diese Zeit abgelaufen ist. Das gilt für die Website und die `procy`-Befehle. Öffentliche Ports sind auf diesen
Geräten geschlossen, und jede Anfrage und Entscheidung steht im Audit-Protokoll. Tunnel zwischen Geräten, die Administratoren
eingerichtet haben, funktionieren weiter.

Gruppen ohne diese Einstellung funktionieren wie bisher. Siehe [Zugriffsanfragen](/docs/remote-access/access-requests/).

### Aufzeichnungen von Browser-Terminals {#recordings-of-browser-terminals}

Eine Organisation kann die Terminals aufzeichnen, die ihre Benutzer auf der Website öffnen, und sie später wiedergeben. Die
Funktion ist aus, bis ein Administrator sie einschaltet: **Aufzeichnen, wenn möglich** oder **Erforderlich** (ohne Aufzeichnung
kein Terminal). Die Person sieht, dass die Sitzung aufgezeichnet wird.

Aufzeichnungen zeigen, was auf dem Bildschirm zu sehen war. Verbindungen über `procy` und Tunnel sind bis zum Gerät
verschlüsselt und können nicht aufgezeichnet werden. Siehe [Terminals und Remotedesktops aufzeichnen](/docs/remote-access/session-recording/).

### Sie erfahren, wenn ein Betreiber Zugriff erhält {#you-are-told-when-an-operator-gets-access}

Wenn ein Plattformbetreiber (auf procy.sh die Personen, die den Dienst betreiben) Ihrer Organisation beitritt, einen
Administrator hinzufügt oder entfernt, ein Gerät hinein- oder herausverschiebt oder ihren Export herunterlädt, erhalten Ihre
Administratoren eine E-Mail. Betreiber können das nicht abschalten. Siehe [Organisationen](/docs/hosted/organizations/).

### Mehrere Anmeldeanbieter auf einem Server {#several-sign-in-providers-on-one-server}

Ein selbst gehosteter Server kann mehr als einen Anmeldeanbieter anbieten, zum Beispiel Google, Microsoft und Ihren eigenen,
und eine Organisation kann Mitglieder von jedem haben. Siehe [Anmelden mit OpenID Connect](/docs/self-hosting/oidc/).

### Verbindungen standardmäßig über Ihre Anmeldung {#connections-through-your-sign-in-by-default}

Um ein Gerät zu erreichen, braucht es keinen Port im Internet mehr. `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp`,
[`procy forward`](/docs/remote-access/connecting-with-procy/#forward-a-port) und `procy connect` laufen über Ihre Anmeldung bei
Procy, nur über ausgehenden Port 443, auch durch einen Proxy. Procy prüft bei jeder Verbindung, wer Sie sind, Ihre
Organisation und Ihren Zugriff auf das Gerät.

- Bei einem Gerät mit Client 0.31.0 oder neuer ist die Verbindung von `procy` auf Ihrem Computer bis zum Gerät verschlüsselt:
  Procy-Server leiten diesen Datenverkehr verschlüsselt weiter und sehen seinen Inhalt nicht. Das gilt nicht für Terminal und
  Remotedesktop auf der Website, Laufwerke oder Port-Tunnel. `--end-to-end` lehnt jede andere Art von Verbindung ab.
- Die [Tunnelaktivität](/docs/remote-access/tunnel-activity/#person-and-encryption) zeigt, wer sich verbunden hat und ob die
  Verbindung bis zum Gerät verschlüsselt war.

Siehe [Mit procy verbinden](/docs/remote-access/connecting-with-procy/).

### Öffentliche Ports: Ihre Wahl pro Organisation {#public-ports-your-choice-per-organization}

Ein Port-Tunnel ist ein öffentlicher Port: Jeder kann versuchen, sich damit zu verbinden, und nur seine IP-Liste hält ihn fern.
Administratoren wählen jetzt unter **Einstellungen → Organisation → Öffentliche Ports**, ob ihre Organisation überhaupt welche
hat: **Aus**, **Mit IP-Liste** oder **Für alle offen**.

- Auf procy.sh **beginnen neue Organisationen mit Aus**: Benutzer verbinden sich über ihre Anmeldung. Organisationen, die
  schon vorher bestanden, behalten ihre Einstellung, bis ein Administrator sie ändert.
- Bei ausgeschalteten Ports zeigt die Website anstelle des Tunnelformulars den `procy`-Befehl, der stattdessen funktioniert.

Siehe [Öffentliche Ports](/docs/hosted/organizations/#public-ports).

### Geräte entscheiden, was sie annehmen {#devices-decide-what-they-accept}

Die eigene Konfiguration eines Geräts kann Verbindungen ablehnen, die der Server für es aufbaut, oder Verbindungen von
Personen. Procy respektiert das und nennt den Grund, und die `procy`-Befehle brechen ab, ohne einen anderen Weg hinein zu
versuchen. `procy status --switches` zeigt, was ein Computer erlaubt: ausgehend verbinden, Verbindungen annehmen, verwaltet
werden. Siehe [Was das Gerät annimmt](/docs/devices/install-and-run-a-client/#what-the-device-accepts).

### Tunnel zwischen Geräten {#tunnels-between-devices}

Die Seite Tunnel hat jetzt zwei Arten von Tunneln: **Zu einem Gerät**, wie bisher, und **Zwischen Geräten**. Ein Tunnel
zwischen Geräten lässt Programme an einem Standort einen Dienst an einem anderen erreichen, zum Beispiel Terminals in einem
Lager ihren ERP-Server, über
die Procy-Clients auf beiden Seiten. Procy-Server leiten diesen Datenverkehr verschlüsselt weiter und sehen seinen Inhalt
nicht. Im Internet öffnet sich nichts, und die Konfigurationen beider Geräte müssen übereinstimmen.

Tunnel zwischen Geräten sind mit Client 0.34.0 oder neuer standardmäßig eingeschaltet, sobald die Konfiguration eines Geräts
die Zeilen eines Tunnels enthält. Siehe [Tunnel zwischen Geräten](/docs/remote-access/tunnels-between-devices/) und das
[ausführliche Beispiel](/docs/remote-access/tcp-tunnel/).

### Ein einziges `procy`-Programm {#one-procy-program}

Alle `procy`-Befehle sind jetzt ein Programm, unter Linux, macOS, FreeBSD und Windows, mit denselben Namen, Optionen und
Exit-Codes wie bisher.

- Es braucht weder `jq` noch `curl`, und das Installationsprogramm installiert andere Pakete nur, wenn Sie es darum bitten.
- Es funktioniert über Proxys, auch über SOCKS5 und Proxys, die HTTPS inspizieren.
- Unter Windows enthält `procy.exe` jeden Befehl außer `rsync` und `sshfs`. Remotedesktop, Weiterleitung und Laufwerke
  brauchen kein SSH, weder auf Ihrem Computer noch auf dem Gerät.
- `procy service` verwaltet den Procy-Client des Computers, auf dem es läuft: Status, Starten und Stoppen, Protokolle, Update
  und Entfernen.

Siehe [procy-cli](/docs/api-and-cli/cli/) und [procy auf einem Gerät](/docs/devices/procy-on-a-device/).

### Laufwerke (Beta) {#drives-beta}

`procy mount` bindet einen Ordner eines Geräts oder eine Windows-Freigabe, die ein Gerät erreichen kann, als Laufwerk auf Ihrem
eigenen Computer ein, unter Linux und Windows. Nichts muss im Internet freigegeben werden. Siehe [Laufwerke](/docs/remote-access/drives/).

### Zuverlässiger {#more-reliable}

- Ein verbundenes Gerät wird nicht mehr als offline angezeigt, nachdem seine Verbindung wiederhergestellt wurde (Server 0.33.1).
- Die Verbindung zwischen dem Server und den Geräten ist schneller (Server 0.30.4).
- Gerätezugangsdaten werden nicht mehr in der API oder in Protokollen angezeigt (Server 0.30.4).
