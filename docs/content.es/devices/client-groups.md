---
title: "Grupos de dispositivos"
weight: 30
slug: client-groups
source_hash: 9a8e4d1e7db9a1b8094e2ae2ace91dacba14b11018dd0bcca61470483d13c0fa
---
{{< toc >}}

Un grupo de dispositivos es un conjunto de dispositivos con nombre. La API y la configuración lo llaman **client group** (`/client-groups`).
Usa los grupos para [dar acceso a grupos de usuarios](/docs/devices/who-can-reach-a-device/) a muchos dispositivos a la vez, para ejecutar comandos
y programaciones en muchos dispositivos y para filtrar la lista de dispositivos. Un grupo puede enumerar dispositivos elegidos o seleccionarlos mediante reglas,
como todos los dispositivos Linux con una etiqueta. Los dispositivos que cumplen las reglas se unen al grupo por sí solos. Esta página se aplica a
Procy alojado y a los servidores autoalojados.

## Gestionar grupos {#manage-groups}

Los administradores ven los grupos en **Ajustes → Grupos de dispositivos**, con cuántos dispositivos tiene cada uno, cuántos de ellos
están en línea, sus reglas expresadas en palabras y sus **Grupos de usuarios permitidos**. Un grupo sin grupos de usuarios permitidos muestra
**Solo administradores**: nadie más accede a sus dispositivos a través de él. En la página **Dispositivos**, el selector de grupo filtra
la lista por grupo.

**Añadir grupo** abre el editor. Da al grupo un ID y una descripción, y luego elige sus dispositivos:

- **Dispositivos elegidos**: elige dispositivos de una lista. El grupo tiene exactamente esos dispositivos, y puedes añadirlos o quitarlos de uno en
  uno, también desde la tarjeta **Acceso** del dispositivo (**Añadir al grupo**).
- **Dispositivos con una etiqueta**: todos los dispositivos con una etiqueta, por ejemplo `ci`.
- **Reglas personalizadas**: una fila por regla, como la familia del SO, el nombre o un rótulo, con «Dispositivos que cumplen **todas** estas reglas».
  Los valores son fichas; `*` es un comodín. Una regla de etiquetas puede exigir **alguna** o **todas** sus etiquetas.

Mientras editas, la **vista previa** enumera los dispositivos que coincidirían, con los valores de las reglas que coincidieron en cada uno. Cuando un
cambio sacaría dispositivos del grupo, la vista previa los enumera. Guardar un grupo que no coincide con ningún dispositivo pide
confirmación.

