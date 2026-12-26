---
title: "HTTPS para la API y la interfaz"
weight: 30
slug: securing-rportd-with-https
source_hash: 0cb09d5b448e9ceb70f5c037d282d5ea261937de5f2575fbce37cba9c2433740
---
{{< toc >}}

Sirve la API y la interfaz web de un servidor autoalojado por HTTPS. `rportd` lo hace por sí mismo, sin proxy inverso:
con certificados de Let's Encrypt de su cliente ACME integrado, o con archivos de certificado que gestionas tú. En
[procy.sh](https://procy.sh) esto ya está hecho.

{{< hint type=caution title="Usa siempre cifrado" >}}
Incluso en tu intranet. Espiar HTTP sin cifrar es trivial, y tus contraseñas y tokens viajan en cada solicitud.
{{< /hint >}}

## Usar el ACME integrado {#use-the-built-in-acme}

El cliente ACME integrado obtiene y renueva certificados de Let's Encrypt mientras el servidor funciona, sin reinicios.
Necesitas un nombre de host con un registro DNS público que apunte al servidor. En `rportd.conf`:

```text
[api]
  address = "0.0.0.0:443"
  ## El nombre de host debe tener un registro DNS público antes de iniciar el servidor.
  base_url = "https://procy.example.com"
  enable_acme = true
```

Let's Encrypt valida la solicitud por el puerto 443 o el puerto 80; no funciona ningún otro puerto. Si la API no escucha
en el 443, responde a la validación en el puerto 80 en la sección `[server]`:

```text
[server]
  acme_http_port = 80
```

`acme_http_port` puede ser otro puerto local, pero entonces el cortafuegos o un proxy deben dirigir hacia él el puerto
público 80. Si no puedes exponer a internet el puerto 80 ni el 443, no funcionarán ni el ACME integrado ni `certbot`:
usa certificados de otra fuente (más abajo).

Para el **proxy de túneles** de [noVNC](/docs/remote-access/novnc-proxy/), [RDP](/docs/remote-access/rdp-proxy/) y otros
túneles HTTP, define `tunnel_enable_acme = true` y un `tunnel_host` con un registro DNS público en `[server]`. El
certificado se solicita para `tunnel_host`.

Los certificados se guardan en `<data_dir>/acme`, normalmente `/var/lib/rport/acme`. Si algo falla, ejecuta el servidor
con `log_level = "debug"` en `[logging]` para ver los detalles.

## Usar tus propios archivos de certificado {#use-your-own-certificate-files}

Indica a `rportd` un certificado (o una cadena) y su clave. La clave no debe estar protegida con contraseña. Cuando
ambos están definidos, la API pasa de HTTP a HTTPS:

```text
[api]
  address = "0.0.0.0:3000"
  ## Incluye los certificados intermedios en cert_file.
  cert_file = "/etc/letsencrypt/live/procy.example.com/fullchain.pem"
  key_file = "/etc/letsencrypt/live/procy.example.com/privkey.pem"
```

Reinicia `rportd` después de cambiar los archivos en la configuración y comprueba la instalación:

```shell
curl -Iv -u admin:$PASSWORD https://procy.example.com:3000/api/v1/status
```

### Obtener certificados con certbot {#get-certificates-with-certbot}

El puerto 80 debe estar libre y ser accesible desde internet mientras se ejecuta certbot. Si `rportd` usa el puerto 80, detenlo primero.

```shell
DOMAIN=procy.example.com
sudo apt install certbot
sudo certbot certonly -d $DOMAIN -n --agree-tos --standalone -m <YOUR_EMAIL>
# los archivos de certbot solo los puede leer root: deja que el grupo rport los lea
sudo chgrp -R rport /etc/letsencrypt/live/ /etc/letsencrypt/archive/
sudo chmod -R g+rX /etc/letsencrypt/live/ /etc/letsencrypt/archive/
```

La clave, los certificados y las cadenas están ahora en `/etc/letsencrypt/live/$DOMAIN/`.

### Renovarlos {#renew-them}

En Ubuntu y Debian, el paquete certbot instala un temporizador de systemd que renueva los certificados (consulta
`systemctl list-timers certbot*`). En otros sistemas, ejecuta `certbot -q renew` desde cron dos veces al día.

{{< hint type=important title="Añade un hook de despliegue" >}}
Sin él, `rportd` sigue sirviendo el certificado antiguo, y puede que no pueda leer los archivos nuevos. Añade a
`/etc/letsencrypt/renewal-hooks/deploy/` un script que repita los `chgrp`/`chmod` anteriores y ejecute
`systemctl restart rportd`.
{{< /hint >}}

## Detrás de un proxy inverso {#behind-a-reverse-proxy}

Si un proxy inverso (Caddy, nginx, un balanceador de carga en la nube) termina TLS delante de la API, indica sus direcciones en `trusted_proxies`:

```text
[api]
  ## Proxies inversos (direcciones IP o rangos CIDR) delante de rportd.
  trusted_proxies = ["127.0.0.1/32"]
```

`rportd` toma la dirección IP del cliente de `X-Forwarded-For` solo cuando la solicitud viene de una de estas
direcciones; si no, usa la dirección de la conexión. La IP se usa para los bloqueos por inicio de sesión, el registro de
auditoría, las sesiones y el emparejamiento. Sin `trusted_proxies`, todas las solicitudes parecen venir del proxy, así
que los inicios de sesión fallidos de un usuario bloquean a todos. No incluyas direcciones que no sean proxies:
cualquiera que se conecte desde ellas podría falsear su IP.

Define en `base_url` la URL pública `https://`, para que los enlaces que genera el servidor (emparejamiento, correos)
apunten al proxy. Los clientes también pueden llegar al listener de clientes a través de un proxy TLS (SSH sobre HTTPS);
en ese caso, dales una URL de servidor `https://`.
