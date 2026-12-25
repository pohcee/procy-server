---
title: "Tokens de API y autenticación"
weight: 10
slug: api-authentication
source_hash: ffdff20db7812a546278c2d3f8ec3d505822c9557a163eaae58dd81c5587b085
---
{{< toc >}}

Los scripts y las integraciones llaman a la API de Procy con un **token de API** personal. Esta página muestra cómo crear uno, cómo
llamar a la API con él y las demás formas de autenticarse. Se aplica a Procy alojado y a los servidores autoalojados.
Para saber dónde guarda sus usuarios un servidor autoalojado, el inicio de sesión de doble factor y la autenticación delegada, consulta
[autenticación de usuarios](/docs/self-hosting/user-authentication/).

## Crear un token de API {#create-an-api-token}

1. En la interfaz web, abre **Ajustes → Tokens de API** y haz clic en **Añadir token de API**.
2. Escribe un **Nombre**, como «script de copias de seguridad».
3. Elige un **Alcance**:

   | Alcance | Permite |
   | --- | --- |
   | **Lectura** | Solo peticiones `GET`, sin WebSockets. |
   | **Lectura + escritura** | Todo lo que puedes hacer tú. |
   | **Accesos de cliente (admin)** | Solo los endpoints de credenciales de cliente (`/clients-auth`). Solo administradores. |

4. Opcionalmente, define **Caduca el**. Sin esa fecha, el token es válido hasta que lo elimines.
5. Copia el token de **Token creado**. Solo se muestra una vez.

El token tiene un aspecto como `Ab3dE6gH_8f14e45f-ceea-467f-a0a6-1e6f2c7b3d9a`. La parte anterior al guion bajo es su
**prefijo**, que la lista de tokens muestra para que puedas distinguirlos. **Editar** cambia el nombre y la caducidad de un token;
**Eliminar** lo revoca de inmediato.

Un token actúa como tú, con tus permisos, en la organización en la que lo creaste. Si perteneces a varias
organizaciones, crea un token en cada una que quieras automatizar. Si te quitan de una organización, se revocan tus tokens
en ella.

Los tokens de API siguen funcionando cuando inicias sesión con Google, Microsoft u otro proveedor de identidad, cuando tu organización exige
ese inicio de sesión y cuando usas el inicio de sesión de doble factor: no son contraseñas.

## Llamar a la API {#call-the-api}

Envía tu nombre de usuario y el token con autenticación HTTP básica. En Procy alojado, tu nombre de usuario es la dirección de correo
con la que inicias sesión, y la API está en `https://procy.sh/api/v1`:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:Ab3dE6gH_8f14e45f-ceea-467f-a0a6-1e6f2c7b3d9a'

curl -s -u "$CREDS" "$PROCY/me" | jq
curl -s -u "$CREDS" "$PROCY/clients" | jq '.data[] | {id, name, connection_state}'
```

En un servidor autoalojado, usa su dirección, por ejemplo `https://procy.example.com/api/v1`.

