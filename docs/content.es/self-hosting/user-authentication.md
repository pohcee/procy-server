---
title: "Autenticación de usuarios"
weight: 25
slug: user-authentication
source_hash: b621a46097ccca8dd36c3ff08282d7305534dcab42b0059f709c8508fb1d3cf2
---
{{< toc >}}

**Solo autoalojado.** Esta página trata dónde guarda un `rportd` autoalojado sus usuarios y contraseñas, el inicio de
sesión de dos factores y cómo delegar la autenticación en un proxy inverso. En Procy alojado, las personas inician
sesión con Google o Microsoft y los miembros se gestionan en [organizaciones](/docs/hosted/organizations/). Para los
tokens de API y las llamadas a la API, consulta [tokens de API y autenticación](/docs/api-and-cli/api-authentication/).

{{< hint type=tip >}}
Siempre que puedas, deja que las personas inicien sesión a través de tu proveedor de identidad con
[OIDC](/docs/self-hosting/oidc/) en lugar de guardar contraseñas en el servidor. Así, los scripts usan [tokens de
API](/docs/api-and-cli/api-authentication/).
{{< /hint >}}

## Guardar credenciales y gestionar usuarios {#storing-credentials-managing-users}

`rportd` lee sus usuarios de uno de estos tres lugares:

1. un único usuario con una contraseña en texto plano en `rportd.conf`,
2. un archivo de usuarios con contraseñas con hash bcrypt,
3. tablas de base de datos con contraseñas con hash bcrypt.

Usa exactamente uno; `rportd` se niega a arrancar con más de uno. Para gestionar los usuarios en la interfaz web o a
través de la API, guárdalos en una base de datos. Un servidor sobre [Postgres](/docs/self-hosting/postgres/) guarda los
usuarios en Postgres y no necesita ninguna de las opciones siguientes.

{{< hint type=important title="Los permisos necesitan una base de datos" >}}
Solo una base de datos con una tabla `group_details` (`auth_group_details_table`) puede guardar [permisos de grupos de
usuarios](/docs/hosted/permissions-model/). Con un único usuario o un archivo de usuarios, los permisos no se pueden
evaluar, así que solo los miembros de `Administrators` pueden ejecutar comandos y scripts, crear túneles o usar el
almacén seguro, el programador y las subidas; todos los demás usuarios reciben "403 Forbidden". `rportd` registra un
aviso sobre esto al arrancar.
{{< /hint >}}

### Un único usuario fijo {#hardcoded-single-user}

En la sección `[api]` de `rportd.conf`:

```toml
[api]
  auth = "admin:<your-password>"
```

`rportd` se niega a arrancar con las credenciales de ejemplo de `rportd.example.conf`. El inicio de sesión de dos
factores no está disponible con un único usuario.

### Archivo de usuarios {#user-file}

Para varios usuarios, crea un archivo JSON con contraseñas con hash bcrypt:

{{< tabs "user-file" >}}
{{< tab "2FA desactivada" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"]
  },
  {
    "username": "bunny",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Bunnies"]
  }
]
```

{{< /tab >}}
{{< tab "2FA por correo o Pushover" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"],
    "two_fa_send_to": "admin@example.com"
  }
]
```

{{< /tab >}}
{{< tab "Aplicación de autenticación (TOTP)" >}}

```json
[
  {
    "username": "admin",
    "password": "$2y$10$ezwCZekHE/qxMb4g9n6rU.XIIdCnHnOo.q2wqqA8LyYf3ihonenmu",
    "groups": ["Administrators"],
    "totp_secret": ""
  }
]
```

`totp_secret` se rellena cuando el usuario crea un secreto con `/me/totp-secret`.

{{< /tab >}}
{{< /tabs >}}

Indícaselo a `rportd`, por ejemplo `/var/lib/rport/api-auth.json`, y asegúrate de que no haya definida ninguna otra opción de autenticación:

```toml
[api]
  auth_file = "/var/lib/rport/api-auth.json"
```

