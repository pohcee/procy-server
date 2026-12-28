---
title: "Modelo de permisos"
weight: 40
slug: "permissions-model"
source_hash: 66d0b21225c17db40d2f198245c31d6cb0cbe020b5def7f8cc0248a9b7606a3f
---
{{< toc >}}

Esta página explica quién puede hacer qué en Procy. Se aplica a Procy alojado y a los servidores autoalojados. Un usuario necesita dos
cosas para trabajar en un dispositivo: un **permiso** para la función (por ejemplo, túneles) de uno de sus grupos de usuarios, y
**acceso al dispositivo**, concedido por dispositivo o a través de un grupo de dispositivos. Los administradores no necesitan ninguna de las dos. Consulta
[Quién puede acceder a un dispositivo](/docs/devices/who-can-reach-a-device/) para ver el panorama completo.

![El modelo de permisos: los administradores pueden hacerlo todo; los demás usuarios necesitan un permiso de función de
uno de sus grupos de usuarios y acceso al cliente, por cliente o por grupo de
clientes](/docs/images/procy-permissions.svg)

## Administradores {#administrators}

Los miembros del grupo de usuarios **Administradores** pueden hacerlo todo, en todos los dispositivos. Solo los administradores gestionan usuarios,
grupos de usuarios, credenciales de dispositivo, grupos de dispositivos, facturación, uso y los ajustes de la organización.

## Permisos de función {#function-permissions}

Un usuario que no es administrador no puede hacer nada hasta que uno de sus grupos de usuarios le concede permisos. Se definen en
**Ajustes → Grupos de usuarios** o con la API `/user-groups` (consulta [Usuarios y grupos de usuarios](/docs/hosted/users/)).

