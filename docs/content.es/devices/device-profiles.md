---
title: "Perfiles de dispositivos"
weight: 32
slug: device-profiles
source_hash: c9f6dad47a2d974da928d6453ba339a8f55ab51b98a6414771249232ccb0120a
---
{{< toc >}}

Un perfil de dispositivos define ajustes en muchos dispositivos a la vez. Lo gestionas en Procy y no en el `rport.conf` de
cada dispositivo, eliges para qué [grupos de dispositivos](/docs/devices/client-groups/) es, y Procy lo envía a sus
dispositivos en pocos segundos, sin reiniciar nada. Un dispositivo que se añade más tarde a un grupo recibe lo mismo. Los
perfiles definen cómo se [monitorizan](/docs/devices/monitoring/) los dispositivos y qué [túneles entre
dispositivos](/docs/remote-access/tunnels-between-devices/), copias, [unidades en la
nube](/docs/remote-access/cloud-storage/) y [copias de seguridad](/docs/devices/backups/) tienen.

Los dispositivos necesitan el cliente de Procy 0.47.0, y tú el servidor 0.47.0 si lo alojas tú. Los dispositivos con clientes
más antiguos siguen funcionando con su `rport.conf`. Los túneles en perfiles necesitan el servidor 0.48.0, y ningún cliente
más reciente. Las copias y unidades en la nube en perfiles necesitan el servidor 0.49.0 y el cliente 0.44.0.
Las copias de seguridad en perfiles necesitan el servidor 0.50.0 y el cliente 0.50.0.

## Crear un perfil {#create-a-profile}

Los administradores encuentran los perfiles en **Ajustes → Perfiles de dispositivos**.

