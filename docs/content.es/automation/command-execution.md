---
title: "Ejecutar comandos remotos en dispositivos"
weight: 10
slug: command-execution
source_hash: f8b29aa28f00e184db3b731c9da5e8ccb46f0ded55913811305bb2f859661699
---
{{< toc >}}

Ejecuta un comando o un script en uno o muchos dispositivos y ve la salida de cada dispositivo a medida que llega. Esto funciona en Procy
alojado y en servidores autoalojados. El comando y su salida viajan por la conexión que el dispositivo ya mantiene;
no hace falta ningún túnel.

![Ejecutar comandos: envías un comando para un grupo de clientes; el servidor crea un trabajo por cliente; cada cliente
comprueba el comando con sus propias reglas, lo ejecuta y devuelve el resultado](/docs/images/procy-commands.svg)

Cada ejecución es un **multitrabajo**: el servidor crea un **trabajo** por dispositivo, cada dispositivo comprueba el comando con sus
propias reglas, lo ejecuta y devuelve el código de salida, la salida estándar y la salida de error estándar.

## Antes de empezar {#before-you-start}

* El dispositivo debe permitir comandos remotos. Cuando instales un cliente desde la interfaz web, marca **Activar scripts y
  comandos remotos** (opción del instalador `-x`). Sin ella, el dispositivo rechaza los comandos con «remote commands
  execution is disabled». Para ejecutar cosas como root en Linux, marca también **Dar permisos de sudo a scripts y comandos remotos**
  (`-s`). Consulta [proteger tu entorno](#securing-your-environment) para cambiarlo más adelante.
* Tu grupo de usuarios necesita el permiso **commands** (consulta [permisos](/docs/hosted/permissions-model/)).

## Ejecutar desde la interfaz web {#run-from-the-web-interface}

Abre **Comandos → Ejecutar** en el menú para ejecutar en varios dispositivos, o la página de un dispositivo, pestaña **Comandos → Ejecutar**, para ese dispositivo.

1. **Destinos** (solo en la página Ejecutar): elige **Dispositivos**, **Grupos** o **Etiquetas** y añade destinos. Con etiquetas, elige
   si un dispositivo debe tener **Todas las etiquetas** o **Cualquier etiqueta**. El número junto a Destinos muestra cuántos dispositivos coinciden.
2. Elige **Código** para escribir algo, o **Elemento de la biblioteca** para ejecutar un [elemento de la biblioteca](/docs/automation/scripts/) guardado.
3. Escribe el comando o el script. **Ejecutar como** decide cómo se envía:
   * **Auto** (predeterminado): una sola línea se ejecuta como comando; varias líneas, o una primera línea que empieza por `#!`, se ejecutan como
     script.
   * **Comando**: se envía como una sola línea de comandos. El dispositivo la comprueba con su lista de comandos permitidos.
   * **Script**: se escribe en un archivo temporal en el dispositivo y se ejecuta con el intérprete. Los scripts no están sujetos a
     la lista de comandos permitidos.
4. **Opciones**:
   * **Intérprete**: **Predeterminado** (`/bin/sh`, o la línea `#!` del script; `cmd.exe` en Windows), **Bash**,
     **PowerShell (Windows)**, **cmd.exe (Windows)** o **Tacoscript**. También puedes escribir la ruta de un intérprete o un
     [alias de intérprete](/docs/automation/scripts/#customizing-an-interpreter).
   * **Directorio de trabajo**: dónde se ejecuta, como `/var/www`.
   * **Tiempo límite (segundos)**: cuánto tiempo vigila el dispositivo el comando (300 de forma predeterminada en la interfaz web). Pasado el
     tiempo límite, el resultado se informa como `unknown`, pero el comando sigue ejecutándose en el dispositivo.
   * **Ejecutar con sudo (solo Unix)**: lo ejecuta mediante `sudo -n`. El dispositivo necesita una regla de sudo que lo permita.
   * **Detener si hay un error**: se detiene en el primer dispositivo que falla, cuando los dispositivos se ejecutan uno tras otro.
5. Haz clic en **Ejecutar en _N_ dispositivos** (o en **Ejecutar** en la página de un dispositivo).

Los resultados aparecen por dispositivo a medida que llegan, con el estado, el código de salida y la salida. **Volver a ejecutar los fallidos** ejecuta lo mismo
otra vez en los dispositivos que fallaron, y **Descargar la salida** guarda toda la salida en un archivo. Si algunos dispositivos rechazaron
la ejecución como comando por su lista de permitidos, la página ofrece **Ejecutar como script en ellos**.

**Guardar en la biblioteca** conserva el código como [elemento de la biblioteca](/docs/automation/scripts/) (ponle antes un nombre). En la
pestaña Ejecutar de un dispositivo, **Programación** convierte el código en una [programación](/docs/automation/schedules/) para ese dispositivo.

Las ejecuciones anteriores aparecen en **Ejecuciones recientes** en la página Ejecutar; abre una para ver el resultado de cada dispositivo.

## Ejecutar a través de la API {#run-through-the-api}

Los ejemplos usan un [token de API](/docs/api-and-cli/api-authentication/) y Procy alojado:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

### Un dispositivo {#one-device}

```shell
CLIENT_ID=my-client
curl -s -u "$CREDS" -X POST "$PROCY/clients/$CLIENT_ID/commands" \
  -H 'Content-Type: application/json' \
  --data-raw '{"command": "/usr/bin/uptime", "timeout_sec": 30}' | jq
```

La respuesta contiene el ID del trabajo (`jid`). Obtén el resultado con él:

```shell
JOB_ID=f72b69fd-f418-40c3-ab62-4ce2c2022c58
curl -s -u "$CREDS" "$PROCY/clients/$CLIENT_ID/commands/$JOB_ID" | jq
```

```json
{
  "data": {
    "jid": "f72b69fd-f418-40c3-ab62-4ce2c2022c58",
    "status": "successful",
    "client_id": "my-client",
    "command": "/usr/bin/uptime",
    "interpreter": "/bin/sh",
    "started_at": "2026-11-25T15:30:12.934238782Z",
    "finished_at": "2026-11-25T15:30:12.937267522Z",
    "created_by": "you@example.com",
    "timeout_sec": 30,
    "result": {
      "stdout": " 15:30:12 up 12 days,  3:04,  0 users,  load average: 0.01, 0.03, 0.00\n",
      "stderr": ""
    }
  }
}
```

`GET /clients/{client_id}/commands` enumera los trabajos anteriores del dispositivo.

### Varios dispositivos {#several-devices}

`POST /commands` recibe los destinos y las opciones en el cuerpo:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/commands" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "command": "/usr/bin/uptime",
    "client_ids": ["client-1", "client-2"],
    "group_ids": ["web-servers"],
    "timeout_sec": 30,
    "execute_concurrently": true
  }' | jq
```

La respuesta contiene el ID del multitrabajo. `GET /commands/{job_id}` devuelve el multitrabajo con el trabajo de cada dispositivo en
`jobs`; `GET /commands/{job_id}/jobs` enumera solo los trabajos. `GET /commands` enumera los multitrabajos anteriores.

Campos del cuerpo:

`command` (obligatorio)
: La línea de comandos.

`client_ids`, `group_ids`
: Dispositivos y [grupos de clientes](/docs/devices/client-groups/) en los que ejecutar. Puedes combinarlos.

`tags`
: En lugar de IDs, ejecuta en los dispositivos por etiqueta: `{"tags": ["linux", "berlin"], "operator": "AND"}` (`AND` u `OR`).
  No lo combines con `client_ids` ni con `group_ids`.

`interpreter`, `cwd`, `is_sudo`
: Como en la interfaz web.

`timeout_sec`
: Cuánto tiempo vigila cada dispositivo el comando. Por defecto, el `run_remote_cmd_timeout_sec` del servidor (60 segundos).

`execute_concurrently`
: `true` ejecuta en todos los dispositivos a la vez. El valor predeterminado `false` los ejecuta uno tras otro.

`abort_on_error`
: En ejecuciones secuenciales, se detiene en el primer dispositivo que falla (predeterminado `true`). No tiene efecto con
  `execute_concurrently: true`.

Para ejecutar un script en lugar de un comando, usa los endpoints de scripts descritos en
[scripts y la biblioteca](/docs/automation/scripts/#run-a-script-through-the-api). Para seguir la salida en directo, usa el
endpoint WebSocket `/api/v1/ws/commands`; consulta la [referencia de la API](/docs/api/).

## Proteger tu entorno {#securing-your-environment}

Un comando se ejecuta con el usuario con el que se ejecuta el cliente de Procy. En Linux es el usuario sin privilegios `rport` (nunca ejecutes el
cliente como root); en Windows, el cliente se ejecuta como una cuenta de servicio con derechos de administración.

Lo que acepta un dispositivo se define en su propio `rport.conf`, de modo que una cuenta del servidor comprometida o descuidada no puede anularlo.
La sección `[remote-commands]`:

```toml
[remote-commands]
  ## Activa o desactiva los comandos remotos (y los scripts).
  enabled = true

  ## Se permiten los comandos que coinciden con una de estas expresiones regulares. Usa rutas completas.
  allow = ['^/usr/bin/.*', '^/usr/local/bin/.*', '^C:\\Windows\\System32\\.*']

  ## Se rechazan los comandos que coinciden con una de estas.
  ## Por defecto se rechazan tuberías, redirecciones y cadenas de comandos.
  deny = ['(\||<|>|;|,|\n|&)']

  ## Qué lista se aplica primero.
  order = ['allow', 'deny']

  ## La salida máxima que se lee, para stdout y stderr por separado, en bytes (por defecto 4 MB).
  send_back_limit = 4194304
```

El resultado guardado de un comando es como máximo de unos 240 KB, sea cual sea `send_back_limit`: la salida más larga se corta, y el
resultado lo indica. Para obtener más, escribe la salida en un archivo y descarga el archivo.

`order` funciona así:

* `['allow', 'deny']` (predeterminado): un comando debe coincidir con una entrada de `allow` y no debe coincidir con ninguna de `deny`.
* `['deny', 'allow']`: un comando que coincide con una entrada de `deny` se rechaza, salvo que también coincida con una de `allow`;
  lo que no coincide con ninguna se permite. Por ejemplo, `deny = ['.*']` con `allow = ['zip$']` solo permite los comandos
  que terminan en `zip`.

La opción del instalador **Activar scripts y comandos remotos** define `allow = ['.*']` y `deny = []`, lo que lo permite
todo. Restríngelo si un dispositivo solo debe ejecutar comandos conocidos, por ejemplo:

```toml
allow = [
  '^/usr/bin/.*',
  '^/usr/local/bin/.*',
  '^sudo -n .*'
]
```

En Windows, por ejemplo:

```toml
allow = [
  '^C:\\Windows\\System32\\.*',
  '^C:\\Users\\Administrator\\scripts\\.*\.bat'
]
```

Con una lista de permitidos así, envía los comandos con su ruta completa. Los scripts no se comprueban con la lista de permitidos;
desactívalos con `[remote-scripts] enabled = false` si un dispositivo solo debe ejecutar comandos permitidos. Reinicia el
cliente después de cambiar `rport.conf`.