| Permiso | Permite al usuario |
| --- | --- |
| `commands` | ejecutar comandos y scripts en los dispositivos y usar la biblioteca de scripts |
| `tunnels` | abrir y cerrar túneles, y abrir un [terminal](/docs/remote-access/terminal/) iniciando sesión con sus propias claves SSH o con las credenciales guardadas del dispositivo sin verlas, incluido su [panel de archivos](/docs/remote-access/terminal/#files), o un [escritorio remoto](/docs/remote-access/remote-desktop/), o [conectar una unidad](/docs/remote-access/drives/), con las credenciales guardadas |
| `scheduler` | crear y modificar programaciones, salvo las de copias de seguridad, que son para administradores |
| `uploads` | enviar archivos a los dispositivos |
| `vault` | leer y usar el almacén seguro, y ver y gestionar las credenciales guardadas de los dispositivos |
| `monitoring` | ver los datos de monitorización |
| `auditlog` | leer el registro de auditoría |
| `recordings` | listar y reproducir los [terminales y escritorios remotos grabados](/docs/remote-access/session-recording/) de los dispositivos a los que el miembro tiene acceso (eliminarlos y activar la grabación queda reservado a los administradores) |

[Tus propias claves SSH](/docs/remote-access/terminal/#your-own-ssh-keys) no necesitan ningún permiso, y ningún permiso da acceso
a las de otra persona, ni siquiera a los administradores.

Un usuario obtiene todos los permisos de todos los grupos a los que pertenece. Los permisos solo se suman: un segundo grupo no puede quitar
lo que concede el primero.

## Almacenamiento en la nube {#cloud-storage}

El [almacenamiento en la nube](/docs/remote-access/cloud-storage/) y las [copias de seguridad](/docs/devices/backups/)
no tienen un permiso propio:

| Qué | Quién |
| --- | --- |
| Ver las copias y unidades en la nube de un dispositivo, y su estado | todos los que pueden acceder al dispositivo |
| Añadir, cambiar, ejecutar, pausar, continuar y eliminar copias y unidades en la nube | administradores |
| Ver las ubicaciones de almacenamiento | administradores |
| Añadir, cambiar, comprobar y eliminar ubicaciones de almacenamiento | administradores con el permiso `vault`, porque la clave se guarda en el almacén seguro |
| Ver las copias de seguridad de un dispositivo, sus ejecuciones y las copias copiadas | todos los que pueden acceder al dispositivo |
| Añadir, cambiar, ejecutar, pausar, aceptar y eliminar copias de seguridad | administradores |
| Crear y cambiar programaciones de tipo **Copia de seguridad** | administradores |

Cada cambio queda en el registro de auditoría.

### Almacenamiento compartido {#shared-storage}

El [almacenamiento compartido](/docs/remote-access/shared-storage/) también usa grupos de usuarios, con sus propias reglas de carpeta:

| Qué | Quién |
| --- | --- |
| Ver su nombre y tu propio acceso; ver tus propias unidades abiertas | todos |
| Abrirlo como unidad (`procy mount shared`) | administradores (leer y escribir todo), y miembros de un grupo de usuarios al que una regla da una carpeta |
| Activarlo o desactivarlo, elegir dónde se guarda, cambiar reglas, restaurar archivos, ver y desconectar las unidades abiertas de todos | administradores |
| Solicitar a los operadores de Procy el almacenamiento de Procy | administradores |
| Copias y unidades en la nube de dispositivos hacia él | administradores, como en cualquier ubicación de almacenamiento |

## Acceso a dispositivos {#device-access}

Los permisos de función dicen qué puede hacer un usuario, no en qué dispositivos. Un usuario también necesita acceso al dispositivo. Hay
dos formas de concederlo, y se suman.

### Por dispositivo {#per-device}

Abre el dispositivo y elige **Dar acceso** en su tarjeta **Acceso** (pestaña Resumen). Los miembros de los grupos de usuarios de la
lista del dispositivo pueden acceder a él. A través de la API, envía la lista completa a `POST /api/v1/clients/{client_id}/acl`:

```json
{ "allowed_user_groups": ["Operators", "Support"] }
```

### Por grupo de dispositivos {#per-client-group}

Un [grupo de dispositivos](/docs/devices/client-groups/) (un client group en la API) es un conjunto con nombre de dispositivos, elegidos uno
a uno o mediante reglas como etiquetas o el sistema operativo. Da acceso al grupo de dispositivos a ciertos grupos de usuarios, y sus miembros podrán
acceder a todos los dispositivos del grupo,
incluidos los que se unan más adelante. Suele ser la forma más sencilla de gestionar el acceso a muchos dispositivos.

Define los grupos de usuarios permitidos al crear o editar un grupo de dispositivos en **Ajustes → Grupos de dispositivos**, desde el grupo
de usuarios en **Ajustes → Grupos de usuarios**, o en el campo `allowed_user_groups` de la API `/client-groups`.

Una lista vacía significa **solo administradores**, tanto en un dispositivo como en un grupo de dispositivos. A un dispositivo sin nadie en su propia lista
y que no está en ningún grupo de dispositivos que permita algún grupo de usuarios solo pueden acceder los administradores. La tarjeta **Acceso** del dispositivo
muestra quién puede acceder a él y por qué.

## Ejemplo {#example}

Quieres que tu equipo de soporte abra sesiones de escritorio remoto en las estaciones de trabajo de los clientes, pero que no ejecute comandos.

1. Crea un grupo de usuarios `Support` solo con el permiso `tunnels`.
2. Crea un grupo de dispositivos `workstations` para los dispositivos con la etiqueta `workstation` y permite `Support` en él.
3. Añade a las personas de soporte a `Support`.

Ahora pueden abrir túneles a las estaciones de trabajo, y nada más.

## Autoalojado: dónde se guardan los permisos {#self-hosted-where-permissions-are-stored}

En un servidor autoalojado, los permisos de grupo se guardan en la tabla `group_details` de la
[base de datos de usuarios](/docs/self-hosting/user-authentication/#database) (`auth_group_details_table`).

{{< hint type=important title="Denegado de forma predeterminada" >}}
Sin una tabla `group_details`, por ejemplo con un `auth_file` JSON o un único usuario fijo, los permisos no se pueden
evaluar. En ese caso, solo los miembros de `Administrators` pueden usar estas funciones, y los demás usuarios reciben «403 Forbidden».
`rportd` registra un aviso sobre esto al arrancar.
{{< /hint >}}
