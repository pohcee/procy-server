---
title: "Perfiles de dispositivos"
weight: 32
slug: device-profiles
source_hash: 1e6755d36260fbec3154137abda4b8d997141074ff3d8d0a3e472878f437a7a1
---
{{< toc >}}

Un perfil de dispositivos define ajustes en muchos dispositivos a la vez. Lo gestionas en Procy y no en el `rport.conf` de
cada dispositivo, eliges para qué [grupos de dispositivos](/docs/devices/client-groups/) es, y Procy lo envía a sus
dispositivos en pocos segundos, sin reiniciar nada. Un dispositivo que se añade más tarde a un grupo recibe los mismos
ajustes. Por ahora, los perfiles definen cómo se [monitorizan](/docs/devices/monitoring/) los dispositivos.

Los dispositivos necesitan el cliente de Procy 0.47.0, y tú el servidor 0.47.0 si lo alojas tú. Los dispositivos con clientes
más antiguos siguen funcionando con su `rport.conf`.

## Crear un perfil {#create-a-profile}

Los administradores encuentran los perfiles en **Ajustes → Perfiles de dispositivos**.

1. Haz clic en **Añadir perfil** y ponle un nombre.
2. Elige los grupos de dispositivos para los que es. También puedes añadir dispositivos sueltos.
3. Marca lo que define el perfil. Lo que no marques lo deciden el siguiente perfil y el `rport.conf` de cada dispositivo.
4. Haz clic en **Crear perfil**. Ábrelo desde la lista para ver cómo está en cada uno de sus
   dispositivos.

Un perfil puede definir:

- **Monitorización**: activada o desactivada.
- **Medir cada**: de 60 a 3600 segundos.
- **Tipos de sistemas de archivos**: solo se miden las unidades y los puntos de montaje con estos sistemas de archivos.
- **Unidades y puntos de montaje excluidos**: por ejemplo, `/mnt/*` o `h:`.
- **Tarjetas de red**: la tarjeta con la ruta predeterminada, se llame como se llame en el dispositivo; una tarjeta LAN y otra
  WAN por su nombre; o ninguna.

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
    }
  }'
```

`PUT /api/v1/device-profiles/{id}` sustituye un perfil, `PUT /api/v1/device-profiles-order` cambia el orden, y
`/api/v1/clients/{client_id}/settings` tiene los ajustes de un dispositivo. Consulta la [referencia de la API](/docs/api/).
Los cambios quedan en el registro de auditoría.