La API responde en JSON; [jq](https://jqlang.github.io/jq/) lo hace legible. Los resultados están en `data`; los errores llegan
como una lista en `errors`, cada uno con `code`, `title` y `detail`. Un token incorrecto o caducado da `401`. Una petición
que el alcance del token no permite se rechaza con «the scope of the provided token is not authorized for this
operation». Tras varios intentos fallidos, el servidor responde `429` durante un tiempo, así que un script debe detenerse en el primer
`401` en lugar de reintentar.

Consulta la [referencia de la API](/docs/api-and-cli/api-reference/) para ver los endpoints, y
[procy-cli](/docs/api-and-cli/cli/) para comandos ya preparados que se basan en ellos.

{{< hint type=important >}}
Trata un token como una contraseña: mantenlo fuera de los scripts que están bajo control de versiones (léelo de una variable de entorno o de un
almacén de secretos), dale el alcance más pequeño que funcione y pon una caducidad a los tokens que entregues a otros sistemas.
{{< /hint >}}

## Gestionar tokens a través de la API {#manage-tokens-through-the-api}

| Método y ruta | Qué hace |
| --- | --- |
| `GET /me/tokens` | Enumera tus tokens (prefijo, nombre, alcance, creación, caducidad; nunca el secreto). |
| `POST /me/tokens` | Crea un token: `{"name": "...", "scope": "read", "expires_at": "2027-01-01T00:00:00Z"}`. La respuesta contiene el token, una sola vez. |
| `PUT /me/tokens/{prefix}` | Cambia `name` y `expires_at`. |
| `DELETE /me/tokens/{prefix}` | Revoca el token. |

## Cuentas de servicio {#service-accounts}

Un script o un trabajo de CI no debería usar el token de una persona: deja de funcionar cuando esa persona se va, y en una organización
que exige SSO el trabajo no tiene una cuenta de Google o Microsoft con la que iniciar sesión. Usa en su lugar una **cuenta de servicio**
(servidores con `[storage] backend = "postgres"`, como Procy alojado):

* Es un miembro cuyo método de inicio de sesión es **servicio**. Nunca inicia sesión: ni contraseña, ni SSO, ni sesiones. Su
  nombre de inicio de sesión puede ser cualquier nombre, como `ci-rollout`; no tiene por qué ser una dirección de correo.
* Sus grupos deciden lo que puede hacer, como para cualquier otro. Dale el conjunto más pequeño que funcione.
* Un administrador crea y revoca sus tokens de API; el trabajo envía uno con autenticación básica como
  `<login>:<token>`. Los cambios de tokens quedan en el registro de auditoría de la organización.

En la página **Usuarios**, elige **Añadir cuenta de servicio** y luego **Tokens de API** en su fila. A través de la API:

```shell
# crea la cuenta de servicio (con la sesión o el token de un administrador)
curl -s -u "$ADMIN:$ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"username": "ci-rollout", "sign_in": "service", "groups": ["ci-rollout"]}' \
  https://procy.example.com/api/v1/users
# dale un token (la respuesta lo contiene, una sola vez)
curl -s -u "$ADMIN:$ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"name": "ci 2026-12", "scope": "read+write", "expires_at": "2027-12-01T00:00:00Z"}' \
  https://procy.example.com/api/v1/users/ci-rollout/tokens | jq -r .data.token
```

| Método y ruta (administradores) | Qué hace |
| --- | --- |
| `GET /users/{login}/tokens` | Enumera los tokens de la cuenta de servicio. |
| `POST /users/{login}/tokens` | Crea uno (igual que `POST /me/tokens`). |
| `PUT /users/{login}/tokens/{prefix}` | Cambia su `name` y su `expires_at`. |
| `DELETE /users/{login}/tokens/{prefix}` | Lo revoca. |

Estas rutas responden `409` para quien no sea una cuenta de servicio: las personas gestionan sus propios tokens.

Un miembro existente se convierte en cuenta de servicio con `PUT /users/{login}` `{"sign_in": "service"}` (o con **Editar** en la
página Usuarios): sus sesiones terminan de inmediato, su contraseña deja de funcionar y los tokens que ya tiene siguen funcionando. Un nombre de inicio de sesión
que también pertenece a otras organizaciones no puede convertirse en una, y nadie puede convertirse a sí mismo en una.

**Rotar un token:** crea el token nuevo, cambia el trabajo para que lo use y después revoca el antiguo. Una petición con un token revocado
cuenta como inicio de sesión fallido, y tras varios el servidor responde `429` para todo el nombre de inicio de sesión durante un tiempo, lo que
bloquearía también el token nuevo.

## Tokens de sesión {#session-tokens}

La interfaz web usa tokens de sesión de corta duración (JWT). También puedes obtener uno para un script iniciando sesión en
`/login` con tu **contraseña** y enviando el token como token bearer:

```shell
TOKEN=$(curl -s -u admin:$PASSWORD "https://procy.example.com/api/v1/login?token-lifetime=3600" | jq -r .data.token)
curl -s -H "Authorization: Bearer $TOKEN" https://procy.example.com/api/v1/clients | jq
```

`token-lifetime` va en segundos: 10 minutos de forma predeterminada y como máximo 90 días. `DELETE /logout` cierra la sesión.

Esto requiere una contraseña, así que es sobre todo para servidores autoalojados. En Procy alojado inicias sesión con Google o Microsoft y
no tienes contraseña; usa un token de API.

Con el inicio de sesión de doble factor activado, `/login` devuelve un token que solo sirve para `/verify-2fa`. Envía allí el código con
ese token para obtener un token de sesión completo; consulta
[autenticación de doble factor](/docs/self-hosting/user-authentication/#two-factor-auth).

### Tokens de sesión para una CLI, sin contraseña {#session-tokens-for-a-cli-without-a-password}

Una herramienta de línea de comandos puede obtener un token de sesión igual que inicia sesión un televisor (una autorización de dispositivo, como en el RFC 8628), con
Google, Microsoft o una contraseña, y con el inicio de sesión de doble factor hecho en el navegador:

1. `POST /cli-login` (sin autenticación, opcionalmente `{"client_name": "laptop"}`) devuelve un `device_code`, un
   `user_code` corto como `ABCD-EFGH`, una `verification_uri` (la página `/cli-login` de la interfaz web), `expires_in`
   (600 segundos) e `interval` (5 segundos).
2. Abres la página, con la sesión iniciada en la organización que va a usar la herramienta, compruebas el código y lo apruebas. La página
   avisa cuando el inicio de sesión se inició desde una red distinta de la tuya (`same_ip`): aprueba solo los códigos que te muestre tu propia
   herramienta.
3. La herramienta consulta `POST /cli-login/token` con `{"device_code": "..."}` cada `interval` segundos. Hasta que apruebas,
   recibe un error 400 con el código `authorization_pending` (o `slow_down`, `expired_token`, `access_denied`);
   después, una sola vez, `{"token", "username", "organization", "expires_at"}`. Añade `"token_lifetime"` en segundos para elegir
   la duración de la sesión: 30 días de forma predeterminada y como máximo 90 días.

La sesión es para el nombre de inicio de sesión que la aprobó, en la organización de la sesión que aprueba, e iniciada de la misma
forma (el mismo proveedor o una contraseña), así que se aplica la política de inicio de sesión de la organización. Puede cambiar de organización con
`POST /me/organization`, aparece junto a tus otras sesiones y `DELETE /logout` la cierra. La dirección de la página procede
de `[oidc] ui_url`; si no, de `[signup] public_url`; si no, de `[api] base_url`; y si no, de la dirección a la que llamó la herramienta.

## Autenticación básica con contraseña {#basic-authentication-with-a-password}

Un servidor autoalojado también acepta tu nombre de usuario y contraseña en cada petición, igual que un token:

```shell
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/clients | jq
```

Esto deja de funcionar cuando el inicio de sesión de doble factor está activado, cuando tu organización exige iniciar sesión mediante un proveedor
de identidad y para los nombres de inicio de sesión que pertenecen a más de una organización. Usa un token de API en esos casos (y preferiblemente
siempre), para que el script no contenga tu contraseña.

**Autoalojado:** los tokens de sesión se firman con `[api] jwt_secret`. Si no lo defines, se crea un secreto aleatorio
en el primer arranque y se guarda como `rportd-jwt-secret.txt` en el directorio de datos. Los servidores que deben aceptar los tokens
de los demás necesitan el mismo secreto (al menos 16 caracteres, por ejemplo `openssl rand -hex 32`).