1. Haz clic en **Añadir perfil** y ponle un nombre.
2. Elige los grupos de dispositivos para los que es. También puedes añadir dispositivos sueltos.
3. Marca lo que define el perfil. Lo que no marques lo deciden el siguiente perfil y el `rport.conf` de cada dispositivo.
4. Añade [túneles](#tunnels), [copias y unidades en la nube](#cloud-storage), y [copias de seguridad](#backups), si los
   dispositivos los necesitan.
5. Haz clic en **Crear perfil**. Ábrelo desde la lista para ver cómo está en cada uno de sus
   dispositivos.

Un perfil puede definir:

- **Monitorización**: activada o desactivada.
- **Medir cada**: de 60 a 3600 segundos.
- **Tipos de sistemas de archivos**: solo se miden las unidades y los puntos de montaje con estos sistemas de archivos.
- **Unidades y puntos de montaje excluidos**: por ejemplo, `/mnt/*` o `h:`.
- **Tarjetas de red**: la tarjeta con la ruta predeterminada, se llame como se llame en el dispositivo; una tarjeta LAN y otra
  WAN por su nombre; o ninguna.

## Túneles {#tunnels}

Un perfil puede dar a cada uno de sus dispositivos un [túnel entre dispositivos](/docs/remote-access/tunnels-between-devices/)
propio, en lugar de que crees uno por dispositivo. Haz clic en **Añadir túnel** en el perfil y elige la dirección:

- **Desde cada dispositivo**: las máquinas de la red de cada dispositivo se conectan a él y llegan a un servicio situado en
  otro lugar. Por ejemplo, cada sucursal llega al sistema de pedidos de la sede central.
- **Hacia cada dispositivo**: las máquinas de un lugar se conectan a un dispositivo de ese lugar y llegan a un servicio en
  cada dispositivo o detrás de él. Por ejemplo, la sede central llega a la impresora de cada sucursal.

El otro extremo es el mismo para todos los dispositivos: un dispositivo, o hasta 8 para la
[conmutación por error](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices). Un dispositivo
del perfil que es a su vez el otro extremo no recibe el túnel.

**Dirección** es donde escucha el dispositivo de entrada. Desde cada dispositivo, puedes elegir **La dirección de red del
dispositivo**: cada dispositivo escucha entonces en su propia dirección, en la tarjeta de red con la ruta predeterminada, y el
túnel la sigue cuando esa dirección cambia. Para eso los dispositivos necesitan el cliente de Procy 0.47.0; para las demás
opciones basta con 0.46.0. Donde los dispositivos obtienen su dirección por DHCP, resérvala, porque las máquinas que se
conectan necesitan conocerla.

**Primer puerto** y **Último puerto**: hacia cada dispositivo, todos los túneles empiezan en el mismo dispositivo de entrada,
así que cada uno necesita un puerto propio. Procy da a cada dispositivo un puerto libre del rango, y el dispositivo lo
conserva. La página del perfil muestra cuál.

**Orígenes permitidos** empieza con las redes privadas (`10.0.0.0/8`, `172.16.0.0/12` y `192.168.0.0/16`), porque las redes
de cada sitio son distintas. Introduce otras más reducidas si puedes.

**Camino de los datos**: a través del servidor de Procy, directamente entre los dos dispositivos si es posible, o solo
directamente. Se aplica al túnel de cada dispositivo. Para ir directamente, ambos necesitan el cliente de Procy 0.52.0; consulta
[conexiones directas](/docs/devices/direct-connections/).

Son túneles normales: aparecen en la página **Túneles** con su estado y su actividad, y se llaman como el túnel del perfil y
el dispositivo, por ejemplo "Orders (branch-12)". Solo los cambias en el perfil. Los túneles de varios perfiles se suman, y los
túneles que creaste tú siguen como están. Como todo dispositivo con un túnel entre dispositivos, estos dispositivos se quedan
en la lista de dispositivos mientras están sin conexión, por mucho tiempo que sea, hasta que los eliminas. También conservan
sus túneles, aunque el grupo del perfil sea uno solo de dispositivos conectados.

{{< hint type=important >}}
Cuando un dispositivo sale del perfil, o eliminas el túnel o el perfil, Procy elimina el túnel del dispositivo y sus
conexiones terminan.
{{< /hint >}}

La página del perfil muestra el túnel de cada dispositivo, o por qué no tiene ninguno:

- **Configurándose**: se crea o se cambia en pocos segundos.
- **Esperando a que el dispositivo comunique su dirección**: su cliente es demasiado antiguo, o no se ha conectado desde que
  lo actualizaste.
- **Otro túnel usa esta dirección y este puerto**: cambia uno de los dos.
- **No queda ningún puerto libre en el rango**: amplía el rango.
- **El dispositivo de entrada tiene el máximo de túneles que permite este servidor**: 50, salvo que el servidor defina otro
  valor ([`max_per_client`](/docs/remote-access/tunnels-between-devices/#limits)). Usa otro dispositivo de entrada para
  algunos de los dispositivos.
- **El dispositivo del otro extremo ya no existe**: elige otro en el perfil.

## Almacenamiento en la nube {#cloud-storage}

Un perfil puede dar a cada uno de sus dispositivos [copias](/docs/remote-access/cloud-storage/#copies) y [unidades en la
nube](/docs/remote-access/cloud-storage/#cloud-drives), en una ubicación de almacenamiento o en el [almacenamiento
compartido](/docs/remote-access/shared-storage/). Por ejemplo, cada sucursal copia `D:\Exports` al mismo bucket, cada una a su
propia carpeta. Haz clic en **Añadir copia** o **Añadir unidad en la nube** en el perfil. Los ajustes son los de la copia o la
unidad de un solo dispositivo, salvo estos:

- **Carpeta en la ubicación**: `{device}` representa la carpeta propia de cada dispositivo. Tiene que ser una de las carpetas
  cuando los dispositivos escriben allí, para que no se sobrescriban los archivos unos a otros: `{device}/Exports/` pasa a ser
  `branch-12/Exports/` en el dispositivo "branch-12". Sin ella, todos los dispositivos usan la misma carpeta, algo que solo
  pueden hacer una copia de descarga y una unidad de solo lectura.
- **Carpeta en cada dispositivo**: una carpeta de Windows como `D:\Exports`, o una como `/srv/exports` para los demás
  dispositivos. Para un grupo con ambos, añade una copia para cada tipo. Las unidades compartidas guardadas no se pueden usar,
  porque pertenecen a un solo dispositivo.
- **Primera letra de unidad libre**: cada dispositivo Windows recibe la primera letra desde Z: hacia abajo que no use otra de
  sus unidades en la nube. Procy no puede ver qué otras letras están ocupadas allí. Elige una letra si tiene que ser la misma en
  todos los dispositivos.

La carpeta de un dispositivo recibe el nombre del dispositivo cuando se crea su copia o unidad, o el nombre con un número si
otra copia o unidad ya usa esa carpeta. Sigue siendo la misma aunque cambies después el nombre del dispositivo.

Una carpeta en la que un dispositivo ha escrito sigue siendo de ese dispositivo, también si lo quitas del perfil o lo eliminas.
Otro dispositivo con el mismo nombre recibe una carpeta con un número, así que sus archivos nunca se mezclan con los del
primero.

Son copias y unidades en la nube normales: cada una está en la pestaña **Archivos → Almacenamiento en la nube** de su dispositivo, donde
también puedes ejecutar o pausar una copia. Solo las cambias y eliminas en el perfil. Las de varios perfiles se suman, y las que
creaste tú siguen como están.

{{< hint type=important >}}
Cuando un dispositivo sale del perfil, o eliminas la copia, la unidad o el perfil, la copia se detiene, y la unidad se quita
después de subir los archivos que esperan. Todos los demás archivos permanecen, en el dispositivo y en el bucket.
{{< /hint >}}

La página del perfil muestra cómo está la copia o la unidad de cada dispositivo, o por qué no tiene ninguna:

- **Otra copia o unidad en la nube usa esta carpeta de la ubicación de almacenamiento**: consulta [una carpeta, un
  escritor](/docs/remote-access/cloud-storage/#one-folder-one-writer). Elige otra carpeta en el perfil.
- **Otra unidad en la nube del dispositivo tiene esta letra de unidad o carpeta**: cambia una de las dos.
- **Esta carpeta es para otro sistema operativo**, o **no es un dispositivo Windows**: no hay nada que hacer si el grupo tiene
  ambos tipos de dispositivos.
- **La ubicación de almacenamiento ya no existe, o el almacenamiento compartido está desactivado**: elige otra en el perfil.
- **El cliente Procy de este dispositivo no admite el almacenamiento en la nube**: actualízalo, o quita `enabled = false` en
  [`[storage]`](/docs/devices/cloud-storage/) de su `rport.conf`.

## Copias de seguridad {#backups}

Un perfil puede dar a cada uno de sus dispositivos una [copia de seguridad](/docs/devices/backups/). Por ejemplo, cada
sucursal copia la copia de seguridad más reciente de `D:\Backups` al mismo bucket, cada una en su propia carpeta. Haz clic
en **Añadir copia de seguridad** en el perfil. Los ajustes son los de la copia de seguridad de un solo dispositivo, salvo
estos:

- **Carpeta en la ubicación**: `{device}` representa la carpeta propia de cada dispositivo y debe ser una de las carpetas,
  como `{device}/Nightly/`.
- **Carpeta en cada dispositivo**: una carpeta de Windows como `D:\Backups`, o una como `/srv/backups` para los demás
  dispositivos.

El perfil no indica cuándo se ejecutan las copias de seguridad. Cuando guardes el perfil, añade una programación de tipo
**Copia de seguridad** en la página **Programaciones**: elige la copia de seguridad del perfil en **Qué ejecutar**. Se
ejecuta en todos los dispositivos del perfil.

Cada dispositivo cuyo cliente de Procy sea 0.50.0 o posterior recibe una copia de seguridad. Son copias de seguridad
normales: cada una está en la página **Copias de seguridad** y en la pestaña **Archivos → Almacenamiento en la nube** de su
dispositivo, donde también puedes ejecutarla y pausarla. Solo las cambias y eliminas en el perfil.

{{< hint type=important >}}
Cuando un dispositivo sale del perfil, o eliminas la copia de seguridad o el perfil, Procy elimina el ajuste de copia de
seguridad del dispositivo. Las copias ya copiadas se quedan en el bucket.
{{< /hint >}}

## Qué ajuste cuenta {#which-setting-counts}

Un dispositivo puede tener varios perfiles. Para cada ajuste cuenta el primero de estos que lo define:

1. los ajustes propios del dispositivo
2. los perfiles, en el orden de la lista; súbelos y bájalos con las flechas
3. el `rport.conf` del dispositivo

Así, un perfil para todos los dispositivos puede definir el intervalo, y otro por encima puede definir uno más corto para
algunos de ellos.

Cuando eliminas un perfil, o un dispositivo sale de su grupo, vuelve a contar el siguiente en este orden.

## Ajustes de un solo dispositivo {#settings-of-one-device}

La pestaña **Ajustes** de un dispositivo muestra cada ajuste, su valor y de dónde viene. Los administradores lo cambian solo
para este dispositivo con **Cambiar para este dispositivo**. En **Tarjetas de red → Estas tarjetas** ven las
tarjetas que ha indicado el dispositivo.

El dispositivo puede estar en uno de estos estados:

- **Aplicado**: el dispositivo funciona con los ajustes.
- **Enviándose**: los ajustes van de camino.
- **Esperando al dispositivo**: el dispositivo está sin conexión y los recibirá cuando se conecte.
- **Problema**: el dispositivo no puede usar uno de ellos, por ejemplo porque no tiene una tarjeta de red con ese
  nombre, o no ha aceptado los ajustes. Para el que no puede usar se aplica su `rport.conf`; los demás se usan.
- **Necesita actualización**: su cliente es anterior a 0.47.0.
- **Rechazado por el dispositivo**: su `rport.conf` rechaza los ajustes del servidor.

## Rechazar los ajustes del servidor {#refuse-settings-from-the-server}

Para que solo decida el archivo de un dispositivo, añade esto a su `rport.conf` y reinicia el cliente:

```toml
[client]
  settings_from_server = false
```

## A través de la API {#through-the-api}

```shell
curl -s -u admin@example.com:$TOKEN -X POST https://procy.sh/api/v1/device-profiles \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Branch offices",
    "client_group_ids": ["branches"],
    "settings": {
      "monitoring": {
        "interval_s": 300,
        "fs_path_exclude": ["/mnt/*"],
        "network": {"mode": "auto"}
      }
    },
    "tunnels": [{
      "name": "Orders",
      "direction": "from_device",
      "client_ids": ["head-office"],
      "listen_host": "lan",
      "port": 8080,
      "sources": ["192.168.0.0/16"],
      "target": "127.0.0.1:80",
      "path": "direct_first"
    }]
  }'
```

`PUT /api/v1/device-profiles/{id}` sustituye un perfil (vuelve a enviar el `id` de cada túnel, copia, unidad en la
nube y copia de seguridad, o los dispositivos reciben otros nuevos), `PUT /api/v1/device-profiles-order` cambia el orden, y
`/api/v1/clients/{client_id}/settings` tiene los ajustes de un dispositivo. Consulta la [referencia de la API](/docs/api/).
Los cambios quedan en el registro de auditoría.
