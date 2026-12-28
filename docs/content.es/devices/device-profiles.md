---
title: "Perfiles de dispositivos"
weight: 32
slug: device-profiles
source_hash: 4aaf80e8fde85fc1c35e66096e4c592e4da6fea1cbd5636c226cb4499317949f
---
{{< toc >}}

Un perfil de dispositivos define ajustes en muchos dispositivos a la vez. Lo gestionas en Procy y no en el `rport.conf` de
cada dispositivo, eliges para qué [grupos de dispositivos](/docs/devices/client-groups/) es, y Procy lo envía a sus
dispositivos en pocos segundos, sin reiniciar nada. Un dispositivo que se añade más tarde a un grupo recibe lo mismo. Los
perfiles definen cómo se [monitorizan](/docs/devices/monitoring/) los dispositivos y qué [túneles entre
dispositivos](/docs/remote-access/tunnels-between-devices/) tienen.

Los dispositivos necesitan el cliente de Procy 0.47.0, y tú el servidor 0.47.0 si lo alojas tú. Los dispositivos con clientes
más antiguos siguen funcionando con su `rport.conf`. Los túneles en perfiles necesitan el servidor 0.48.0, y ningún cliente
más reciente.

## Crear un perfil {#create-a-profile}

Los administradores encuentran los perfiles en **Ajustes → Perfiles de dispositivos**.

1. Haz clic en **Añadir perfil** y ponle un nombre.
2. Elige los grupos de dispositivos para los que es. También puedes añadir dispositivos sueltos.
3. Marca lo que define el perfil. Lo que no marques lo deciden el siguiente perfil y el `rport.conf` de cada dispositivo.
4. Añade [túneles](#tunnels) si los dispositivos los necesitan.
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
      "target": "127.0.0.1:80"
    }]
  }'
```

`PUT /api/v1/device-profiles/{id}` sustituye un perfil (vuelve a enviar el `id` de cada túnel, o los dispositivos reciben túneles
nuevos), `PUT /api/v1/device-profiles-order` cambia el orden, y
`/api/v1/clients/{client_id}/settings` tiene los ajustes de un dispositivo. Consulta la [referencia de la API](/docs/api/).
Los cambios quedan en el registro de auditoría.
