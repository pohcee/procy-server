---
title: "Migrar desde OpenRPort"
weight: 120
slug: upgrading-from-openrport
source_hash: 36fd4a27c2e96580b0b51044ff23bc0feef5dca92aade34ad457d11f93e5d4b6
---

{{< toc >}}

Un servidor [OpenRPort](https://github.com/openrport/openrport) se puede actualizar a Procy sin moverlo. Los binarios,
el archivo de configuración y el directorio de datos conservan sus nombres (`rportd`, `rport`,
`/etc/rport/rportd.conf`), y Procy migra las bases de datos SQLite en su primer arranque.

## Qué sigue siendo compatible {#what-stays-compatible}

* **Clientes.** Los clientes de OpenRPort (probados con la 0.9.14) se conectan a un servidor de Procy sin cambios, y sus
  túneles, comandos, scripts y subidas de archivos siguen funcionando. No tienes que actualizar los clientes al mismo
  tiempo que el servidor. Un cliente de Procy también se conecta a un servidor de OpenRPort.
* **Datos.** Se conservan los clientes, las credenciales de clientes, los usuarios y grupos, los túneles guardados, las
  programaciones, los grupos de clientes, el historial de trabajos, los comandos y scripts guardados, y el almacén
  seguro. Los tokens de API y las sesiones iniciadas siguen siendo válidos.
* **Configuración.** Se sigue aceptando cualquier ajuste de OpenRPort. Algunos valores ahora se rechazan o necesitan un
  ajuste adicional; consulta [cambios en la configuración](#config-changes).

## Actualizar el servidor {#upgrade-the-server}

1. Detén el servidor: `sudo systemctl stop rportd`.
2. **Haz una copia de seguridad del directorio de datos** (`data_dir` en `rportd.conf`, normalmente `/var/lib/rport`).
   Procy migra las bases de datos, y OpenRPort no puede abrirlas después, así que la copia de seguridad es tu única
   forma de volver atrás.
3. Descarga `rportd_<version>_linux_x86_64.tar.gz` de la [última
   versión](https://github.com/pohcee/procy-server/releases/latest) y reemplaza el binario `rportd` (normalmente
   `/usr/local/bin/rportd`).
4. Inicia el servidor: `sudo systemctl start rportd`. Los clientes se vuelven a conectar por sí solos, y sus túneles vuelven.
5. Si no arranca, revisa el registro (`journalctl -u rportd`). Cada error de configuración indica el ajuste al que se
   refiere; consulta [cambios en la configuración](#config-changes).

La interfaz web de OpenRPort no está probada con Procy. Instala en su lugar la [interfaz web de Procy](/docs/self-hosting/web-ui/).

## Cambios en la configuración {#config-changes}

### Se rechazan los valores de ejemplo {#example-values-are-refused}

Procy no arranca con los valores de marcador de posición de la configuración de ejemplo:

| Ajuste | Valor rechazado |
| ------- | ------------- |
| `[server] key_seed` | `<YOUR_SEED>` |
| `[server] auth` | `clientAuth1:1234` |
| `[api] auth` | `admin:foobaz` |
| `[api] jwt_secret` | `<YOUR_SECRET>`, el valor de ejemplo de la documentación o cualquier cosa de menos de 16 caracteres |

Si tu servidor todavía usa alguno de ellos, necesitas valores nuevos, y dos de los cambios afectan a tus clientes:

* **Un nuevo `key_seed` le da al servidor una nueva huella digital.** Actualiza `fingerprint` en el `rport.conf` de cada
  cliente; si no, los clientes se niegan a conectarse con `ssh: handshake failed: invalid fingerprint`.
* **Unas nuevas credenciales de cliente** en `[server] auth` obligan a actualizar `auth` en el `rport.conf` de cada cliente.

Para `jwt_secret` también puedes eliminar la línea. En ese caso, Procy genera un secreto y lo guarda en el directorio de
datos, lo que cierra la sesión de todo el mundo una vez.

### La autenticación por cabecera necesita proxies de confianza {#header-authentication-needs-trusted-proxies}

Si inicias la sesión de los usuarios a través de un proxy inverso con `[api] auth_header`, indica las direcciones de los
proxies en `[api] trusted_proxies`, por ejemplo `trusted_proxies = ["127.0.0.1"]`. Procy no arranca sin ello. Además:

* Los usuarios desconocidos no se crean en su primer inicio de sesión salvo que definas `create_missing_users = true`.
  OpenRPort los creaba siempre que la autenticación por cabecera estuviera activada.
* Los usuarios creados de esa forma no reciben ningún grupo salvo que definas `default_user_group`. OpenRPort los ponía en Administrators.

### Direcciones IP de los clientes detrás de un proxy inverso {#client-ip-addresses-behind-a-reverse-proxy}

Procy solo lee `X-Forwarded-For` de las direcciones que figuran en `[api] trusted_proxies`. Si la API está detrás de un
proxy inverso y ese ajuste está vacío, el servidor arranca, pero el registro de auditoría, las sesiones y los bloqueos
por inicio de sesión registran la dirección del proxy en lugar de la del usuario. Añade el proxy a `trusted_proxies`.

## Cambios en los permisos {#permission-changes}

### Los usuarios de `auth` o `auth_file` ahora son solo administradores {#users-from-auth-or-auth_file-are-now-admin-only}

OpenRPort permitía que usuarios fuera del grupo Administrators ejecutaran comandos, abrieran túneles y leyeran el
almacén seguro cuando sus usuarios procedían de `[api] auth` o `auth_file`, que no pueden guardar permisos de grupo.
Procy lo rechaza. Solo los Administrators pueden usar comandos, scripts, túneles, el almacén seguro y las
programaciones, y el servidor registra una advertencia al arrancar.

Si tienes usuarios que no son administradores, pásalos a una [base de datos de
usuarios](/docs/self-hosting/user-authentication/) con `auth_group_details_table`, donde puedes dar a sus grupos los
permisos que necesitan. La alternativa es añadirlos a Administrators.

### Los comandos y los scripts comparten un permiso {#commands-and-scripts-share-one-permission}

El permiso `scripts` independiente ya no existe. Un grupo que puede ejecutar comandos también puede ejecutar scripts.
Los clientes siguen aplicando su propia configuración, así que un cliente con los scripts remotos desactivados sigue
rechazando scripts.

## Otras diferencias {#other-differences}

* **El emparejamiento está integrado.** Los comandos de una línea de «Install client» ya no usan pairing.openrport.io.
  Activa el [emparejamiento](/docs/devices/client-pairing/) propio de Procy con la sección `[pairing]`.
* **Entradas integradas en la biblioteca.** En su primer arranque, Procy añade algunas entradas a la biblioteca de
  comandos y scripts, como las actualizaciones del cliente y las del sistema operativo.
* **Postgres.** SQLite sigue siendo el valor predeterminado. Para pasar a Postgres más adelante, consulta [Postgres y clústeres](/docs/self-hosting/postgres/).