El archivo se lee al arrancar y al recargar (`kill -SIGUSR1 <pid>`); los cambios mientras `rportd` se ejecuta no tienen
efecto hasta entonces. Crea hashes bcrypt con `htpasswd` de las utilidades de Apache y copia la parte que va después de
los dos puntos:

```shell
htpasswd -nbB admin 'Super-Secret$Passw0rD'
admin:$2y$05$Wgzg0fwtiCNYfP69k2uYKuYbmmFtd5RPK7W7mkgemuGkfXB2kgcdW
```

### Base de datos {#database}

Para guardar los usuarios en una base de datos (por ejemplo, para compartirlos con otro software), configura la conexión
global a la base de datos en la sección `[database]` de `rportd.conf` (MySQL/MariaDB o SQLite; consulta
`rportd.example.conf`) y después indica las tablas en `[api]`:

```toml
[api]
  #no deben estar definidos auth = ... ni auth_file = ...
  auth_user_table = "users"
  auth_group_table = "groups"
  auth_group_details_table = "group_details"
```

Crea las tablas. Las contraseñas llevan hash bcrypt; `two_fa_send_to` y `totp_secret` son necesarios para el inicio de sesión de dos factores.

{{< tabs "db-tables" >}}
{{< tab "MySQL/MariaDB" >}}

```toml
[database]
  db_type = "mysql"
  db_host = "localhost:3306"
  #db_host = "socket:/var/run/mysqld/mysqld.sock"
  db_user = "rport"
  db_password = "<password>"
  db_name = "rport"
```

```sql
CREATE TABLE `users` (
  `username` varchar(150) NOT NULL,
  `password` varchar(255) NOT NULL,
  `password_expired` bool NOT NULL default false,
  `two_fa_send_to` varchar(150),
  `token` varchar(128) default NULL,
  `totp_secret` longtext,
  UNIQUE KEY `username` (`username`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
CREATE TABLE `groups` (
  `username` varchar(150) NOT NULL,
  `group` varchar(150) NOT NULL,
  UNIQUE KEY `username_group` (`username`,`group`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
CREATE TABLE `group_details` (
  `name` varchar(150) NOT NULL,
  `permissions` longtext DEFAULT '{}',
  UNIQUE KEY `name` (`name`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8;
```

{{< /tab >}}
{{< tab "SQLite" >}}

```toml
[database]
  db_type = "sqlite"
  db_name = "/var/lib/rport/database.sqlite3"
```

Crea el archivo, propiedad del usuario `rport`, y las tablas:

```shell
sudo -u rport sqlite3 /var/lib/rport/database.sqlite3
```

```sql
CREATE TABLE "users" (
  "username" TEXT(150) NOT NULL,
  "password" TEXT(255) NOT NULL,
  "password_expired" BOOLEAN NOT NULL CHECK (password_expired IN (0, 1)) DEFAULT 0,
  "token" TEXT(36) DEFAULT NULL,
  "two_fa_send_to" TEXT(150),
  "totp_secret" TEXT
);
CREATE UNIQUE INDEX "main"."username" ON "users" ("username" ASC);
CREATE TABLE "groups" (
  "username" TEXT(150) NOT NULL,
  "group" TEXT(150) NOT NULL
);
CREATE UNIQUE INDEX "main"."username_group" ON "groups" ("username" ASC, "group" ASC);
CREATE TABLE "group_details" (
  "name" TEXT(150) NOT NULL,
  "permissions" TEXT DEFAULT "{}"
);
CREATE UNIQUE INDEX "main"."group_details_name" ON "group_details" ("name" ASC);
```

{{< /tab >}}
{{< /tabs >}}

Reinicia `rportd` y añade el primer administrador. Calcula el hash de una contraseña robusta con `htpasswd -nbB admin '<password>'` e insértalo:

```sql
INSERT INTO users (username, password) VALUES ('admin', '<bcrypt hash>');
INSERT INTO groups VALUES ('admin', 'Administrators');
```

