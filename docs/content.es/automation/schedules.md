---
title: "Programaciones: ejecutar tareas periódicas"
weight: 30
slug: schedules
source_hash: 64fabf3bf4ae79bd54c0a328a3d9c01300f688b5cd5ad606981e41762b824635
---
{{< toc >}}

Una programación ejecuta un comando, un script o un [elemento de la biblioteca](/docs/automation/scripts/#library-entries) en un conjunto de
dispositivos a horas fijas, escritas como una expresión cron. También puede ejecutar una [copia de
seguridad](/docs/devices/backups/). Úsala para trabajo periódico, como actualizaciones del sistema operativo,
actualizaciones del cliente o limpiezas. Esta página se aplica a Procy alojado y a los servidores autoalojados.

Una ejecución programada funciona como una ejecución desde la página Ejecutar: los dispositivos necesitan tener
activados los comandos remotos (y, para los scripts, los scripts
remotos); consulta [ejecutar comandos](/docs/automation/command-execution/#before-you-start). Tu grupo de usuarios necesita
el permiso **scheduler** (consulta [permisos](/docs/hosted/permissions-model/)).

## Crear una programación {#create-a-schedule}

Abre **Comandos → Programaciones** en el menú y haz clic en **Nueva programación**.

1. **Nombre de la programación**, por ejemplo «Limpieza nocturna».
2. **Expresión cron**: cuándo ejecutarla; consulta [expresiones cron](#cron-expressions).
3. **Destinos**: **Dispositivos**, **Grupos** o **Etiquetas**, como en la página Ejecutar. Los grupos y las etiquetas se resuelven en cada
   ejecución, así que se incluyen los dispositivos que se añadan más tarde a un grupo.
4. **Qué ejecutar**:
   * **Código**: escribe un comando o un script (o usa **Insertar desde la biblioteca** para partir de un elemento) y define
     **Intérprete**, **Directorio de trabajo**, **Tiempo límite (segundos, 0 = valor del servidor)** y sudo. Con **Ejecutar como** en
     Auto, un único comando con ruta completa (como `/usr/bin/uptime`) se ejecuta como comando, y todo lo demás como script.
   * **Elemento de la biblioteca**: elige un elemento. El formulario muestra su **Versión activa** y los sistemas
     operativos para los que está **Implementado para**.
     Cada ejecución usa la versión activa del elemento en ese momento, y cada dispositivo ejecuta la implementación para su SO;
     el elemento define el intérprete, el directorio de trabajo, el tiempo límite y sudo.
   * **Copia de seguridad**: elige una copia de seguridad, o la copia de seguridad de un perfil de dispositivos para
     todos los dispositivos del perfil. La copia de seguridad indica qué se copia y desde qué dispositivo, así que no hay
     destinos. Solo los administradores crean o cambian estas programaciones.
5. Opciones:
   * **Un dispositivo a la vez**: ejecuta los dispositivos uno tras otro en lugar de todos a la vez.
   * **Detener si hay un error**: con un dispositivo a la vez, se detiene en el primer dispositivo que falla.
6. Guarda.

Para programar código para un solo dispositivo, escríbelo en la pestaña **Comandos → Ejecutar** del dispositivo y haz clic en **Programación**. La pestaña
**Comandos → Programaciones** de un dispositivo enumera las programaciones que lo tienen como destino.

{{< hint type=tip >}}
Para mantener una flota al día, programa los elementos integrados **OS updates** y **Client update**. Cada uno es un solo elemento
con una implementación para Linux y otra para Windows, así que una sola programación cubre ambos. Para desplegar por fases, crea una programación
por grupo (por ejemplo, primero un grupo de prueba y el resto un día después).
{{< /hint >}}

## Expresiones cron {#cron-expressions}

La expresión tiene cinco campos: minuto, hora, día del mes, mes y día de la semana.

| Expresión | Se ejecuta |
| --- | --- |
| `*/15 * * * *` | cada 15 minutos |
| `0 3 * * *` | todos los días a las 03:00 |
| `30 2 * * 0` | los domingos a las 02:30 |
| `0 6 1 * *` | el día 1 de cada mes a las 06:00 |
| `@daily`, `@hourly`, `@weekly`, `@monthly` | al principio de cada día, hora, semana o mes |
| `@every 6h` | cada 6 horas |

Las horas están en la zona horaria del servidor, salvo que la expresión indique otra (consulta [zonas
horarias](#time-zones)). Procy alojado funciona en UTC.

### Zonas horarias {#time-zones}

Cada programación puede ejecutarse en su propia zona horaria. Pon `CRON_TZ=` y el nombre de la zona delante de la
expresión:

| Expresión | Se ejecuta |
| --- | --- |
| `CRON_TZ=America/Chicago 30 4 * * 2,4,6` | los martes, jueves y sábados a las 04:30, hora de Chicago |
| `CRON_TZ=Europe/Berlin 0 3 * * *` | todos los días a las 03:00, hora de Berlín |

Usa un nombre de la [base de datos de zonas horarias](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones),
como `America/Chicago`. Las horas siguen el horario de verano de esa zona. `TZ=` también funciona. Una zona desconocida
se rechaza al guardar. En un clúster, cada ejecución empieza una sola vez.

Una programación no inicia una ejecución nueva mientras la anterior sigue en curso; esa ejecución se omite. Para un elemento
de la biblioteca, «sigue en curso» se determina según el mayor tiempo límite de entre las implementaciones del elemento.

## Ver los resultados {#watch-the-results}

La página Programaciones muestra la última ejecución de cada programación: **Correcto**, **Error parcial**, **Error**, **En ejecución**,
**Omitido** o **No hay dispositivos**, con cuántos dispositivos tuvieron éxito. Haz clic en el icono del historial para
ver el **Historial de ejecuciones**: todas las ejecuciones,
de la más reciente a la más antigua; abre una para ver el resultado y la salida de cada dispositivo. Las ejecuciones
programadas también aparecen en el historial de ejecuciones de la
página Ejecutar, marcadas como programadas, con un enlace a la programación.

Si un elemento de la biblioteca que ejecuta una programación no tiene implementación para ninguno de sus destinos, la ejecución se registra como fallida; nunca
se omite sin avisar. No se puede eliminar un elemento mientras una programación lo ejecuta.

## Programaciones a través de la API {#schedules-through-the-api}

Los ejemplos usan un [token de API](/docs/api-and-cli/api-authentication/) y Procy alojado:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Ejecuta un elemento de la biblioteca todos los domingos a las 02:30 en dos grupos:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/schedules" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Weekly OS updates",
    "schedule": "30 2 * * 0",
    "type": "library",
    "library_entry_id": "4943d682-7874-4f7a-999c-b4ff5493fc3f",
    "group_ids": ["linux-servers", "windows-servers"],
    "execute_concurrently": true,
    "abort_on_error": false
  }' | jq
```

Campos:

`name`, `schedule` (obligatorios)
: El nombre y la expresión cron.

`type` (obligatorio)
: `command`, `script`, `library` o `backup`.

`command`, `script`, `library_entry_id`
: Qué ejecutar, según el tipo. `script` va codificado en base64.

`backup_id`, `profile_backup_id`
: Para `backup`: una copia de seguridad, o la copia de seguridad de un perfil de dispositivos en todos los dispositivos
  del perfil. Exactamente uno de los dos. Una programación de copia de seguridad no tiene destinos. Cada ejecución es un
  multitrabajo con un trabajo por dispositivo.

`client_ids`, `group_ids`, `tags`
: Los destinos, como en los [comandos para varios dispositivos](/docs/automation/command-execution/#several-devices).

`interpreter`, `cwd`, `is_sudo`, `timeout_sec`
: Solo para `command` y `script`; un elemento de la biblioteca trae los suyos.

`execute_concurrently`, `abort_on_error`
: Como en los comandos para varios dispositivos.

`overlaps`
: `true` permite que empiece una ejecución nueva mientras la anterior sigue en curso. Valor predeterminado `false`.

`GET /schedules` enumera las programaciones (con `filter[...]` y `sort`); `GET`, `PUT` y `DELETE /schedules/{id}` leen,
sustituyen y quitan una. Las ejecuciones de una programación son multitrabajos: `GET /commands?filter[schedule_id]=<id>&sort=-started_at`.

## Trasladar programaciones a otro servidor {#moving-schedules-to-another-server}

**Solo autoalojado.** Cuando trasladas un servidor independiente a Postgres con `rportd import`, las programaciones se trasladan con él. Cada
inquilino tiene sus propias copias de los elementos integrados con sus propios IDs, así que la importación hace que las programaciones que ejecutan un
elemento integrado (como **OS updates**) apunten a la copia del inquilino; tus propios elementos conservan sus IDs. Consulta
[trasladar un servidor independiente a Postgres](/docs/self-hosting/postgres/#move-a-standalone-server-to-postgres).
