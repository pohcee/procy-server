---
title: "Monitorización de dispositivos"
weight: 60
slug: monitoring
source_hash: f0c420584a82ad8fbd3af40b15eeafb00ccf8e7eaa17ab7c08b0f4ab8f13ef53
---
{{< toc >}}

El cliente de Procy recoge datos básicos de rendimiento de su dispositivo y los envía al servidor. Úsalos para ver lo ocupado que está un
dispositivo y qué llena sus discos. Se aplica a Procy alojado y a los servidores autoalojados. La monitorización está activada de forma
predeterminada.

El cliente recoge:

- el uso de CPU (porcentaje)
- el uso de memoria (porcentaje)
- el uso de E/S (porcentaje)
- el nivel de ocupación de los discos y puntos de montaje
- opcionalmente, el ancho de banda de hasta dos tarjetas de red

## Dónde verla {#where-to-see-it}

Abre un dispositivo y ve a su pestaña **Monitorización**. Muestra el uso de CPU, memoria y disco de las últimas 2 a 48 horas.
Los usuarios necesitan el [permiso](/docs/hosted/permissions-model/) `monitoring`.

A través de la API, `/api/v1/clients/{client_id}/metrics`, `/graph-metrics` y `/mountpoints` devuelven los datos. Consulta
la [referencia de la API](/docs/api/).

Procy no envía alertas. Para recibir alertas por umbrales, obtén los datos a través de la API y llévalos a tu propio sistema de alertas.

## Ajustes del cliente {#client-settings}

Para definir esto en muchos dispositivos a la vez, usa un [perfil de dispositivos](/docs/devices/device-profiles/) (cliente de
Procy 0.47.0 o posterior): cuenta lo que define un perfil o la pestaña **Ajustes** del dispositivo, y el archivo define el
resto.

La sección `[monitoring]` de `rport.conf` controla lo que recoge el cliente:

```toml
[monitoring]
  ## Ponlo a false para dejar de enviar datos de monitorización.
  enabled = true
  ## Cada cuánto recogerlos, en segundos. Los valores por debajo de 60 se suben a 60.
  #interval = 60
  ## Qué sistemas de archivos y puntos de montaje vigilar.
  #fs_type_include = ['ext3','ext4','xfs','jfs','ntfs','btrfs','hfs','apfs','exfat','smbfs','nfs']
  #fs_path_exclude = ['/mnt/*','h:']
  ## Ancho de banda de dos tarjetas de red: nombre del dispositivo y velocidad máxima en Mbit/s.
  #net_lan = ['eth0', '1000']
  #net_wan = ['', '1000']
```

Desactiva la monitorización en los dispositivos donde no la necesites, para ahorrar ancho de banda. Si la configuración de un cliente no tiene
sección `[monitoring]`, cópiala de
[rport.example.conf](https://github.com/pohcee/procy-server/blob/main/rport.example.conf), que documenta todas las
opciones.

## Ajustes del servidor (autoalojado) {#server-settings-self-hosted}

La sección `[monitoring]` de `rportd.conf` desactiva la monitorización en todo el servidor (`enabled = false`) y define cuánto
tiempo se conservan los datos:

```toml
[monitoring]
  #enabled = true
  ## Usa el sufijo d (días) o h (horas).
  #data_storage_duration = "7d"
```

Los datos más antiguos se eliminan automáticamente. Con SQLite, los datos están en `monitoring.db` en el directorio de datos del servidor; con
[Postgres](/docs/self-hosting/postgres/), en la base de datos. Prevé el espacio: con cientos de dispositivos, los datos pueden
llegar a 10 GB o más. Para tener `monitoring.db` en otro disco, sustitúyelo por un enlace simbólico.