Con el inicio de sesión de dos factores por correo o Pushover, define también `two_fa_send_to` para el usuario.

### Gestionar usuarios {#manage-users}

Con los usuarios en una base de datos, los administradores los gestionan en la interfaz web (**Ajustes → Usuarios** y
**Grupos de usuarios**) o a través de la API:

```shell
# listar
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/users | jq
# añadir
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/users \
  -H 'Content-Type: application/json' \
  --data-raw '{"username": "willy", "password": "<NEW_PASSWORD>", "groups": ["Administrators"]}'
# cambiar una contraseña
curl -s -u admin:$PASSWORD -X PUT https://procy.example.com/api/v1/users/willy \
  -H 'Content-Type: application/json' \
  --data-raw '{"password": "<NEW_PASSWORD>"}'
```

Las contraseñas nuevas necesitan al menos 14 caracteres (`password_min_length`) y deben superar una comprobación frente
a palabras y patrones habituales (`password_zxcvbn_minscore`).

### Gestionar usuarios desde la línea de comandos {#manage-users-from-the-command-line}

`rportd user` añade, cambia y elimina usuarios directamente en el archivo de usuarios o la base de datos configurados,
el que uses. Ejecútalo con el usuario con el que se ejecuta `rportd` (normalmente `rport`), no como root, para que los
permisos de los archivos sigan siendo correctos:

```shell
sudo -u rport rportd user change -u <USERNAME> -p -c /etc/rport/rportd.conf
```

`rportd user help` enumera los comandos (`add`, `change`, `delete`) y sus opciones.

## Autenticación de dos factores {#two-factor-auth}

El inicio de sesión de dos factores confirma cada inicio de sesión con un código, que se **envía** al usuario (correo,
Pushover, tu propio script o URL) o que genera una **aplicación de autenticación** (TOTP). Usa uno u otro, no ambos. El
inicio de sesión de dos factores necesita un archivo de usuarios o una base de datos (no un único usuario en
`rportd.conf`). Una vez activado, la autenticación básica con contraseña deja de funcionar en todos los endpoints salvo
`/login`; los scripts usan [tokens de API](/docs/api-and-cli/api-authentication/).

### Códigos enviados al usuario {#codes-sent-to-the-user}

1. Elige el método de envío en `[api]`:

   ```toml
   [api]
     two_fa_token_delivery = 'smtp'   # o 'pushover', una URL o la ruta de un script
     two_fa_token_ttl_seconds = 600
   ```