En **Grupos de usuarios permitidos**, elige entre tus grupos de usuarios existentes. Sus miembros acceden a todos los dispositivos del grupo. También
puedes definirlo desde el grupo de usuarios: consulta [Quién puede acceder a un dispositivo](/docs/devices/who-can-reach-a-device/#the-user-groups-side).

Cambiar las reglas de un grupo en el editor envía las reglas nuevas. Cambiar solo su descripción o sus grupos de usuarios permitidos mantiene
las reglas como están.

## Reglas {#rules}

Los `params` de un grupo deciden qué dispositivos pertenecen a él. Cada parámetro acepta una lista de valores:

- un valor exacto, sin distinguir mayúsculas y minúsculas: `"client_id": ["web-01", "web-02"]` selecciona estos dos dispositivos;
- un valor con comodines `*`, sin distinguir mayúsculas y minúsculas: `"os_family": ["linux*", "*win*"]` selecciona los dispositivos cuya familia de SO empieza
  por `linux` o contiene `win`.

Un dispositivo cumple un parámetro si coincide con cualquiera de sus valores. Con varios parámetros, un dispositivo debe cumplirlos
todos:

```json
"params": {
  "tag": ["QA", "my-tag*"],
  "os_family": ["linux*", "ubuntu*"]
}
```

selecciona los dispositivos que tienen la etiqueta `QA` o una etiqueta que empieza por `my-tag`, **y** cuya familia de SO empieza por `linux`
o `ubuntu`. Para un parámetro con varios valores en el dispositivo, como las etiquetas o las direcciones IP, basta con que coincida
un valor.

Para exigir varias etiquetas a la vez, usa `and`:

```json
"params": {
  "tag": { "and": ["Linux", "Datacenter 3"] }
}
```

`or` funciona igual y es el valor predeterminado para una lista simple.

Una regla de rótulos enumera claves de rótulo y los valores que puede tener cada una:

```json
"params": {
  "label": { "site": ["lab-*"], "role": ["web", "db"] }
}
```

selecciona los dispositivos con un rótulo `site` que empieza por `lab-` **y** un rótulo `role` con valor `web` o `db`. Todas las claves indicadas deben
estar en el dispositivo.

Tres cosas a tener en cuenta:

- Un grupo **sin reglas** (`"params": {}`) no coincide con ningún dispositivo.
- Una regla que se omite no limita el grupo, así que **quitar una regla lo amplía**. Una regla con una lista vacía
  (`"client_id": []`) no coincide con ningún dispositivo.
- Las etiquetas y los rótulos los [guarda Procy](/docs/devices/attributes/) y no se pueden cambiar desde el dispositivo. El nombre, el nombre de host,
  el SO, las direcciones y la versión proceden del dispositivo cada vez que se conecta.

Los parámetros son `client_id`, `name`, `hostname`, `os`, `os_arch`, `os_family`, `os_kernel`, `ipv4`, `ipv6`,
`tag`, `label`, `version` (versión del cliente), `address`, `client_auth_id` (la
[credencial de dispositivo](/docs/devices/who-can-reach-a-device/#device-credentials-are-not-access) con la que se conecta el dispositivo)
y `connection_state`.

El campo `client_ids` de un grupo enumera los dispositivos que pertenecen a él. Es de solo lectura.

## Gestionar grupos a través de la API {#manage-groups-through-the-api}

Los endpoints `/client-groups` crean, modifican, enumeran y eliminan grupos de dispositivos. Modificar un grupo requiere un administrador.
Sustituye `https://procy.sh` por la dirección de tu propio servidor si lo autoalojas, y consulta
[Autenticación de la API](/docs/api-and-cli/api-authentication/) para los tokens.

### Crear un grupo {#create-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### Modificar un grupo {#change-a-group}

Un cambio sustituye la descripción y los grupos de usuarios permitidos. Omite `params` para mantener las reglas del grupo como
están, o envía `"params": {}` para quitarlas. Este cambio define las tres cosas:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/client-groups/qa-linux \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "tag": ["QA", "my-tag*"],
      "os_family": ["linux*", "ubuntu*"]
    },
    "allowed_user_groups": ["QA"]
  }'
```

### Mostrar un grupo {#show-a-group}

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/client-groups/qa-linux
```

```json
{
  "data": {
    "id": "qa-linux",
    "description": "Linux devices of the QA team",
    "params": {
      "os_family": ["linux*", "ubuntu*"],
      "tag": ["QA", "my-tag*"]
    },
    "allowed_user_groups": ["QA"],
    "client_ids": ["qa-ubuntu-16", "qa-ubuntu-20"]
  }
}
```

La respuesta enumera todos los parámetros; los que no están definidos son `null` (omitidos arriba). `GET /api/v1/client-groups` enumera
todos los grupos.

### Vista previa de las reglas de un grupo {#preview-a-groups-rules}

`POST /api/v1/client-groups/preview` devuelve los dispositivos con los que coincidirían las reglas, sin guardar nada. Añade
`group_id` cuando editas un grupo para ver también los dispositivos que saldrían de él:

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/preview \
  -H 'Content-Type: application/json' \
  --data-raw '{"params": {"tag": ["ci"]}, "group_id": "ci-runners"}'
```

```json
{
  "data": {
    "total": 2,
    "connected": 1,
    "clients": [
      { "id": "runner-01", "name": "runner-01", "hostname": "runner-01", "connection_state": "connected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci", "linux"],
                    "matched": true, "matched_values": ["ci"] }] },
      { "id": "runner-02", "name": "runner-02", "hostname": "runner-02", "connection_state": "disconnected",
        "rules": [{ "rule": "tag", "operator": "or", "patterns": ["ci"], "values": ["ci"],
                    "matched": true, "matched_values": ["ci"] }] }
    ],
    "truncated": false,
    "leaving": [{ "id": "web-01", "name": "web-01" }]
  }
}
```

`clients` enumera como máximo 200 dispositivos, ordenados por nombre; `total` los cuenta todos. Las reglas que se rechazarían al guardar dan un 400
con el mismo mensaje.

### Añadir o quitar un dispositivo {#add-or-remove-one-device}

En un grupo de dispositivos elegidos (su única regla es `client_id`, o no tiene reglas), añade o quita un dispositivo sin
enviar el grupo entero:

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/client-groups/ci-runners/clients \
  -H 'Content-Type: application/json' \
  --data-raw '{"client_id": "web-01"}'

curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/ci-runners/clients/web-01
```

Un grupo que selecciona dispositivos mediante otras reglas responde con 409 (`group_has_rules`). Quitar el último dispositivo deja
`"client_id": []`, que no coincide con ningún dispositivo.

### Eliminar un grupo {#delete-a-group}

```shell
curl -s -u admin@example.com:$TOKEN -X DELETE https://procy.sh/api/v1/client-groups/qa-linux
```

Los propios dispositivos no se ven afectados.
