---
title: "HTTPS für API und Weboberfläche (Let's Encrypt)"
weight: 30
slug: securing-rportd-with-https
source_hash: 0cb09d5b448e9ceb70f5c037d282d5ea261937de5f2575fbce37cba9c2433740
---
{{< toc >}}

Stellen Sie die API und die Weboberfläche eines selbst gehosteten Servers über HTTPS bereit. `rportd` erledigt das selbst, ohne Reverse Proxy: mit Let's-Encrypt-Zertifikaten aus seinem integrierten ACME-Client oder mit Zertifikatsdateien, die Sie selbst verwalten. Auf [procy.sh](https://procy.sh) ist das bereits für Sie erledigt.

{{< hint type=caution title="Verwenden Sie immer Verschlüsselung" >}}
Auch in Ihrem Intranet. Unverschlüsseltes HTTP lässt sich trivial mitschneiden, und Ihre Passwörter und Tokens werden mit jeder Anfrage übertragen.
{{< /hint >}}

## Das integrierte ACME verwenden {#use-the-built-in-acme}

Der integrierte ACME-Client bezieht und erneuert Let's-Encrypt-Zertifikate, während der Server läuft, ohne Neustarts. Sie brauchen einen Hostnamen mit einem öffentlichen DNS-Eintrag, der auf den Server zeigt. In `rportd.conf`:

```text
[api]
  address = "0.0.0.0:443"
  ## The hostname must have a public DNS record before you start the server.
  base_url = "https://procy.example.com"
  enable_acme = true
```

Let's Encrypt validiert die Anfrage über Port 443 oder Port 80; andere Ports funktionieren nicht. Lauscht die API nicht auf 443, beantworten Sie die Validierung im Abschnitt `[server]` auf Port 80:

```text
[server]
  acme_http_port = 80
```

`acme_http_port` darf ein anderer lokaler Port sein, dann muss aber die Firewall oder ein Proxy den öffentlichen Port 80 darauf abbilden. Können Sie weder Port 80 noch 443 zum Internet hin öffnen, funktionieren weder das integrierte ACME noch `certbot`: Verwenden Sie Zertifikate aus einer anderen Quelle (siehe unten).

Für den **Tunnel-Proxy** von [noVNC](/docs/remote-access/novnc-proxy/), [RDP](/docs/remote-access/rdp-proxy/) und anderen HTTP-Tunneln setzen Sie in `[server]` `tunnel_enable_acme = true` und einen `tunnel_host` mit öffentlichem DNS-Eintrag. Das Zertifikat wird für `tunnel_host` angefordert.

Zertifikate werden in `<data_dir>/acme` gespeichert, meist `/var/lib/rport/acme`. Geht etwas schief, starten Sie den Server mit `log_level = "debug"` in `[logging]`, um Details zu sehen.

## Eigene Zertifikatsdateien verwenden {#use-your-own-certificate-files}

Verweisen Sie `rportd` auf ein Zertifikat (oder eine Kette) und den zugehörigen Schlüssel. Der Schlüssel darf nicht passwortgeschützt sein. Sind beide gesetzt, wechselt die API von HTTP zu HTTPS:

```text
[api]
  address = "0.0.0.0:3000"
  ## Include intermediate certificates in cert_file.
  cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
```

Starten Sie `rportd` neu, nachdem Sie die Dateien in der Konfiguration geändert haben, und prüfen Sie dann die Einrichtung:

```shell
curl -Iv -u admin:$PASSWORD https://procy.example.com:3000/api/v1/status
```

### Zertifikate mit certbot beziehen {#get-certificates-with-certbot}

Port 80 muss frei und aus dem Internet erreichbar sein, während certbot läuft. Verwendet `rportd` Port 80, beenden Sie es zuerst.

```shell
DOMAIN=procy.example.com
sudo apt install certbot
sudo certbot certonly -d $DOMAIN -n --agree-tos --standalone -m <YOUR_EMAIL>
# Die Dateien von certbot kann nur root lesen: der Gruppe rport Lesezugriff geben
sudo chgrp -R rport /etc/letsencrypt/live/ /etc/letsencrypt/archive/
sudo chmod -R g+rX /etc/letsencrypt/live/ /etc/letsencrypt/archive/
```

Schlüssel, Zertifikate und Ketten liegen jetzt in `/etc/letsencrypt/live/$DOMAIN/`.

### Erneuern {#renew-them}

Unter Ubuntu und Debian installiert das certbot-Paket einen systemd-Timer, der Zertifikate erneuert (siehe `systemctl list-timers certbot*`). Anderswo führen Sie `certbot -q renew` zweimal täglich per cron aus.

{{< hint type=important title="Einen Deploy-Hook hinzufügen" >}}
Ohne ihn liefert `rportd` weiter das alte Zertifikat aus, und die neuen Dateien sind für es möglicherweise nicht lesbar. Legen Sie unter `/etc/letsencrypt/renewal-hooks/deploy/` ein Skript an, das das obige `chgrp`/`chmod` wiederholt und `systemctl restart rportd` ausführt.
{{< /hint >}}

## Hinter einem Reverse Proxy {#behind-a-reverse-proxy}

Terminiert ein Reverse Proxy (Caddy, nginx, ein Cloud-Load-Balancer) TLS vor der API, listen Sie seine Adressen in `trusted_proxies` auf:

```text
[api]
  ## Reverse proxies (IP addresses or CIDR ranges) in front of rportd.
  trusted_proxies = ["127.0.0.1/32"]
```

`rportd` übernimmt die IP-Adresse des Clients nur dann aus `X-Forwarded-For`, wenn die Anfrage von einer dieser Adressen kommt; andernfalls verwendet es die Adresse der Verbindung. Die IP wird für Anmeldesperren, das Audit-Protokoll, Sitzungen und die Kopplung verwendet. Ohne `trusted_proxies` scheint jede Anfrage vom Proxy zu kommen, sodass die fehlgeschlagenen Anmeldungen eines Benutzers alle sperren. Listen Sie keine Adressen auf, die keine Proxys sind: Jeder, der sich von dort verbindet, könnte seine IP fälschen.

Setzen Sie `base_url` auf die öffentliche `https://`-URL, damit Links, die der Server erzeugt (Kopplung, E-Mails), auf den Proxy zeigen. Auch Clients können den Client-Listener über einen TLS-Proxy erreichen (SSH über HTTPS); geben Sie ihnen dann eine `https://`-Server-URL.
