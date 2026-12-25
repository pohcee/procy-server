---
title: "Túneles en subdominios"
weight: 50
slug: tunnels-on-subdomains
source_hash: 6c0d47bbc17e80110604e09c075ae2f66254f7484694bd9e54c94d067e0bba73
---
{{< toc >}}

**Solo autoalojado.** Un servidor autoalojado puede publicar los túneles del navegador en un subdominio aleatorio en el
puerto 443, como `https://pio0toazivaeGheif2.tunnels.example.com`, en lugar de en un puerto aleatorio como
`https://procy.example.com:34567`. Úsalo cuando los cortafuegos bloqueen las conexiones salientes a puertos poco
habituales.

Los subdominios están pensados para los túneles que pasan por el proxy HTTPS del servidor: páginas web con el [proxy
inverso](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages), [VNC en el
navegador](/docs/remote-access/novnc-proxy/) y [RDP en el navegador](/docs/remote-access/rdp-proxy/). Los túneles de
puerto simples (como SSH) conservan su puerto.

Un túnel en un subdominio sigue siendo un puerto público, al que puede llegar cualquiera que encuentre su nombre. Sigue
la configuración de [puertos públicos](/docs/remote-access/managing-tunnels/#public-ports-in-your-organization) de la
organización como cualquier otro túnel: con los puertos desactivados no se abre ninguno, y si se exige una lista de IP,
el proxy necesita una lista, sin ninguna entrada más amplia que /8 en IPv4 o /32 en IPv6. Al cambiar la lista se cierran
las páginas y los websockets abiertos desde direcciones que ya no permite.

`rportd` enruta los subdominios con [Caddy](https://caddyserver.com/). Él mismo inicia, configura y detiene Caddy; tú no
escribes ninguna configuración de Caddy.

## Requisitos previos {#prerequisites}

* El [proxy HTTPS de túneles](/docs/remote-access/managing-tunnels/#reverse-proxy-for-web-pages) está activado.
* Caddy está instalado en el mismo host que `rportd` (no en un contenedor aparte; `rportd` se comunica con él por un socket Unix).
* Un registro DNS comodín y un certificado comodín para los subdominios.

### Instalar Caddy {#install-caddy}

Instala Caddy [con tu gestor de paquetes](https://caddyserver.com/docs/install#debian-ubuntu-raspbian), para que se
actualice con el sistema operativo, o descarga el binario:

```bash
sudo curl -L "https://caddyserver.com/api/download?os=linux&arch=amd64" -o /usr/local/bin/caddy
sudo chmod +x /usr/local/bin/caddy
```

Después:

* **Permítele usar el puerto 443.** Ni `rportd` ni Caddy se ejecutan como root, así que dale a Caddy esa capacidad:
  `sudo setcap 'cap_net_bind_service=+ep' $(which caddy)`. Si falta `setcap`, instala `libcap2-bin`.
* **Desactiva el servicio propio de Caddy** si el paquete instaló uno, para que no compita con el Caddy que inicia
  `rportd`: `sudo systemctl disable --now caddy`.

### Registro DNS comodín {#wildcard-dns-record}

Crea un registro comodín para los subdominios, por ejemplo `*.tunnels.example.com`, que apunte al servidor. La API y la
interfaz web pueden estar dentro del mismo comodín (por ejemplo `*.example.com` para los túneles y `procy.example.com`
para la API); en ese caso no necesitas un segundo registro.

### Certificado comodín {#wildcard-certificate}

Necesitas un certificado para `*.tunnels.example.com`. Con Let's Encrypt, un comodín requiere el desafío DNS:

```bash
sudo certbot certonly --manual --preferred-challenges dns -d '*.tunnels.example.com'
```

certbot muestra un registro TXT que debes crear y luego espera. Comprueba que el registro es visible antes de continuar:

```shell
dig -t txt _acme-challenge.tunnels.example.com
```

Comprueba que el resultado es un certificado comodín:

```bash
openssl x509 -noout -subject -in /etc/letsencrypt/live/tunnels.example.com/fullchain.pem
```

El usuario con el que se ejecuta `rportd` (normalmente `rport`) debe poder leer el certificado y la clave. Let's Encrypt
los deja legibles solo para root; da al usuario `rport` acceso de lectura, por ejemplo mediante un grupo.

## Configurar el servidor {#configure-the-server}

Hay dos disposiciones posibles:

1. **Puertos separados:** los subdominios escuchan en el 443, y la API y la interfaz web en otro puerto (como el 8443) con su propio servidor web integrado.
2. **Puerto compartido:** los subdominios, la API y la interfaz web usan todos el 443. Caddy enruta todo y la API funciona detrás de él sin TLS.

### Puertos separados {#split-ports}

Añade una sección `[caddy-integration]` a `rportd.conf`:

```toml
[caddy-integration]
  ## Ruta al binario de caddy.
  caddy = "/usr/bin/caddy"
  ## Dónde escucha caddy los túneles en subdominios.
  address = "0.0.0.0:443"
  ## El dominio bajo el que se crean los subdominios aleatorios, sin el "*.".
  subdomain_prefix = "tunnels.example.com"
  ## El certificado comodín de ese dominio.
  cert_file = "/etc/letsencrypt/live/tunnels.example.com/fullchain.pem"
  key_file = "/etc/letsencrypt/live/tunnels.example.com/privkey.pem"
```

El puerto de `address` debe ser distinto del de `[api] address`. Reinicia `rportd`.

### Puerto compartido {#shared-port}

Añade el nombre de host y el certificado de la API a la misma sección:

```toml
  ## El nombre de host de la API y de la interfaz web.
  api_hostname = "procy.example.com"
  ## Su certificado, aunque el certificado comodín lo cubra.
  api_cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  api_key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
  ## El puerto de [api] address. La API debe funcionar sin TLS.
  api_port = "3000"
```

y ejecuta la API en ese puerto sin TLS (comenta `cert_file` y `key_file` en `[api]`):

```toml
[api]
  address = "127.0.0.1:3000"
  #cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  #key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
```

Reinicia `rportd`.

## Uso {#use-it}

Crea un túnel con el proxy del navegador (`http_proxy=1` a través de la API, o **Abrir en el navegador mediante el proxy
HTTP integrado** en el formulario del túnel). La respuesta contiene una `tunnel_url` con el subdominio, y la interfaz
web abre esa URL en lugar del puerto. `GET /api/v1/status` indica `"subdomain_tunnels": true` en `capabilities`.

## Solución de problemas {#troubleshooting}

1. Si `rportd` no arranca, consulta el motivo con `journalctl -u rportd.service --no-pager -e` y revisa `/var/log/rport/rportd.log`.
2. Define `log_level = "debug"` en `rportd.conf` para obtener más detalle.
3. Muestra las rutas actuales de Caddy y los subdominios activos (el socket está en el `data_dir` del servidor):

    ```bash
    curl -s http://localhost/config/apps/http/servers/srv0/routes \
      --unix-socket /var/lib/rport/caddy-admin.sock -H "host:unix" | jq
    ```
