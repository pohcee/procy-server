---
title: "Túneles RDP en el navegador"
weight: 30
slug: rdp-proxy
source_hash: 598a7d12fad82e32bdd12b6815da679826d69bb3c426b8cea215a652afc6290a
---
{{< toc >}}

**Solo autoalojado.** Un servidor de Procy autoalojado puede mostrar un escritorio remoto de Windows en tu navegador, de
modo que no necesitas un cliente RDP. En Procy alojado, y en servidores que no lo tengan configurado, abre un túnel RDP
y conéctate con cualquier cliente RDP (consulta [gestionar túneles](/docs/remote-access/managing-tunnels/#connect)).

{{< hint type=tip >}}
El [escritorio remoto en el navegador](/docs/remote-access/remote-desktop/), más reciente, no necesita túnel ni página
de inicio de sesión, inicia sesión con credenciales guardadas y comprueba el certificado de la máquina. Úsalo, salvo que
necesites el túnel. Ambos pueden configurarse en un mismo servidor.
{{< /hint >}}

{{< hint type=note >}}
Esto abre un puerto en el servidor, por lo que sigue la configuración de [puertos
públicos](/docs/hosted/organizations/#public-ports) de tu organización: con los puertos públicos desactivados, no está
disponible. El [escritorio remoto en el navegador](/docs/remote-access/remote-desktop/) funciona en ambos casos.
{{< /hint >}}

## Cómo funciona {#how-it-works}

El servidor abre un túnel RDP hacia el dispositivo y coloca su proxy HTTPS delante. Cuando abres la dirección del proxy,
el servidor muestra una pequeña página de inicio de sesión (usuario, contraseña, dominio, seguridad y teclado). Después
de iniciar sesión, el navegador se comunica con el servidor por un WebSocket, y el servidor se conecta al puerto RDP a
través del demonio proxy de Apache Guacamole, `guacd`.

{{< mermaid class="text-center">}}
flowchart LR
  0[Tu navegador] -->|HTTPS, WebSocket| 1[Servidor de Procy] --> 2[guacd] --> 3[Túnel RDP] --> 4[Cliente de Procy] --> 5[RDP de Windows]
{{< /mermaid >}}

## Requisitos previos {#prerequisites}

* El [proxy HTTPS de túneles](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages):
  `tunnel_proxy_cert_file` y `tunnel_proxy_key_file` en `[server]`.
* `guacd` (1.4.x), en ejecución donde `rportd` pueda llegar a él. No necesitas una instalación completa de Guacamole,
  solo el demonio, que no requiere configuración.

## Instalar guacd {#install-guacd}

Elige una opción:

* Instala el paquete `guacd` de tu distribución, si lo tiene.
* Compila el servidor de Guacamole desde el código fuente, como se describe en la [guía de instalación de
  Guacamole](https://guacamole.apache.org/doc/gug/installing-guacamole.html).
* Ejecútalo en Docker, en la red del host, para que pueda llegar a los túneles que `rportd` abre en `127.0.0.1`:

  ```shell
  docker run -d --name=guacd --net=host --restart unless-stopped lscr.io/linuxserver/guacd
  ```

## Configurar el servidor {#configure-the-server}

Indica a `rportd` dónde está `guacd` en la sección `[server]` de `rportd.conf` y reinicia `rportd`:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
  guacd_address = "127.0.0.1:4822"
```

A partir de ahí, `GET /api/v1/status` indica `"browser_rdp": true` en `capabilities`.

## Abrir un escritorio {#open-a-desktop}

Crea el túnel con el esquema `rdp` y el proxy activado:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=3389 \
  -d scheme=rdp \
  -d http_proxy=1 \
  -d acl=203.0.113.7 | jq
```

Abre `https://procy.example.com:<lport>/` (o la `tunnel_url` de la respuesta, con
[subdominios](/docs/remote-access/tunnels-on-subdomains/)) e inicia sesión con una cuenta de Windows.

La página de inicio de sesión puede rellenarse de antemano con parámetros de consulta, por ejemplo
`/?username=Administrator&width=1280&height=800&security=nla&keyboard=en-us-qwerty`. La contraseña no puede pasarse de
esta forma.

`username`
: La cuenta con la que iniciar sesión.

`width`, `height`
: El tamaño de la pantalla en píxeles. De forma predeterminada, 1024 × 768.

`security`
: `any`, `nla`, `nla-ext`, `tls`, `vmconnect` o `rdp`. Windows suele usar `nla`. Consulta la [documentación de
Guacamole](https://guacamole.apache.org/doc/gug/configuring-guacamole.html#authentication-and-security).

`keyboard`
: La distribución de *tu* teclado: `en-us-qwerty`, `en-gb-qwerty`, `de-de-qwertz`, `de-ch-qwertz`, `fr-fr-azerty`,
`fr-be-azerty`, `fr-ch-qwertz`, `it-it-qwerty`, `es-es-qwerty`, `es-latam-qwerty`, `pt-br-qwerty`, `hu-hu-qwertz`,
`ja-jp-qwerty`, `no-no-qwerty`, `sv-se-qwerty` o `tr-tr-qwerty`.