2. Configura el envío: [SMTP](/docs/self-hosting/2fa-messaging/#smtp),
   [Pushover](/docs/self-hosting/2fa-messaging/#pushover), o un script o una URL como se describe en [mensajes de
   2FA](/docs/self-hosting/2fa-messaging/).
3. Da a cada usuario un `two_fa_send_to` (una dirección de correo o una clave de usuario de Pushover). Con un script o
   una URL, `two_fa_send_to_type` define cómo se comprueban sus cambios: `'email'`, o `'regex'` con
   `two_fa_send_to_regex`.
4. Reinicia `rportd`.

A partir de ahí, iniciar sesión requiere dos pasos. `/login` envía el código y devuelve un token de inicio de sesión que solo sirve para `/verify-2fa`:

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/login | jq
```

```json
{
  "data": {
    "token": "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9...",
    "two_fa": {"send_to": "admin@example.com", "delivery_method": "email"}
  }
}
```

Envía el código con ese token para obtener un token de sesión completo:

```shell
curl -s https://procy.example.com/api/v1/verify-2fa -X POST \
  -H 'Content-Type: application/json' \
  -H "Authorization: Bearer $LOGIN_TOKEN" \
  --data-raw '{"username": "admin", "token": "05Nfqm"}' | jq
```

Un código funciona una sola vez, y solo con el token de inicio de sesión para el que se envió.

### Aplicación de autenticación (TOTP) {#authenticator-app-totp}

1. Define `totp_enabled = true` en `[api]` (y deja `two_fa_token_delivery` sin definir). Los usuarios necesitan un campo
   `totp_secret` en el archivo de usuarios o la base de datos.
2. Reinicia `rportd`.

En el primer inicio de sesión, `/login` responde con `"delivery_method": "totp_authenticator_app"` y
`"totp_key_status": "pending"`. En la interfaz web, los usuarios configuran la aplicación en **Ajustes → Perfil**, que
muestra un código QR para escanear. A través de la API, crea el secreto con el token de inicio de sesión:

```shell
curl -s -X POST -H "Authorization: Bearer $LOGIN_TOKEN" https://procy.example.com/api/v1/me/totp-secret
```

La respuesta contiene el `secret` y un código `qr` (un PNG en base64). Añádelo a la aplicación de autenticación y
después envía el código actual de la aplicación a `/verify-2fa` como se ha descrito. Un secreto solo se puede crear una
vez; guárdalo en un lugar seguro.

Ajustes en `[api]`:

* `totp_login_session_ttl` (predeterminado `600s`): durante cuánto tiempo después de `/login` se acepta un código.
* `totp_account_name`: el nombre de cuenta que se muestra en la aplicación de autenticación; da a cada servidor el suyo.

Si un usuario pierde el secreto:

* otro administrador puede eliminarlo: `DELETE /api/v1/users/{username}/totp-secret`,
* el usuario puede eliminar el suyo con un token de sesión completo: `DELETE /api/v1/me/totp-secret`,
* o vacía `totp_secret` para el usuario en el archivo de usuarios o la base de datos.

El usuario crea entonces un secreto nuevo en el siguiente inicio de sesión.

## Autenticación delegada {#delegated-authentication}

Puedes dejar que un proxy inverso autentique a los usuarios, por ejemplo con Keycloak, un módulo de autenticación de
Apache o un portal de autenticación de Caddy. Si el proxy envía una cabecera configurada, `rportd` trata la solicitud
como autenticada y toma el nombre de usuario de una cabecera. Solo acepta estas cabeceras de los proxies indicados en
`trusted_proxies`, y se niega a arrancar con `auth_header` pero sin `trusted_proxies`; si no, cualquiera que pudiera
llegar directamente a `rportd` podría iniciar sesión como cualquier otra persona. La autenticación delegada no es
compatible con Postgres; usa allí [OIDC](/docs/self-hosting/oidc/).

```toml
[api]
  ## La solicitud cuenta como autenticada si esta cabecera está presente.
  auth_header = "Authentication-IsAuthenticated"
  ## La cabecera que contiene el nombre de usuario (puede ser la misma cabecera).
  user_header = "Authentication-User"
  ## La autenticación por cabecera solo se acepta de estos proxies. Obligatorio.
  trusted_proxies = ["127.0.0.1/32"]
  ## Crea los usuarios que aún no existen, en este grupo.
  create_missing_users = true
  default_user_group = "Users"
```

Los clientes siguen llamando a `/api/v1/login` para obtener un token de sesión y lo envían con cada solicitud. Para
iniciar sesión en la interfaz web directamente, envía a los usuarios a
`https://<SERVER>/auth/?auto-login=1&remember-me=24h`.

El proxy debe exigir su propia autenticación solo en `/api/v1/login`. Si exige autenticación básica en todas las rutas,
la interfaz web deja de funcionar, porque sus solicitudes en segundo plano llevan en su lugar un token bearer.

Ejemplo con Caddy, que comprueba una contraseña en `/api/v1/login` y pasa un nombre de usuario fijo:

```text
https://procy.example.com {
  reverse_proxy * 127.0.0.1:3000 {
    header_up Authentication-IsAuthenticated 1
    header_up Authentication-User jopapa
  }
  basicauth /api/v1/login {
    jomama <hash from caddy hash-password>
  }
}
```

Aquí inicias sesión como `jomama` con la contraseña del proxy, y Procy te trata como `jopapa`. En la práctica, el proxy
establecería el usuario a partir de la sesión de tu proveedor de identidad.
