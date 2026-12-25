---
title: "Tunnel auf Subdomains"
weight: 50
slug: tunnels-on-subdomains
source_hash: 6c0d47bbc17e80110604e09c075ae2f66254f7484694bd9e54c94d067e0bba73
---
{{< toc >}}

**Nur selbst gehostet.** Ein selbst gehosteter Server kann Browser-Tunnel auf einer zufälligen Subdomain auf Port 443 bereitstellen, etwa `https://pio0toazivaeGheif2.tunnels.example.com`, statt auf einem zufälligen Port wie `https://procy.example.com:34567`. Nutzen Sie das dort, wo Firewalls ausgehende Verbindungen zu ungewöhnlichen Ports blockieren.

Subdomains sind für Tunnel gedacht, die über den HTTPS-Proxy des Servers laufen: Webseiten mit dem [Reverse Proxy](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages), [VNC im Browser](/docs/remote-access/novnc-proxy/) und [RDP im Browser](/docs/remote-access/rdp-proxy/). Reine Port-Tunnel (etwa SSH) behalten ihren Port.

Ein Tunnel auf einer Subdomain ist trotzdem ein öffentlicher Port, erreichbar für jeden, der seinen Namen findet. Er folgt wie jeder andere Tunnel der Einstellung [Öffentliche Ports](/docs/remote-access/managing-tunnels/#public-ports-in-your-organization) der Organisation: Sind Ports ausgeschaltet, öffnet sich keiner, und ist eine IP-Liste vorgeschrieben, braucht der Proxy eine Liste, deren Einträge nicht weiter gefasst sind als /8 für IPv4 oder /32 für IPv6. Eine Änderung der Liste beendet die offenen Seiten und WebSockets von Adressen, die sie nicht mehr zulässt.

`rportd` leitet die Subdomains mit [Caddy](https://caddyserver.com/) weiter. Es startet, konfiguriert und beendet Caddy selbst; Sie schreiben keine Caddy-Konfiguration.

## Voraussetzungen {#prerequisites}

* Der [HTTPS-Tunnel-Proxy](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages) ist aktiviert.
* Caddy ist auf demselben Host wie `rportd` installiert (nicht in einem separaten Container; `rportd` spricht über einen Unix-Socket mit ihm).
* Ein Wildcard-DNS-Eintrag und ein Wildcard-Zertifikat für die Subdomains.

### Caddy installieren {#install-caddy}

Installieren Sie Caddy [mit Ihrem Paketmanager](https://caddyserver.com/docs/install#debian-ubuntu-raspbian), damit es mit dem Betriebssystem aktualisiert wird, oder laden Sie das Programm herunter:

```bash
sudo curl -L "https://caddyserver.com/api/download?os=linux&arch=amd64" -o /usr/local/bin/caddy
sudo chmod +x /usr/local/bin/caddy
```

Dann:

* **Erlauben Sie ihm, Port 443 zu belegen.** Weder `rportd` noch Caddy laufen als root, geben Sie Caddy daher die Fähigkeit dazu: `sudo setcap 'cap_net_bind_service=+ep' $(which caddy)`. Fehlt `setcap`, installieren Sie `libcap2-bin`.
* **Deaktivieren Sie Caddys eigenen Dienst**, falls das Paket einen installiert hat, damit er nicht mit dem Caddy konkurriert, den `rportd` startet: `sudo systemctl disable --now caddy`.

### Wildcard-DNS-Eintrag {#wildcard-dns-record}

Legen Sie einen Wildcard-Eintrag für die Subdomains an, zum Beispiel `*.tunnels.example.com`, der auf den Server zeigt. API und Weboberfläche dürfen innerhalb derselben Wildcard liegen (zum Beispiel `*.example.com` für die Tunnel und `procy.example.com` für die API); dann brauchen Sie keinen zweiten Eintrag.

### Wildcard-Zertifikat {#wildcard-certificate}

Sie brauchen ein Zertifikat für `*.tunnels.example.com`. Mit Let's Encrypt erfordert eine Wildcard die DNS-Challenge:

```bash
sudo certbot certonly --manual --preferred-challenges dns -d '*.tunnels.example.com'
```

certbot zeigt einen anzulegenden TXT-Eintrag an und wartet dann. Prüfen Sie, ob der Eintrag sichtbar ist, bevor Sie fortfahren:

```shell
dig -t txt _acme-challenge.tunnels.example.com
```

Prüfen Sie, ob das Ergebnis ein Wildcard-Zertifikat ist:

```bash
openssl x509 -noout -subject -in /etc/letsencrypt/live/tunnels.example.com/fullchain.pem
```

Der Benutzer, unter dem `rportd` läuft (meist `rport`), muss Zertifikat und Schlüssel lesen können. Let's Encrypt macht sie nur für root lesbar; geben Sie dem Benutzer `rport` Lesezugriff, zum Beispiel über eine Gruppe.

## Den Server konfigurieren {#configure-the-server}

Es gibt zwei Varianten:

1. **Getrennte Ports:** Die Subdomains lauschen auf 443, API und Weboberfläche auf einem anderen Port (etwa 8443) mit ihrem eigenen integrierten Webserver.
2. **Gemeinsamer Port:** Subdomains, API und Weboberfläche verwenden alle 443. Caddy leitet alles weiter, und die API läuft dahinter ohne TLS.

### Getrennte Ports {#split-ports}

Fügen Sie `rportd.conf` einen Abschnitt `[caddy-integration]` hinzu:

```toml
[caddy-integration]
  ## Path to the caddy binary.
  caddy = "/usr/bin/caddy"
  ## Where caddy listens for subdomain tunnels.
  address = "0.0.0.0:443"
  ## The domain the random subdomains are made under, without the "*.".
  subdomain_prefix = "tunnels.example.com"
  ## The wildcard certificate for that domain.
  cert_file = "/etc/letsencrypt/live/tunnels.example.com/fullchain.pem"
  key_file = "/etc/letsencrypt/live/tunnels.example.com/privkey.pem"
```

Der Port in `address` muss sich von dem in `[api] address` unterscheiden. Starten Sie `rportd` neu.

### Gemeinsamer Port {#shared-port}

Fügen Sie demselben Abschnitt den Hostnamen und das Zertifikat der API hinzu:

```toml
  ## The host name of the API and web interface.
  api_hostname = "procy.example.com"
  ## Its certificate, even if the wildcard certificate covers it.
  api_cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  api_key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
  ## The port of [api] address. The API must run without TLS.
  api_port = "3000"
```

und betreiben Sie die API auf diesem Port ohne TLS (kommentieren Sie `cert_file` und `key_file` in `[api]` aus):

```toml
[api]
  address = "127.0.0.1:3000"
  #cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  #key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
```

Starten Sie `rportd` neu.

## Verwenden {#use-it}

Legen Sie einen Tunnel mit dem Browser-Proxy an (`http_proxy=1` über die API oder **Im Browser über den integrierten HTTP-Proxy öffnen** im Tunnelformular). Die Antwort enthält eine `tunnel_url` mit der Subdomain, und die Weboberfläche öffnet diese URL statt des Ports. `GET /api/v1/status` meldet `"subdomain_tunnels": true` unter `capabilities`.

## Fehlerbehebung {#troubleshooting}

1. Startet `rportd` nicht, lesen Sie den Grund mit `journalctl -u rportd.service --no-pager -e` und sehen Sie sich `/var/log/rport/rportd.log` an.
2. Setzen Sie `log_level = "debug"` in `rportd.conf`, um mehr Details zu erhalten.
3. Listen Sie die aktuellen Routen von Caddy und die aktiven Subdomains auf (der Socket liegt im `data_dir` des Servers):

    ```bash
    curl -s http://localhost/config/apps/http/servers/srv0/routes \
      --unix-socket /var/lib/rport/caddy-admin.sock -H "host:unix" | jq
    ```
