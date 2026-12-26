---
title: 'Autenticación de clientes'
weight: 50
slug: client-authentication
source_hash: 92ca97f96e69a5532e7bb4cec7e392172ae799c14ab265c818c6329442672eaf
---

{{< toc >}}

Elige dónde guarda un servidor autoalojado las credenciales con las que inician sesión los clientes: un id de
autenticación de cliente y una contraseña. En [procy.sh](https://procy.sh), y en cualquier servidor sobre
[Postgres](/docs/self-hosting/postgres/), las credenciales están en la base de datos y las gestionas en la página
**Credenciales de dispositivo** de la interfaz web o a través de la API; puedes saltarte esta página.

Un servidor independiente lee las credenciales de los clientes de una de estas tres fuentes:

1. una única credencial en el archivo de configuración;
2. un archivo JSON;
3. una tabla de base de datos.

Usa solo una; no se pueden combinar. Con un archivo o una tabla puedes gestionar las credenciales a través de la API y de la interfaz.

## Una única credencial {#a-single-credential}

{{< hint type=caution >}}
No apto para producción. Si todos los clientes comparten una credencial, no puedes bloquear a un solo cliente y, si se
filtra la contraseña, tienes que volver a configurar todos los clientes.
{{< /hint >}}

En la sección `[server]` de `rportd.conf`:

```text
auth = "rport:a-strong-password12345"
```

`rportd` se niega a arrancar con la credencial de ejemplo `clientAuth1:1234` de `rportd.example.conf`. Reinicia `rportd` para aplicar el cambio.

Un cliente pasa la credencial de una de estas tres formas; gana la primera que se encuentra:

1. la línea de comandos: `--auth rport:a-strong-password12345`;
2. su archivo de configuración, en la sección `[client]`: `auth = "rport:a-strong-password12345"`;
3. la variable de entorno `RPORT_AUTH`.

## Un archivo {#a-file}

Para tener una credencial por cliente, crea un archivo JSON, por ejemplo `/var/lib/rport/client-auth.json`:

```json
{
    "client1": "yienei5Ch-quoo3Eiv",
    "client2": "ieRi1Noo2-Thaech4u",
    "client3": "Oow8ooqu-ahGh2iet"
}
```

e indícalo en la sección `[server]`:

```text
auth_file = "/var/lib/rport/client-auth.json"
```

`rportd` solo lee el archivo al arrancar; los cambios hechos mientras se ejecuta no tienen efecto hasta un reinicio.
Para gestionar las credenciales a través de la API y de la interfaz, haz que el usuario `rport` pueda escribir en el
archivo (`chown rport /var/lib/rport/client-auth.json`).

## Usar una tabla de base de datos {#using-a-database-table}

Configura primero la conexión a la base de datos en la sección `[database]` de `rportd.conf`. Se admiten MySQL/MariaDB y
SQLite; la [configuración de ejemplo](https://github.com/pohcee/procy-server/blob/main/rportd.example.conf) explica los
ajustes. Crea tú mismo la tabla:

{{< tabs "create-table" >}}
{{< tab "MySQL/MariaDB" >}}

```sql
CREATE TABLE `clients_auth` (
  `id` varchar(100) PRIMARY KEY,
  `password` varchar(100) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
```

{{< /tab >}}
{{< tab "SQLite" >}}

```sql
CREATE TABLE `clients_auth` (
  `id` varchar(100) PRIMARY KEY,
  `password` varchar(100) NOT NULL
);
```

{{< /tab >}}
{{< /tabs >}}

Después indica la tabla en la sección `[server]` y reinicia `rportd`:

```text
auth_table = "clients_auth"
```

## En Postgres {#on-postgres}

En un servidor con `[storage] backend = "postgres"` se rechazan los ajustes `auth`, `auth_file` y `auth_table`: las
credenciales se guardan en Postgres, como hashes argon2id. Cuando creas una, la contraseña se muestra una sola vez (si
la dejas vacía, el servidor genera una); después nadie puede leerla, ni siquiera un administrador. Los id de
autenticación de cliente son únicos en todas las organizaciones del servidor, porque el id indica al servidor a qué
organización pertenece un cliente. [Pasar a Postgres](/docs/self-hosting/postgres/#move-a-standalone-server-to-postgres)
conserva los id y las contraseñas existentes, así que los clientes siguen funcionando sin cambios.

## Gestionar las credenciales a través de la API {#manage-credentials-through-the-api}

El endpoint `/clients-auth` de la [API](/docs/api/) enumera, añade y elimina credenciales y establece contraseñas nuevas
(solo administradores). No está disponible con una única credencial.

Enumera las credenciales (los servidores independientes muestran las contraseñas; los servidores Postgres, no):

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/clients-auth | jq
```

Añade una:

```shell
curl -X POST https://procy.example.com/api/v1/clients-auth \
  -u admin:$PASSWORD \
  -H 'Content-Type: application/json' \
  --data-raw '{"id": "client4", "password": "<CLIENT_PASSWORD>"}'
```

Los id y las contraseñas necesitan al menos 3 caracteres. La API admite filtrado y paginación.

Da una contraseña nueva a una credencial existente (un cuerpo vacío, o `{}`, hace que el servidor genere una; o envía
`{"password": "<NEW_PASSWORD>"}`). La respuesta contiene la nueva contraseña, una sola vez:

```shell
curl -X POST https://procy.example.com/api/v1/clients-auth/client4/password \
  -u admin:$PASSWORD
```

```json
{"data": {"id": "client4", "password": "<NEW_PASSWORD>"}}
```

La nueva contraseña reemplaza a la antigua; es la forma de volver a ver una contraseña en Postgres, donde la antigua no
se puede leer. Un dispositivo conectado con la contraseña antigua sigue conectado, pero el servidor rechaza la
contraseña antigua en el siguiente inicio de sesión del dispositivo (una reconexión o un reinicio), así que actualiza el
ajuste `auth` del dispositivo o reinstala el cliente con la nueva contraseña. Un id desconocido recibe HTTP 404. El
cambio queda en el registro de auditoría, sin la contraseña.

Si una herramienta de terceros escribe directamente en el archivo o en la tabla, desactiva el acceso de escritura de la
API en `[server]`; las escrituras reciben entonces HTTP 403:

```text
auth_write = false
```
