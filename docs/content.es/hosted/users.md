---
title: "Usuarios y grupos de usuarios"
weight: 30
slug: users
source_hash: 1c3a08dd2de7f4a60f64e27118c1ef63b8c3f3ba49ad3af50b4199a3b084f286
---
{{< toc >}}

Los usuarios son las personas que inician sesión en Procy. Esta página muestra cómo gestionar los usuarios, sus grupos y sus sesiones en la
interfaz web y a través de la API. Se aplica a Procy alojado y a los servidores autoalojados. En Procy alojado, los usuarios son
los miembros de tu organización: para invitar a personas y saber cómo inician sesión, consulta
[Organizaciones y miembros](/docs/hosted/organizations/).

## En la interfaz web {#in-the-web-interface}

Los administradores gestionan los usuarios en **Ajustes**:

- **Usuarios** muestra a todas las personas que pueden iniciar sesión, con sus grupos. En Procy alojado se añaden personas con **Invitar a un miembro**;
  en un servidor autoalojado con una sola organización, con **Añadir usuario**. El menú de acciones de cada usuario tiene **Editar**,
  **Gestionar sesiones** (ver y cerrar sus inicios de sesión), **Formas de iniciar sesión** (las cuentas de Google o Microsoft vinculadas
  al usuario, que puedes desvincular) y **Quitar de la organización** o **Eliminar**.
- **Grupos de usuarios** muestra los grupos, los permisos que concede cada uno y a cuántos dispositivos llega cada uno. Un usuario obtiene
  todos los permisos de todos los grupos a los que pertenece. Consulta el [modelo de permisos](/docs/hosted/permissions-model/). Abre un grupo
  para ver y cambiar sus **miembros** y los **grupos de dispositivos** en los que está permitido, y para ver los dispositivos que lo incluyen en
  su propia lista. Consulta [Quién puede acceder a un dispositivo](/docs/devices/who-can-reach-a-device/#the-user-groups-side).

Cada usuario gestiona su propia contraseña, su autenticación de doble factor y su método de inicio de sesión en **Ajustes → Perfil**.

Quitar o eliminar un usuario cierra sus sesiones y revoca sus tokens de API de inmediato.

## Contraseñas {#passwords}

Cuando los usuarios tienen contraseña, el servidor la cifra con un hash antes de guardarla. Una contraseña nueva necesita al menos 14 caracteres
y debe superar una comprobación contra palabras y patrones comunes. En un servidor autoalojado, `password_min_length` y
`password_zxcvbn_minscore` en la sección `[api]` cambian estas reglas.

Las cuentas que [solo inician sesión con SSO](/docs/hosted/organizations/#require-single-sign-on) no necesitan contraseña.

## A través de la API {#through-the-api}

Los endpoints `/users` y `/user-groups` gestionan usuarios y grupos. Requieren un administrador. La
[referencia de la API](/docs/api/) enumera todos los campos. Los ejemplos usan un [token de API](/docs/api-and-cli/api-authentication/);
sustituye `https://procy.sh` por la dirección de tu propio servidor si lo autoalojas.

### Listar usuarios {#list-users}

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/users
```

```json
{
  "data": [
    { "username": "admin@example.com", "groups": ["Administrators"] },
    { "username": "ops@example.com", "groups": ["Operators"] }
  ]
}
```

La lista nunca contiene hashes de contraseñas.

### Crear un usuario {#create-a-user}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/users \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "username": "ops@example.com",
    "password": "<NEW_PASSWORD>",
    "groups": ["Operators"]
  }'
```

En Procy alojado, es preferible usar **Invitar a un miembro** en la interfaz web: también tiene en cuenta a las personas que ya tienen una cuenta en
otra organización.

### Modificar un usuario {#change-a-user}

Envía solo los campos que quieras cambiar. `groups` sustituye la lista entera, así que incluye todos los grupos en los que el usuario deba
seguir:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/users/ops@example.com \
  -H 'Content-Type: application/json' \
  --data-raw '{ "groups": ["Operators", "Support"] }'
```

Los cambios de grupo surten efecto de inmediato, también en las sesiones que ya están abiertas. Un cambio de contraseña surte efecto en el
siguiente inicio de sesión del usuario: una sesión ya abierta sigue funcionando hasta que termina. Para cerrarla ya, elimina las
sesiones del usuario (`DELETE /api/v1/users/{user}/sessions`) o usa **Gestionar sesiones** en la interfaz web.

### Eliminar un usuario {#delete-a-user}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/users/ops@example.com
```

En Procy alojado, esto solo quita al usuario de tu organización.

### Definir los permisos de un grupo {#set-a-groups-permissions}

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/Operators \
  -H 'Content-Type: application/json' \
  --data-raw '{ "permissions": { "commands": true, "tunnels": true, "monitoring": true } }'
```

### Definir los miembros de un grupo {#set-a-groups-members}

Envía la lista completa de los miembros del grupo en esta organización. Quien quede fuera sale del grupo:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/support/members \
  -H 'Content-Type: application/json' \
  --data-raw '{ "users": ["alice@example.com", "bob@example.com"] }'
```

Se aplican las mismas reglas que al cambiar los grupos de un usuario: una organización conserva al menos un administrador, y donde
los usuarios no se pueden modificar (un único usuario fijo), el servidor lo rechaza.

### Definir los grupos de dispositivos en los que se permite un grupo {#set-the-device-groups-a-group-is-allowed-on}

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/user-groups/support/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{ "client_groups": ["ci-runners", "web-servers"] }'
```

Esto define exactamente qué [grupos de dispositivos](/docs/devices/client-groups/) permiten el grupo de usuarios: se añade a los indicados
y se quita de los demás. `GET /api/v1/user-groups/support/access` muestra sus miembros, sus grupos de dispositivos, los dispositivos
que lo incluyen y a cuántos dispositivos llega.

### Eliminar un grupo {#delete-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/user-groups/support
```

Esto también quita el grupo de todos los grupos de dispositivos y de la lista propia de cada dispositivo, y registra cada eliminación en el registro
de auditoría. Un grupo creado más tarde con el mismo nombre empieza sin ningún acceso.

## Autoalojado: dónde se guardan los usuarios {#self-hosted-where-users-are-stored}

En un servidor autoalojado, los usuarios están en una base de datos, en un archivo JSON o son un único usuario fijo, como se describe en
[Autenticación de la API](/docs/api-and-cli/api-authentication/). Esto cambia lo que puedes hacer:

- **Base de datos:** todo lo de esta página funciona. Los permisos de grupo necesitan la tabla `group_details`
  (`auth_group_details_table`).
- **Archivo JSON (`auth_file`):** la API de usuarios funciona, pero los cambios hechos fuera de la API solo se leen cuando `rportd`
  se reinicia. Los permisos de grupo no se pueden guardar, así que solo `Administrators` puede usar la mayoría de las funciones.
- **Usuario fijo único (`auth`):** no hay gestión de usuarios.

Crea al menos un usuario en el grupo `Administrators` antes de usar la API de usuarios.
