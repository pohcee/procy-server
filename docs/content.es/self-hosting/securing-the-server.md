---
title: "Proteger el servidor"
weight: 40
slug: securing-the-server
source_hash: 1ca2d0845c4b3c2eac486d5c598b399fa23531201739c77fdcde10b163335f14
---
{{< toc >}}

Refuerza la seguridad de un servidor de Procy autoalojado: qué protege de forma predeterminada y qué conviene añadir. En
[procy.sh](https://procy.sh) esto ya está hecho.

Un servidor suele exponer dos puertos TCP a internet:

* el **listener de clientes** (`[server] address`, puerto 8080 de forma predeterminada), donde se conectan los clientes;
* la **API** (`[api] address`), que también sirve la interfaz web.

Ambos requieren autenticación, así que unas contraseñas robustas te mantienen a salvo. Aun así, los intentos de inicio
de sesión le cuestan algo de trabajo al servidor, por lo que este ralentiza y bloquea a quienes intentan adivinar
contraseñas, y tú puedes bloquearlos a nivel de red con [fail2ban](https://www.fail2ban.org/).

## Secretos {#secrets}

`rportd` se niega a arrancar con los marcadores de posición y los valores de ejemplo de `rportd.example.conf` y de esta
documentación (`<YOUR_SEED>`, `<YOUR_SECRET>`, el secreto JWT de ejemplo documentado, `admin:foobaz`,
`clientAuth1:1234`), y con un `jwt_secret` de menos de 16 caracteres.

Si `jwt_secret` está vacío, `rportd` genera uno en el primer arranque y lo guarda como `rportd-jwt-secret.txt` (modo
0600) en el directorio de datos. Mantén ese archivo en privado e inclúyelo en la copia de seguridad junto con el resto
del directorio de datos. Define `jwt_secret` tú mismo solo cuando varios servidores deban aceptar los mismos tokens (por
ejemplo con `openssl rand -hex 32`); en [Postgres](/docs/self-hosting/postgres/) es obligatorio.

## El listener de clientes {#the-client-listener}

### Protección predeterminada {#default-protection}

Estos valores predeterminados de `[server]` protegen contra el intento de adivinar contraseñas:

```text
  ## Los clientes esperan estos segundos entre inicios de sesión fallidos, por id de autenticación de cliente.
  #client_login_wait = 2.0
  ## Tras este número de inicios de sesión fallidos seguidos, la IP de origen se bloquea
  ## durante ban_time segundos (HTTP 423).
  #max_failed_login = 5
  #ban_time = 3600
```

Los contadores solo se reinician con un inicio de sesión correcto o un reinicio. Los bloqueos son por dirección IP: si
varios clientes comparten una conexión a internet y uno de ellos tiene una contraseña incorrecta, los demás también
quedan bloqueados al volver a conectarse. Si todos los clientes llegan a través de un balanceador de carga, comparten su
dirección; define `max_failed_login = 0` para desactivar allí el bloqueo por IP (la espera por id sigue aplicándose).

{{< hint type=note >}}
Los inicios de sesión rechazados no son errores, así que no se registran en el nivel de registro `error`. Define
`log_level = "info"` en `[logging]` para verlos, algo que también necesita fail2ban.
{{< /hint >}}

### Bloquear con fail2ban {#ban-with-fail2ban}

En el puerto de clientes merece la pena bloquear dos tipos de visitantes:

* **Quienes intentan adivinar contraseñas.** El registro muestra
  `Failed login attempt for client auth id "abc", forcing to wait for 2s (<ip>)` y, una vez bloqueados,
  `Maximum of 5 login attempts reached. Visitor (<ip>) banned.`
* **Escáneres.** Internet está lleno de escáneres que buscan aplicaciones web vulnerables. Reciben HTTP 404 en el puerto
  de clientes, algo que un cliente de Procy nunca recibe, así que se puede bloquear cualquier IP que provoque un 404.
  Encuéntralos con `egrep " 404 [0-9]+\w+ \(.*\)" /var/log/rport/rportd.log`.

Crea el filtro `/etc/fail2ban/filter.d/rportd-client-connect.conf`:

```text
# Filtro de Fail2Ban para el listener de clientes de rportd
[Definition]
failregex = 404 [0-9]+\w+ \(<HOST>\)
            Failed login attempt for client auth id .* \(<HOST>\)$
            Visitor \(<HOST>\) banned
```

Pruébalo:

```shell
fail2ban-regex /var/log/rport/rportd.log /etc/fail2ban/filter.d/rportd-client-connect.conf
```

La salida cuenta las líneas que coinciden, las solicitudes que se bloquearían. Después crea la jail
`/etc/fail2ban/jail.d/rportd-client-connect.conf`. Define en `port` el puerto de tu listener de clientes
(`grep "address =" /etc/rport/rportd.conf`):

```text
[rportd-client-connect]
enabled  = true
port     = 8080
filter   = rportd-client-connect
logpath  = /var/log/rport/rportd.log
# bloquea una IP durante una hora tras dos coincidencias en 20 segundos
maxretry = 2
findtime = 20
bantime  = 3600
```

Reinicia fail2ban con `systemctl restart fail2ban` y comprueba la jail con `fail2ban-client status rportd-client-connect`.

{{< hint type=caution >}}
fail2ban incluye muchas reglas predeterminadas, y la jail de SSH está activada de forma predeterminada. Para ejecutar
solo la jail `rportd-client-connect`, deja solo su archivo en `/etc/fail2ban/jail.d/` (en Debian, elimina o comenta
`defaults-debian.conf`). `fail2ban-client status` muestra qué jails están activas.
{{< /hint >}}

## La API {#the-api}

### Usar HTTPS {#use-https}

Nunca expongas la API y la interfaz web por HTTP sin cifrar. Usa la [compatibilidad con HTTPS o
ACME](/docs/self-hosting/securing-rportd-with-https/) integrada, o un proxy inverso TLS.

### Intentos de adivinar contraseñas {#password-guessing}

La API tiene su propia protección en `[api]`:

```text
  ## Los usuarios esperan estos segundos entre inicios de sesión fallidos, por nombre de usuario.
  #user_login_wait = 2.0
  ## Tras este número de inicios de sesión fallidos, la IP de origen se bloquea durante ban_time segundos.
  #max_failed_login = 5
  #ban_time = 3600
```

Los bloqueos son por dirección IP. Detrás de un proxy inverso, indica el proxy en `trusted_proxies`; si no, todos los
usuarios comparten la dirección del proxy y los inicios de sesión fallidos de un usuario bloquean a todos. Consulta
[detrás de un proxy inverso](/docs/self-hosting/securing-rportd-with-https/#behind-a-reverse-proxy).

Para una capa adicional, activa la [autenticación de dos
factores](/docs/self-hosting/user-authentication/#two-factor-auth), o deja que los usuarios [inicien sesión con Google o
Microsoft](/docs/self-hosting/oidc/), que aplican su propio segundo factor (la verificación en dos pasos de Google, la
autenticación multifactor de Microsoft).

### Usuarios y permisos {#users-and-permissions}

* Los usuarios que no son administradores solo pueden usar lo que permiten sus grupos de usuarios. Si el almacén de
  usuarios no puede guardar permisos de grupo (un `auth_file` JSON o un único usuario), solo los administradores pueden
  ejecutar comandos y scripts, crear túneles o usar el almacén seguro, el programador y las subidas. Consulta el [modelo
  de permisos](/docs/hosted/permissions-model/).
* Con la [autenticación delegada](/docs/self-hosting/user-authentication/#delegated-authentication), `auth_header` solo
  se acepta desde `trusted_proxies`, y los usuarios solo se crean sobre la marcha con `create_missing_users = true`.
* Las contraseñas nuevas necesitan al menos `password_min_length` caracteres (14 de forma predeterminada) y deben
  superar la comprobación `password_zxcvbn_minscore`.
* Eliminar un usuario termina sus sesiones y revoca sus tokens de API al instante.

### Registro de auditoría {#audit-log}

Cada acción a través de la API se escribe en el registro de auditoría (`enable_audit_log`, activado de forma
predeterminada). Define `use_ip_obfuscation = true` si guardar las direcciones IP completas choca con tus normas de
privacidad.

## Puertos de túneles {#tunnel-ports}

Cada [túnel de puerto](/docs/remote-access/managing-tunnels/) abre un puerto público en el servidor, en el rango de
`[server] used_ports`, protegido solo por su lista de IP. Las personas no los necesitan: `procy` y el sitio web se
conectan a través de un inicio de sesión por el puerto de la API.

* **Deja que las organizaciones los desactiven.** Cada organización elige Desactivados, Con una lista de IP (sin ninguna
  entrada más amplia que /8 en IPv4 o /32 en IPv6) o Abiertos a todos en su página Organización. `[public_ports] max` en
  `rportd.conf` limita la elección para todas ellas; consulta [puertos
  públicos](/docs/self-hosting/fine-tuning-the-server/#public-ports). Con `max = "off"`, cierra también el rango de
  túneles en el cortafuegos.
* **Una lista de IP permite el acceso por dirección.** Entra todo aquel que esté detrás de una dirección permitida, como
  todos los equipos detrás de la dirección NAT de una oficina.
* **Vigílalos** en la [actividad de túneles](/docs/remote-access/tunnel-activity/): quién se conectó, desde dónde y qué
  túneles están abiertos a cualquier dirección.

## Qué rechaza un dispositivo {#what-a-device-refuses}

El propio `rport.conf` de un dispositivo puede rechazar las conexiones que establece el propio servidor
(`accept_from_server = false`: el terminal, el escritorio y los archivos del sitio web, las unidades, los túneles de
puerto) y las conexiones del `procy` de las personas (`accept_people = false`). Lo impone el dispositivo, haga lo que
haga el servidor. Los comandos, los scripts y la recepción de archivos no se ven afectados. Para mantener fuera a un
servidor bajo el control de otra persona, una sede pone ambos en `false`. Consulta [qué acepta el
dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts).
