---
title: "KI-Agenten: kontrollierter Zugriff per MCP"
weight: 60
slug: agent-access
source_hash: c7f57b3faeeee7e9a34164796f24886d95126b564c773080500ac3b574394ebf
---
{{< toc >}}

Mit dem Zugriff für KI-Agenten kann ein KI-Agent, etwa Claude, ein Assistent in Ihrem Editor oder Ihr eigener Agent, einige
ausgewählte Dinge auf Ihren Geräten tun und sonst nichts. Ein Administrator veröffentlicht benannte **Tools**; der Agent
verbindet sich mit einem Token mit dem [MCP](https://modelcontextprotocol.io)-Endpunkt des Servers und sieht und verwendet genau
die Tools, die für ihn veröffentlicht sind. Jeder Aufruf steht im Audit-Protokoll, riskante Aufrufe warten auf die Genehmigung
durch einen Menschen, und ein einziger Schalter stoppt alle Agenten auf einmal.

Die Funktion ist aus, bis ein Administrator sie einschaltet, und einem Agenten steht nichts zur Verfügung, bis es für ihn
veröffentlicht ist.

## Wie alles zusammenpasst {#how-it-fits-together}

- Ein **Agent** ist die eigene Identität eines KI-Agenten, mit eigenen Tokens und Grenzen. Er ist kein Benutzer: Er hat kein
  Passwort, keine Rechte eines Benutzers und kann sich weder an der Weboberfläche anmelden noch die API verwenden. In
  Zugriffsanfragen und Jobverläufen erscheint er als `agent:<name>/<id>` (kein Anmeldename darf mit `agent:` beginnen).
- Ein **Tool** ist eine Sache, die ein Agent tun darf, auf Geräten, die Sie einzeln auswählen:
  - ein **Skript** aus der Bibliothek, in der von Ihnen gewählten Version, mit **Parametern**, die Sie deklarieren (Typ, Länge,
    Muster, erlaubte Werte), oder
  - **HTTP-Anfragen** an einen Dienst, der über die Geräte erreicht wird (zum Beispiel eine lokale Web-API auf
    `127.0.0.1:8080`), beschränkt auf die Methoden und Pfadpräfixe, die Sie wählen, mit Headern, deren Werte aus dem Tresor
    stammen.
- Ein **Aufruf** ist eine Verwendung eines Tools durch einen Agenten. Aufrufe stehen unter **KI-Agenten → Aktivität** und im
  Audit-Protokoll.

Agenten sehen nie Geräte, Tools oder sonst etwas, das nicht für sie veröffentlicht ist, nicht einmal deren Namen.

## Einschalten {#turn-it-on}

Administratoren öffnen **Einstellungen → KI-Agenten**:

1. Schalten Sie den **Agentenzugriff** für die Organisation ein.
2. Legen Sie unter **Agenten** einen Agenten an, zum Beispiel `triage`. Seine Grenzen sind standardmäßig 30 Aufrufe pro Minute
   und 2 gleichzeitig.
3. Erstellen Sie ein **Token** für ihn und kopieren Sie es: Es wird nur einmal angezeigt. Geben Sie ihm nach Möglichkeit ein
   Ablaufdatum.
4. Veröffentlichen Sie unter **Tools** ein Tool für den Agenten (siehe unten).
5. Kopieren Sie unter **Verbinden** die Einrichtung für den Client des Agenten.

## Ein Skript veröffentlichen {#publish-a-script}

Wählen Sie einen Bibliothekseintrag, die auszuführende Version, die Geräte und die Agenten. Das Tool führt genau diese Version
aus: Spätere Änderungen am Eintrag ändern nichts, bis ein Administrator das Tool mit der neuen Version erneut veröffentlicht (der
Editor bietet das an). Wird der Eintrag oder die Version gelöscht, funktioniert das Tool nicht mehr, statt etwas anderes
auszuführen.

Deklarieren Sie die Parameter des Skripts. Jeder Wert erreicht das Skript als Variable namens `PROCY_PARAM_<NAME>`, die am
Anfang des Skripts gesetzt und für dessen Shell in Anführungszeichen gesetzt wird:

| Gerät | Skript | Variable |
| --- | --- | --- |
| Linux, macOS | `sh`, `bash`, `dash`, `zsh`, `ksh` (auch ein leerer Interpreter mit einer solchen `#!`-Zeile) | `$PROCY_PARAM_SERVICE` |
| Windows | PowerShell | `$PROCY_PARAM_SERVICE` |
| Windows | `cmd` | `%PROCY_PARAM_SERVICE%` |

```sh
#!/bin/sh
# einen Dienst neu starten, den der Agent nennt (ein Parameter "service", Muster [a-z0-9-]+)
systemctl restart "$PROCY_PARAM_SERVICE"
```

Procy prüft jeden Wert gegen seine Deklaration, bevor etwas ausgeführt wird, und lehnt Werte ab, die eine Shell als Code lesen
könnte: Zeilenumbrüche und Steuerzeichen überall, Zeichen außerhalb von ASCII bei PowerShell und bei `cmd` alles außer
Buchstaben, Ziffern, Leerzeichen und `_ . , : @ + = / \ -`. Ein Skript, für dessen Interpreter Procy keine Anführungszeichen
setzen kann (zum Beispiel Python), kann nur ohne Parameter veröffentlicht werden. Schreiben Sie Skripte trotzdem so, dass sie die
Variablen als Daten verwenden: Setzen Sie sie in Anführungszeichen und übergeben Sie sie nicht an `eval`, `Invoke-Expression`
oder eine andere Shell. Anführungszeichen verhindern nicht, dass ein Wert von dem Befehl, der ihn erhält, als Option oder Pfad
gelesen wird: Ein Wert, der mit `-` beginnt (`--force`), ist für die meisten Befehle eine Option, und `..` oder `\` (bei `cmd`
erlaubt) können einen Ordner verlassen. Geben Sie Parametern ein Muster, das ablehnt, was das Skript nicht erwartet, etwa
`[a-z0-9][a-z0-9-]*`, und setzen Sie `--` vor Werte in Befehlszeilen, die das akzeptieren.

Der Tool-Editor weist darauf hin, wenn die gewählte Version als root (oder als Administrator) läuft: Ein Aufruf des Agenten
kann dann alles tun, was das Skript mit diesen Rechten tut.

Verwenden Sie Parameter nie für Geheimnisse: Ein Agent sendet sie, und das Skript, das Procy an das Gerät sendet, setzt sie an
seinem Anfang, daher steht der Wert im Befehl des Jobs, den der Server im Jobverlauf des Geräts aufbewahrt (Mitglieder, die
Befehle ausführen dürfen, können ihn lesen) und den das Gerät während der Ausführung in seiner Prozessliste zeigt. Markieren Sie
einen Parameter als **vertraulich**, um seinen Wert aus dem Audit-Protokoll, der Aktivitätsliste von Procy und dem, was
Genehmigern angezeigt wird, herauszuhalten; der Jobverlauf enthält ihn trotzdem.

## HTTP-Anfragen veröffentlichen {#publish-http-requests}

Geben Sie Host und Port des Dienstes so an, wie das Gerät sie sieht (standardmäßig `127.0.0.1`), ob HTTPS oder nicht, die
**Methoden** (`GET` und `HEAD`, sofern Sie keine weiteren hinzufügen) und die **Pfadpräfixe**, die ein Agent verwenden darf, zum
Beispiel `/api/v1/status/`. Procy lehnt Pfade ab, die die Präfixe verlassen, auch über `..`, kodierte Zeichen oder einen zweiten
Host, und folgt nie einer Weiterleitung, sodass ein Dienst die Anfrage des Agenten nicht anderswohin schicken kann.

Header aus dem Tresor (zum Beispiel `Authorization: Bearer <value>`) fügt der Server hinzu. Ein Agent sieht ihre Werte nie:
Procy entfernt sie aus den Antworten des Dienstes, auch in kodierter Form. Ein Wert muss mindestens 6 Zeichen lang sein; Procy
liest ihn mit der Tresorgruppe, die er bei der Veröffentlichung des Tools hatte, daher stoppt das Verschieben des Werts in eine
andere Gruppe das Tool.

Antworten werden bei 64 KiB abgeschnitten, sofern Sie nicht mehr wählen (bis zu 1 MiB), und eine Anfrage hat 30 Sekunden Zeit,
sofern Sie nicht bis zu 120 wählen.

## Genehmigungen {#approvals}

Jedes Tool legt fest, welche Aufrufe die Genehmigung durch einen Menschen brauchen:

- **Jeder Aufruf**, der Standard für Skripte.
- **Schreibzugriffe**, der Standard für HTTP-Tools: andere Methoden als `GET` und `HEAD`.
- **Nie**: nur für Skripte und Anfragen, die keinen Schaden anrichten können.

Die Anfrage in Procy zeigt dem Genehmiger den Agenten, das Tool, was ausgeführt würde, und jedes Argument vollständig: bei einem
Skript den Wert jedes Parameters, bei einer HTTP-Anfrage die Methode, den ganzen Pfad und den genauen Body. Steuerzeichen und
unsichtbare Formatierungszeichen werden ausgeschrieben (`<U+202E>`), ein vom Agenten gesendetes `<U+` wird als `<U+003C>U+`
geschrieben, damit es sich nicht als solches ausgeben kann, und Zeichen außerhalb von ASCII werden markiert, sodass ein
Genehmiger liest, was gesendet würde. Nur die Werte vertraulicher Parameter werden nicht angezeigt: Der Genehmiger sieht, dass
der Agent einen gewählt hat und wie viele Zeichen er hat. Die E-Mail an Genehmiger nennt nur den Agenten und das Gerät und
verweist auf die Anfrage in Procy: Nichts, was der Aufruf sendet, steht darin.

Ein Aufruf, der eine Genehmigung braucht, sendet insgesamt höchstens 16 KB (seine Argumente, Pfad und Body, so wie sie dem
Genehmiger angezeigt werden), sonst wird er mit dem Grund abgelehnt: Abgesehen von vertraulichen Werten bittet Procy nie einen
Menschen, etwas zu genehmigen, das es nicht vollständig zeigen kann. Die Anfrage eines Agenten kann nur auf ihrer eigenen Seite
unterhalb ihrer Details genehmigt werden: Die Liste der Anfragen bietet für sie **Prüfen** an, nicht **Genehmigen**, und der
Server lehnt eine Genehmigung ab, die nicht mit den Details kommt, die die Seite gezeigt hat (eine ältere Seite wird zum Neuladen
aufgefordert). Procy vergisst die Details, sobald der Aufruf ausgeführt oder die Anfrage abgelehnt, abgebrochen oder abgelaufen
ist (innerhalb von etwa einer Minute), spätestens aber nach einem Tag.

Ein Aufruf, der eine Genehmigung braucht, wird nicht ausgeführt. Procy legt eine [Zugriffsanfrage](/docs/remote-access/access-requests/)
an, die den Agenten, das Tool und die Argumente nennt (vertrauliche verborgen), und antwortet dem Agenten mit einer `call_id`,
dass der Aufruf auf Genehmigung wartet. Sobald ein Mensch genehmigt, ruft der Agent das Tool erneut mit genau denselben
Argumenten auf, und es läuft einmal: Die Genehmigung endet nach diesem Aufruf. Ein anderer Aufruf oder dasselbe Tool mit anderen
Argumenten braucht eine eigene Genehmigung. Der Agent kann mit dem integrierten Tool `procy_call_status` fragen, ob über seinen
Aufruf entschieden wurde.

Auf einem Gerät in einer Client-Gruppe, die genehmigte Zugriffsanfragen erfordert, braucht ein Agent auch vor Aufrufen, die
selbst keine Genehmigung brauchen, eine Genehmigung: Er fragt nach einer Stunde auf dem Gerät (oder dem Dienst) oder nach der
längsten Genehmigung der Gruppe, falls diese kürzer ist, und seine Aufrufe laufen, bis die Genehmigung endet. Nur eine solche
Anfrage für eine Zeitspanne zählt: Eine Genehmigung für einen Aufruf lässt genau diesen Aufruf einmal laufen und sonst nichts,
auch solange sie gilt. Das Bearbeiten oder Löschen eines Tools beendet die Genehmigungen seiner Aufrufe und bricht wartende ab.

Wer genehmigt, legen die Einstellungen der Client-Gruppen für Zugriffsanfragen fest; auf Geräten ohne diese entscheiden
Administratoren. Nur ein an der Weboberfläche angemeldeter Mensch kann genehmigen.

Ein Agent kann kein Gerät in einer Client-Gruppe verwenden, die nur Genehmigungen für aufgezeichnete Sitzungen erlaubt (ein
[aufgezeichnetes Terminal](/docs/remote-access/access-requests/#recorded-terminal-only), einen
[aufgezeichneten Remotedesktop](/docs/remote-access/access-requests/#recorded-remote-desktop-only) oder beides): Er kann dort nicht
fragen, und eine Genehmigung, die er vor dem Einschalten der Einstellung erhalten hat, lässt keinen Aufruf mehr laufen.

Die Genehmigungen eines Agenten enden, und seine wartenden Anfragen werden abgebrochen, wenn der Agent deaktiviert oder gelöscht
wird, wenn sein letztes Token gelöscht wird und wenn der Agentenzugriff ausgeschaltet wird; eine Anfrage, die der Agent
währenddessen gerade stellte, wird ebenfalls abgebrochen. Ein Agent fragt als `agent:<name>/<id>`, daher hat ein später
angelegter Agent mit demselben Namen keine der Genehmigungen eines alten. Ein Agent kann höchstens 10 wartende Anfragen haben
und 100 pro Tag stellen; darüber hinaus werden Aufrufe, die eine Genehmigung brauchen, eine Zeit lang mit dem Grund abgelehnt.

## Einen Agenten verbinden {#connect-an-agent}

Der Endpunkt ist `https://<your server>/api/v1/mcp` (angezeigt unter **KI-Agenten → Verbinden**). Agenten senden ihr Token als
`Authorization: Bearer <token>`.

Mit **Claude Code**:

```sh
claude mcp add --transport http procy https://procy.example.com/api/v1/mcp \
  --header "Authorization: Bearer <token>"
```

**Claude** (Web, Desktop): Fügen Sie unter **Settings → Connectors** einen benutzerdefinierten Connector mit dem Endpunkt als URL
hinzu und in seinen erweiterten Einstellungen den Header `Authorization` mit dem Wert `Bearer <token>`.

**VS Code** (`.vscode/mcp.json`; VS Code fragt einmal nach dem Token und behält es):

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

Andere Clients, die MCP über Streamable HTTP sprechen, funktionieren ebenfalls: Der Endpunkt bedient die Protokollversion
`2026-07-28` und die früheren Versionen `2025-03-26` bis `2025-11-25`.

## Agenten stoppen {#stop-agents}

- **Alle Agenten stoppen**: Schalten Sie den Agentenzugriff unter **Einstellungen → KI-Agenten** aus. Jeder Knoten lehnt sofort
  neue Aufrufe ab, und laufende Aufrufe werden innerhalb von Sekunden gestoppt.
- Einen Agenten deaktivieren oder löschen oder sein Token löschen: dasselbe, für diesen Agenten.
- Ein Tool zurückziehen oder ändern: Laufende Aufrufe davon werden gestoppt.

Ein Agent darf 300 Anfragen pro Minute senden, gezählt auf allen Knoten, abgelehnte eingeschlossen; darüber hinaus antwortet der
Endpunkt bis zur nächsten Minute mit `429` (jeder Knoten merkt sich das und zählt diese Anfragen daher nicht). Eine
fehlgeschlagene Anmeldung (ein falsches Token) wird nicht gegen eine Adresse gezählt: Agenten-Tokens enthalten ein
256-Bit-Geheimnis, das sich nicht erraten lässt, und das Sperren einer Adresse würde jeden Agenten dahinter aussperren.

Ein Skript, das auf einem Gerät bereits gestartet ist, läuft dort weiter, bis es endet oder sein Zeitlimit erreicht: Procy hört
auf, darauf zu warten, und erfasst den Aufruf als abgebrochen, kann es aber auf dem Gerät nicht stoppen.

## Was erfasst wird {#what-is-recorded}

Jeder Aufruf steht im Audit-Protokoll (Anwendung `agent.tool`) mit dem Agenten (`agent:<name>/<id>`), dem Tool und seiner
Version, dem Gerät, den Argumenten (vertrauliche als `[redacted]`, lange gekürzt; bei HTTP die Methode, der Pfad und ein Hash des
Bodys) und dem Ergebnis. Eine Ablehnung wird einmal erfasst; dieselbe Art von Ablehnung desselben Tools auf demselben Gerät wird
danach gezählt, egal was der Agent gesendet hat, und die Zahl etwa eine Minute später erfasst. Text, den ein Agent gewählt hat
(ein Name, ein Wert), wird überall dort, wo Procy ihn wiederholt, auf 64 Zeichen gekürzt: in seinen Antworten, im Serverprotokoll
und im Audit-Protokoll. Eine schreibgeschützte Organisation oder eine, die ihre Transfergrenze überschritten hat, lehnt Agenten
ebenfalls ab, aber erst, nachdem ihr Token geprüft ist. Änderungen an Agenten, Tokens, Tools und dem Schalter werden mit dem
Administrator erfasst, der sie vorgenommen hat; nimmt ein Plattformbetreiber sie vor, werden die Administratoren der Organisation
zusätzlich per E-Mail informiert, wie beim API-Token eines Dienstkontos. Was ein Agent zurückbekommen hat, wird einen Tag lang
aufbewahrt, damit `procy_call_status` es ihm beantworten kann, und dann vergessen; die Aufrufe selbst werden 90 Tage lang
aufbewahrt (das Audit-Protokoll führt einen eigenen Eintrag). Bibliotheksversionen, die ein Tool ausführt, bleiben erhalten, wenn
alte Versionen bereinigt werden.

## Das verbleibende Risiko {#the-risk-that-remains}

Behandeln Sie einen Agenten wie einen Benutzer, den jeder steuern könnte, der ihm Text vorlegen kann: eine Webseite, eine E-Mail,
ein Ticket oder die Ausgabe eines Geräts. Procy begrenzt, was er tun kann; es kann ihn nicht dazu bringen, das Richtige zu tun.

- **Ausgaben sind nicht vertrauenswürdig.** Procy kennzeichnet, was ein Gerät oder ein Dienst geantwortet hat, als nicht
  vertrauenswürdige Daten, zwischen Markierungen, die das Gerät nicht fälschen kann, und sagt das dem Agenten; ob ein Client und
  sein Modell das beachten, liegt jedoch bei ihnen.
- **Tools sind so sicher, wie Sie sie machen.** Ein Skript, das ausführt, was ihm übergeben wird, oder ein Dienst-Endpunkt, der
  über `GET` etwas ändert, gibt diese Macht an den Agenten weiter. Veröffentlichen Sie eng gefasste Tools, behalten Sie die
  Genehmigung **Jeder Aufruf** für alles bei, was ein Gerät verändert, und geben Sie Agenten die wenigsten Geräte, mit denen es
  funktioniert.
- **Genehmigungen zeigen, was ausgeführt wird, nicht, was es bedeutet.** Lesen Sie die Argumente und den Body, bevor Sie
  genehmigen.
- **Tokens sind Schlüssel.** Wer das Token eines Agenten hat, ist dieser Agent. Geben Sie Tokens ein Ablaufdatum, bewahren Sie sie
  im Secret-Speicher des Clients auf und löschen Sie sie, wenn Sie fertig sind.
- **Geheimnisse in anderen Kodierungen.** Procy entfernt einen Tresorwert aus Antworten in den Kodierungen, die es kennt
  (Klartext, URL, Base64, JSON); ein Dienst, der ihn auf andere Weise umgewandelt oder als Teil eines größeren kodierten Werts
  zurückgibt, könnte ihn dennoch preisgeben.
- **Gerätenamen erreichen den Agenten.** Ein Tool listet seine Geräte nach Namen auf (nur Buchstaben, Ziffern, Leerzeichen und
  `. _ : -`; zwei Geräte mit demselben Namen erhalten ihre IDs in Klammern), daher kann jeder, der ein Gerät benennt, dem Agenten
  Worte vorlegen. Ein Aufruf nennt ein Gerät über eine exakte Bezeichnung, die genau ein Gerät hat, sonst wird er abgelehnt.
- **Parameter sind auf dem Gerät und im Jobverlauf sichtbar**, vertrauliche eingeschlossen, für jeden, der die Prozesse des Geräts
  lesen kann oder in Procy Befehle ausführen darf.
