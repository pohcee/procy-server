---
title: "Quién puede acceder a un dispositivo: control de acceso"
weight: 35
slug: who-can-reach-a-device
source_hash: d72ad86ea289a764d77af324877d63ca61167c353b90b41512d8e22cb24f8d28
---
{{< toc >}}

Esta página explica quién puede acceder a un dispositivo, cómo dar acceso a un grupo de usuarios a uno o a muchos dispositivos, y cómo ver por qué
alguien puede acceder a un dispositivo. Se aplica a Procy alojado y a los servidores autoalojados.

## La respuesta corta {#the-short-answer}

Una persona puede acceder a un dispositivo si se cumple una de estas condiciones:

1. Es **administrador** (miembro del grupo de usuarios `Administrators`). Los administradores acceden a todos los dispositivos.
2. Uno de sus grupos de usuarios está en la **lista propia del dispositivo**.
3. Uno de sus grupos de usuarios está permitido en un **grupo de dispositivos** al que pertenece el dispositivo.

Eso decide a qué dispositivos accede. Lo que puede hacer en ellos depende de los
[permisos de función](/docs/hosted/permissions-model/#function-permissions) de sus grupos de usuarios: un grupo de usuarios con solo
`tunnels` puede abrir túneles y escritorios remotos, pero no ejecutar comandos. En los dispositivos que requieren
[solicitudes de acceso](/docs/remote-access/access-requests/), quienes no son administradores también necesitan una aprobación cada
vez.

A un dispositivo sin nadie en su propia lista y que no está en ningún grupo de dispositivos que permita algún grupo de usuarios solo pueden acceder los
administradores.

## Dar acceso a un grupo de usuarios a un dispositivo {#give-a-user-group-access-to-one-device}

1. Abre el dispositivo. En su pestaña **Resumen**, busca la tarjeta **Acceso**.
2. Elige **Dar acceso** y elige uno o más grupos de usuarios.
3. Guarda.

Los miembros de esos grupos pueden acceder al dispositivo de inmediato. Para retirar el acceso, quita el grupo de usuarios de la lista. Solo
los administradores cambian la lista.

Usa esto para un solo dispositivo o unos pocos. Para muchos dispositivos, usa un grupo de dispositivos.

## Dar acceso a un grupo de usuarios a muchos dispositivos {#give-a-user-group-access-to-many-devices}

Un [grupo de dispositivos](/docs/devices/client-groups/) (llamado client group en la API) es un conjunto de dispositivos con nombre. Un grupo de usuarios
permitido en un grupo de dispositivos accede a todos los dispositivos del grupo, también a los que se unan más adelante.

1. Abre **Ajustes → Grupos de dispositivos** y elige **Añadir grupo**.
2. Elige qué dispositivos pertenecen a él:
   - **Dispositivos elegidos**: elige dispositivos de la lista.
   - **Dispositivos con una etiqueta**: todos los dispositivos con esa etiqueta, por ejemplo `ci`.
   - **Reglas personalizadas**: reglas sobre el nombre, el SO, los rótulos y más (consulta [Cómo coinciden las reglas](#how-rules-match)).
3. Revisa la **vista previa**. Enumera los dispositivos que coinciden en este momento y qué regla coincidió en cada uno.
4. En **Grupos de usuarios permitidos**, elige los grupos de usuarios que pueden acceder a estos dispositivos, por ejemplo `support`.
5. Guarda.

También puedes hacerlo desde el lado del grupo de usuarios: abre **Ajustes → Grupos de usuarios**, abre un grupo y elige los grupos de
dispositivos en los que está permitido.

Para añadir un dispositivo a un grupo de dispositivos elegidos, abre el dispositivo y elige **Añadir al grupo** en su tarjeta **Acceso**.
Esto solo funciona con grupos de dispositivos elegidos. Un grupo que selecciona dispositivos mediante reglas incluye los dispositivos que cumplen sus
reglas: para meter un dispositivo en un grupo así, cambia las etiquetas o los rótulos del dispositivo, o cambia las reglas del grupo.

## El lado del grupo de usuarios {#the-user-groups-side}

Abre **Ajustes → Grupos de usuarios** y abre un grupo para verlo todo sobre él en un solo lugar:

- sus **miembros**, que los administradores pueden cambiar aquí;
- sus **permisos**, que dicen qué pueden hacer los miembros en los dispositivos a los que acceden;
- los **grupos de dispositivos** en los que está permitido, que los administradores pueden cambiar aquí;
- los **dispositivos que lo incluyen** en su propia lista;
- el **número de dispositivos** al que llega, por cualquiera de las dos vías.

Al eliminar un grupo de usuarios, primero se te indica dónde se usa. Eliminarlo también lo quita de todos los grupos de dispositivos y de la
lista propia de cada dispositivo, de modo que un grupo creado más tarde con el mismo nombre no hereda su acceso.

## Cómo coinciden las reglas {#how-rules-match}

Las reglas de un grupo de dispositivos deciden qué dispositivos están en él.

- Un dispositivo debe cumplir **todas** las reglas (AND). Dentro de una regla, basta con **un** valor (OR). Por ejemplo, la etiqueta `ci` y la familia
  de SO `linux*` seleccionan los dispositivos Linux con la etiqueta `ci`.
- `*` es un comodín: `web-*` coincide con `web-01` y `web-02`.
- La comparación no distingue mayúsculas y minúsculas: `Linux` coincide con `linux`.
- Una regla de etiquetas coincide con los dispositivos que tienen **alguna** de sus etiquetas o, si eliges **todas**, solo con los que las tienen todas.
- Una regla de rótulos nombra una clave de rótulo y los valores que puede tener, por ejemplo `site` = `lab-*`. El dispositivo debe tener el rótulo,
  y su valor debe coincidir con uno de los valores.
- Un grupo **sin reglas no coincide con ningún dispositivo**.
- **Quitar una regla amplía el grupo**: la regla deja de limitarlo, así que pueden coincidir más dispositivos. Revisa la vista previa antes
  de guardar.

Las reglas pueden comparar el ID de cliente, el nombre, el nombre de host, el SO, la familia del SO, la arquitectura, el
kernel, las direcciones IP, las etiquetas, los rótulos, la versión
del cliente, la credencial de dispositivo con la que se conecta y si está en línea. Un grupo que compara si el dispositivo está
en línea da y retira acceso a medida que los dispositivos se conectan y desconectan.

## Lo que informa el dispositivo y lo que definen los administradores {#what-the-device-reports-and-what-administrators-set}

Algunos valores proceden del dispositivo cada vez que se conecta: su **nombre, nombre de host, SO, direcciones y versión del cliente**.
Alguien con un shell en el dispositivo puede cambiarlos.

Otros los guarda Procy y no se pueden cambiar desde el dispositivo:

- el **ID de cliente** y la **credencial de dispositivo** con la que se conecta;
- sus **etiquetas y rótulos**. El [archivo de atributos](/docs/devices/attributes/) de un dispositivo nuevo los define en su primera conexión.
  Después los cambias en el sitio web o a través de la API, en línea o sin conexión. Editar el archivo en el dispositivo ya no
  los cambia.

En los grupos de dispositivos que dan acceso, y sobre todo en los que [requieren aprobación](/docs/remote-access/access-requests/),
compara IDs de cliente, credenciales, etiquetas o rótulos, no lo que informa el dispositivo.

## Ver el porqué {#see-why}

**En el dispositivo.** La tarjeta **Acceso** enumera quién puede acceder al dispositivo y cómo:

- los **Administradores**, siempre;
- cada grupo de usuarios, con todas las vías por las que accede al dispositivo: «en la lista propia de este dispositivo»
  o «a través del grupo de dispositivos `ci-runners`»;
- si se necesita una aprobación, de quién y durante cuánto tiempo;
- los grupos de dispositivos en los que está el dispositivo y, para cada uno, qué reglas coincidieron, por ejemplo «etiqueta `ci`»;
- los grupos de dispositivos en los que las solicitudes de acceso retienen al dispositivo aunque ya no coincida con ellos.

Quienes no son administradores ven cómo acceden ellos mismos al dispositivo.

**En un grupo de dispositivos.** La vista previa del editor enumera los dispositivos que coinciden, con los valores de
las reglas que coincidieron. Cuando un cambio
sacaría dispositivos del grupo, los enumera antes de guardar.

**A través de la API.** `GET /api/v1/clients/{client_id}/access` devuelve lo mismo que la tarjeta Acceso:

```shell
curl -s -u admin@example.com:$TOKEN https://procy.sh/api/v1/clients/web-01/access
```

```json
{
  "data": {
    "client_id": "web-01",
    "admins_only": false,
    "own_list": ["support"],
    "groups": [
      {
        "id": "ci-runners",
        "member": true,
        "held": false,
        "list_group": false,
        "rules": [
          { "rule": "tag", "operator": "or", "patterns": ["ci*"], "values": ["ci", "linux"],
            "matched": true, "matched_values": ["ci"] }
        ],
        "allowed_user_groups": ["dev"],
        "approval": null
      }
    ],
    "user_groups": [
      { "name": "dev", "via": [{ "kind": "client_group", "id": "ci-runners" }], "approval": null },
      { "name": "support", "via": [{ "kind": "device" }], "approval": null }
    ]
  }
}
```

`via` indica cómo accede un grupo de usuarios al dispositivo: `device` es la lista propia del dispositivo y `client_group`, un grupo de dispositivos.
Los administradores reciben todos los grupos de dispositivos, también aquellos en los que no está el dispositivo, con
las reglas que no coincidieron. Los demás usuarios reciben
solo lo que afecta a sus propios grupos de usuarios, y `you` indica cómo acceden ellos al dispositivo.

## Las credenciales de dispositivo no son acceso {#device-credentials-are-not-access}

**Ajustes → Credenciales de dispositivo** (client authentication IDs en la API) enumera las credenciales que usan los dispositivos para conectarse a
Procy. Permiten que un dispositivo se conecte. No deciden quién puede acceder al dispositivo: eso lo deciden la lista propia del dispositivo y sus grupos
de dispositivos. Consulta [Instalar y ejecutar un cliente de Procy](/docs/devices/install-and-run-a-client/).

## Referencia de la API {#api-reference}

Sustituye `https://procy.sh` por la dirección de tu propio servidor si lo autoalojas. Consulta
[Autenticación de la API](/docs/api-and-cli/api-authentication/) para los tokens. Todos estos requieren un administrador, excepto
`GET /clients/{client_id}/access`.

| Endpoint | Qué hace |
| --- | --- |
| `POST /api/v1/clients/{client_id}/acl` | define la lista propia del dispositivo: `{"allowed_user_groups": ["support"]}` |
| `GET /api/v1/clients/{client_id}/access` | quién puede acceder al dispositivo y por qué |
| `GET`, `POST`, `PUT`, `DELETE /api/v1/client-groups` | grupos de dispositivos, consulta [Grupos de dispositivos](/docs/devices/client-groups/) |
| `POST /api/v1/client-groups/preview` | los dispositivos con los que coinciden unas reglas dadas, antes de guardar |
| `POST /api/v1/client-groups/{id}/clients` | añade un dispositivo a un grupo de dispositivos elegidos |
| `DELETE /api/v1/client-groups/{id}/clients/{client_id}` | quita un dispositivo de un grupo de dispositivos elegidos |
| `GET /api/v1/user-groups/{name}/access` | los miembros, grupos de dispositivos y dispositivos de un grupo de usuarios |
| `PUT /api/v1/user-groups/{name}/members` | define los miembros de un grupo de usuarios |
| `PUT /api/v1/user-groups/{name}/client-groups` | define los grupos de dispositivos en los que se permite un grupo de usuarios |

`GET /api/v1/status` informa `capabilities.device_access` como `true` en los servidores que tienen estos endpoints.
