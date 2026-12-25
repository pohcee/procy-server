---
title: "VNC en el navegador"
weight: 40
slug: novnc-proxy
source_hash: 77cbd222d0900703ae9997527c7fa1533ebeb43ad1e0392960505dba391b3eb5
---
{{< toc >}}

**Solo autoalojado.** Un servidor de Procy autoalojado puede mostrar un escritorio VNC en tu navegador con
[noVNC](https://novnc.com/), de modo que no necesitas un visor VNC y la sesión viaja por HTTPS en lugar de por el
protocolo VNC sin cifrar. En Procy alojado, y en servidores que no lo tengan configurado, abre un túnel VNC y usa un
visor VNC (consulta [gestionar túneles](/docs/remote-access/managing-tunnels/#connect)).

{{< hint type=note >}}
Esto abre un puerto en el servidor, por lo que sigue la configuración de [puertos
públicos](/docs/hosted/organizations/#public-ports) de tu organización: con los puertos públicos desactivados, no está
disponible. Usa en su lugar el [escritorio remoto en el navegador](/docs/remote-access/remote-desktop/) o un visor VNC
con `procy forward`.
{{< /hint >}}

## Cómo funciona {#how-it-works}

El servidor abre un túnel al puerto VNC del dispositivo y lo deja disponible solo en localhost. Delante de él, el proxy
HTTPS del servidor sirve la aplicación noVNC en el puerto del túnel en el servidor y retransmite el tráfico VNC por un
WebSocket. Al abrir esa dirección en un navegador se inicia la sesión.

## Requisitos previos {#prerequisites}

* El [proxy HTTPS de túneles](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages):
  `tunnel_proxy_cert_file` y `tunnel_proxy_key_file` en `[server]`.
* La aplicación noVNC en el sistema de archivos del servidor. Procy está probado con noVNC 1.3.0.

## Instalar noVNC {#install-novnc}

Descarga noVNC y descomprímelo donde `rportd` pueda leerlo, por ejemplo:

```shell
cd /tmp
curl -LO https://github.com/novnc/noVNC/archive/refs/tags/v1.3.0.zip
sudo unzip -d /var/lib/rport v1.3.0.zip
rm -f v1.3.0.zip
```

Así la aplicación queda en `/var/lib/rport/noVNC-1.3.0`.

## Configurar el servidor {#configure-the-server}

Define `novnc_root` en la sección `[server]` de `rportd.conf` con ese directorio y reinicia `rportd`:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
  novnc_root = "/var/lib/rport/noVNC-1.3.0"
```

A partir de ahí, `GET /api/v1/status` indica `"browser_vnc": true` en `capabilities`.

## Abrir un escritorio {#open-a-desktop}

Crea el túnel con el esquema `vnc` y el proxy activado:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=5900 \
  -d scheme=vnc \
  -d http_proxy=1 \
  -d acl=203.0.113.7 | jq
```

Abre `https://procy.example.com:<lport>/` (o la `tunnel_url` de la respuesta, con
[subdominios](/docs/remote-access/tunnels-on-subdomains/)) e introduce la contraseña VNC del dispositivo.
