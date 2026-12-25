---
title: "Scripts y la biblioteca de scripts"
weight: 20
slug: scripts
source_hash: bd14a3c041fe3ea8cd11d16b49e54071da11369803883c9ddabbe10b01f0ff60
---
{{< toc >}}

La biblioteca de scripts guarda los comandos y scripts que ejecutas a menudo, con una versión para Linux, Windows y macOS de cada uno, un
historial completo de cambios y elementos integrados que mantiene Procy. Ejecuta un elemento en una mezcla de dispositivos y cada dispositivo
ejecuta la versión para su SO. Esta página también explica cómo se ejecutan los scripts en un dispositivo. Se aplica a Procy alojado y a los
servidores autoalojados.

## Elementos de la biblioteca {#library-entries}

Un **elemento de la biblioteca** tiene un nombre, una descripción, etiquetas y una **implementación** por sistema operativo: Linux, Windows
y macOS. Cada implementación tiene su propio código, su opción **Ejecutar como** (Auto, Comando o Script), su intérprete, su directorio
de trabajo, su tiempo límite y su ajuste de sudo. Un elemento necesita al menos una implementación.

Al ejecutar un elemento, cada dispositivo ejecuta la implementación para su SO. Un dispositivo cuyo SO no tiene implementación se
**omite**: no se le envía nada, aparece como omitido en los resultados y no cuenta como fallo. Si ningún
destino tiene una implementación que le corresponda, la ejecución se rechaza.

Abre **Biblioteca de scripts** en el menú para ver todos los elementos, con sus distintivos de SO, sus etiquetas y su versión. Usa el cuadro de búsqueda para
filtrar por nombre, etiqueta o tipo.

### Crear y editar un elemento {#create-and-edit-an-entry}

1. Haz clic en **Nuevo elemento**.
2. Escribe un **Nombre** (único) y, opcionalmente, una **Descripción** y etiquetas.
3. Añade una pestaña por cada **Sistema operativo** que admitas y escribe su código. Define **Intérprete**, **Directorio de
   trabajo**, **Tiempo límite (segundos)** y sudo para ese SO. **Quitar este SO** elimina una implementación.
4. Opcionalmente, describe el cambio en **Qué ha cambiado**; se muestra en el historial.
5. Guarda.

También puedes guardar código desde la página Ejecutar o desde la pestaña Ejecutar de un dispositivo con **Guardar en la biblioteca**; se guarda como la
implementación para el SO que elijas en **Guardar como versión para**.

### Versiones e historial {#versions-and-history}

Cada vez que guardas se crea una nueva **versión** (1, 2, 3, ...). Solo se ejecuta la versión más reciente, la **versión activa**; las versiones
anteriores se conservan como historial de solo lectura. **Historial**, en el editor del elemento, enumera todas las versiones con quién la guardó, cuándo
y qué cambió. Elige una versión para ver sus cambios o compararla con otra, y **Restaurar esta versión** para
volver a activarla. Una restauración guarda una versión nueva con el contenido antiguo, así que no se pierde nada.

Si otra persona guardó el elemento mientras lo editabas, tu guardado se rechaza y se te muestra la versión más reciente,
para que no sobrescribas su cambio por accidente.

**Autoalojado:** limita cuántas versiones se conservan con la sección `[library]` de `rportd.conf`. Ambos valores son `0` de forma predeterminada
(se conserva todo); la versión activa y la versión 1 nunca se eliminan.

```toml
[library]
  ## Conservar solo las N versiones más recientes de cada elemento.
  keep_versions = 20
  ## Eliminar las versiones con más de N días.
  keep_versions_days = 365
```

### Eliminar y recuperar {#delete-and-undelete}

Eliminar un elemento lo oculta, pero conserva su historial. Marca **Mostrar eliminados** en la página Biblioteca de scripts para ver los elementos
eliminados y **Recuperar** uno. Un elemento que ejecuta una [programación](/docs/automation/schedules/) no se puede eliminar; el
editor enumera esas programaciones en **Usado por**, para que puedas cambiarlas o quitarlas primero.

### Elementos integrados {#built-in-entries}

Procy incluye algunos elementos, marcados como **Integrado**. Son de solo lectura y se actualizan con cada versión de Procy (el historial
muestra «Updated with Procy _version_»). Haz clic en **Duplicar** para obtener tu propia copia editable.

| Elemento | Qué hace | Linux | Windows |
| --- | --- | --- | --- |
| **Client update** | Actualiza el cliente a la última versión estable si es más reciente; la revierte si no se reconecta. | sh, sudo | PowerShell |
| **OS updates** | Instala todas las actualizaciones pendientes del SO y reinicia el host si hace falta. | sh, sudo, 30 min | PowerShell, 60 min |
| **Restart** | Reinicia el host 1 minuto después de informar; se niega en un host que ejecuta el servidor de Procy. | sh, sudo | PowerShell |
| **Switch server** | Hace que el cliente apunte a las direcciones de conexión del servidor; lo revierte si no se reconecta. | sh, sudo | PowerShell |

**OS updates** en Linux funciona con apt (Debian, Ubuntu, Proxmox VE), dnf o yum (familia RHEL) y zypper (SUSE).
Espera hasta 10 minutos a que terminen las actualizaciones automáticas que ya estén en curso, respeta los paquetes retenidos y conserva los archivos de
configuración locales. Un `apt-get update` que lleva más de una hora con el bloqueo de las listas de paquetes se considera colgado y
se detiene. Cuando el mirror ya no tiene algunos paquetes (404, algo habitual cuando una versión del SO deja de tener soporte), la ejecución
actualiza las listas de paquetes, lo intenta una vez más y después falla indicando ese motivo: actualiza el SO. Cuando las listas de
paquetes no se pueden actualizar por un problema de red o del servidor, la ejecución espera entre 30 y 90 segundos y lo vuelve a intentar, hasta 3
veces en total. Después falla o, si apt pudo actualizar al menos algunas de las listas, instala lo que estas ofrecen y lo indica
en el resultado. Un
host que ejecuta el servidor de Procy nunca se reinicia automáticamente. El resultado se escribe en
`/var/lib/procy-os-updates/last.json` en el dispositivo.
En Windows, la búsqueda y la descarga de actualizaciones también se reintentan hasta 3 veces tras un error de red o del servidor.
La instalación nunca se repite tras un error así, en ningún sistema.
Cuando termina la ejecución, el servidor pide al dispositivo que vuelva a informar del estado de sus actualizaciones del SO, de modo que la lista de dispositivos
muestra el resultado sin esperar a la siguiente comprobación del cliente.

**Client update** y **Switch server** descargan primero el script de actualización del cliente. Si la conexión falla o el servidor
responde con un error temporal, lo reintentan durante hasta 75 segundos, con pausas aleatorias cada vez más largas; la salida lo indica.
El script de actualización hace lo mismo con el paquete del cliente (consulta
[Actualizar los clientes](/docs/devices/client-pairing/#updating-clients)).

**Restart** programa el reinicio para 1 minuto después, de modo que la ejecución informe antes. Ejecútalo en los dispositivos que muestran
**Reinicio pendiente**: en la página Dispositivos, filtra por **Reinicio pendiente**, selecciónalos y haz clic en **Reiniciar**. Un host que
ejecuta el servidor de Procy no se reinicia; duplica el elemento y define `FORCE=yes` (Linux) o `$Force = $true`
(Windows) si de verdad lo quieres. El resultado se escribe en `/var/lib/procy-restart/last.json` en Linux.

Los elementos integrados se ejecutan como scripts y usan sudo en Linux, así que el dispositivo necesita **Activar scripts y comandos remotos** y
**Dar permisos de sudo a scripts y comandos remotos** (opciones del instalador `-x` y `-s`).

**Autoalojado:** **Client update** y **Switch server** descargan el script de actualización del cliente del servicio de emparejamiento integrado
de tu servidor, así que `[pairing] enabled` debe estar activado y el servidor necesita su dirección pública (`[pairing] url`
o, si no, `[api] base_url`). Sin ellos, la ejecución se rechaza con «enable [pairing] and set its url (or api.base_url)».
**Switch server** define las direcciones enumeradas en `[server] url`. Consulta [emparejamiento de clientes](/docs/devices/client-pairing/).

### Ejecutar un elemento {#run-an-entry}

* Página **Ejecutar** o pestaña **Ejecutar** de un dispositivo: elige **Elemento de la biblioteca**, elige el elemento y los destinos, y haz clic en
  **Ejecutar**. La página muestra la versión activa, los SO para los que está **Implementado para** y cómo se reparten los destinos, por
  ejemplo «3 Linux, 1 Windows, 1 macOS omitido». La salida llega en directo, igual que con el código escrito.
* **Insertar desde la biblioteca**, en el editor de código, copia en cambio una implementación en el editor para modificarla antes de
  ejecutarla. Cambiar la copia no cambia el elemento.
* **Programaciones**: una programación puede ejecutar un elemento; cada ejecución usa la versión activa del elemento en ese momento. Consulta
  [programaciones](/docs/automation/schedules/).

Cada trabajo registra el elemento, la versión y la implementación del SO que se ejecutó.

### Elementos de la biblioteca a través de la API {#library-entries-through-the-api}

Los ejemplos usan un [token de API](/docs/api-and-cli/api-authentication/) y Procy alojado:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Crear un elemento:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/library/entries" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "name": "Disk usage",
    "description": "Shows free space",
    "tags": ["diagnostics"],
    "implementations": {
      "linux":   {"kind": "command", "code": "/usr/bin/df -h", "interpreter": "",
                  "is_sudo": false, "cwd": "", "timeout_sec": 60},
      "windows": {"kind": "script", "code": "Get-PSDrive -PSProvider FileSystem", "interpreter": "powershell",
                  "is_sudo": false, "cwd": "", "timeout_sec": 60}
    }
  }' | jq
```

Las claves de SO son `linux`, `windows` y `darwin` (macOS). `kind` es `auto`, `command` o `script`.

Ejecútalo. El cuerpo acepta los mismos destinos y opciones que los
[comandos para varios dispositivos](/docs/automation/command-execution/#several-devices) (`client_ids`, `group_ids`, `tags`,
`execute_concurrently`, `abort_on_error`) y devuelve un multitrabajo:

```shell
ENTRY_ID=4943d682-7874-4f7a-999c-b4ff5493fc3f
curl -s -u "$CREDS" -X POST "$PROCY/library/entries/$ENTRY_ID/run" \
  -H 'Content-Type: application/json' \
  --data-raw '{"group_ids": ["web-servers"], "execute_concurrently": true}' | jq
```

| Método y ruta | Qué hace |
| --- | --- |
| `GET /library/entries` | Enumera los elementos. Filtros `filter[name]`, `filter[tags]`, `filter[os]`, `filter[builtin]`, `filter[deleted]=true`; `sort`; paginación. |
| `POST /library/entries` | Crea un elemento (versión 1). |
| `GET /library/entries/{id}` | Un elemento con sus implementaciones. |
| `PUT /library/entries/{id}` | Guarda una versión nueva: el elemento completo más `base_version`; `409 Conflict` si esa no es la versión activa. `message` opcional. |
| `DELETE /library/entries/{id}` | Elimina. `409` con las programaciones que lo usan, si las hay. |
| `POST /library/entries/{id}/undelete` | Recupera. |
| `GET /library/entries/{id}/used-by` | Las programaciones que ejecutan el elemento. |
| `GET /library/entries/{id}/versions` | Las versiones (metadatos). |
| `GET /library/entries/{id}/versions/{n}` | El contenido de una versión. |
| `POST /library/entries/{id}/versions/{n}/restore` | Restaura la versión `n` como versión nueva (envía `base_version`). |
| `POST /library/entries/{id}/run` | Ejecuta en dispositivos. |

Los endpoints antiguos `/library/scripts` y `/library/commands` siguen funcionando, como vistas de elementos con una implementación
principal, pero están obsoletos. Usa `/library/entries` para los scripts nuevos.

## Cómo se ejecutan los scripts en un dispositivo {#how-scripts-run-on-a-device}

El código se ejecuta como **script** cuando eliges Script, o cuando Auto ve varias líneas o una línea `#!`. El dispositivo:

1. escribe el script en un archivo temporal con un nombre aleatorio en `{data_dir}/scripts` (en Linux, normalmente
   `/var/lib/rport/scripts`),
2. lo ejecuta con el intérprete, por ejemplo `sh /var/lib/rport/scripts/f68a779d-....sh`, o
   `powershell -executionpolicy bypass -file C:\...\f68a779d-....ps1` en Windows,
3. elimina el archivo, tanto si el script tuvo éxito como si no.

### Ejecución de scripts {#scripts-execution}

Los scripts necesitan que estén activados tanto los comandos remotos como los scripts remotos en el `rport.conf` del dispositivo. La opción del instalador
**Activar scripts y comandos remotos** (`-x`) activa ambos.

```toml
[remote-commands]
  enabled = true

[remote-scripts]
  enabled = true
```

Los scripts no se comprueban con la lista de comandos permitidos (consulta
[proteger tu entorno](/docs/automation/command-execution/#securing-your-environment)), así que desactiva
`[remote-scripts]` en un dispositivo que solo deba ejecutar comandos permitidos.

### Personalizar un intérprete {#customizing-an-interpreter}

El intérprete predeterminado es `/bin/sh` en Linux y macOS (o el intérprete de la línea `#!` del script) y `cmd` en
Windows. Otros valores:

* `powershell` en Windows.
* `tacoscript` en Linux y Windows (consulta [más abajo](#tacoscript)).
* Una ruta absoluta a un intérprete de tu elección, como `/usr/local/bin/zsh` o
  `C:\Program Files\PowerShell\7\pwsh.exe`. En Linux y macOS debe aceptar `-c`. En Windows, si la ruta contiene
  «powershell» (en mayúsculas o minúsculas), se añade automáticamente `-Noninteractive -executionpolicy bypass -File`.
* Un **alias** definido en el dispositivo, en la sección `[interpreter-aliases]` de `rport.conf`. El alias también puede definir la
  codificación de entrada y de salida:

  ```toml
  [interpreter-aliases]
    pwsh7 = 'C:\Program Files\PowerShell\7\pwsh.exe'
    pwsh7enc = ['C:\Program Files\PowerShell\7\pwsh.exe', 'windows-1252', 'cp437']
    bash = 'C:\Program Files\Git\bin\bash.exe'
  ```

  Después envía `pwsh7` como intérprete.

### Ejecutar un script a través de la API {#run-a-script-through-the-api}

Envía el script codificado en base64. En un dispositivo:

```shell
CLIENT_ID=my-client
curl -s -u "$CREDS" -X POST "$PROCY/clients/$CLIENT_ID/scripts" \
  -H 'Content-Type: application/json' \
  --data-raw "{
    \"script\": \"$(base64 -w0 ./check.sh)\",
    \"interpreter\": \"/bin/bash\",
    \"cwd\": \"/tmp\",
    \"is_sudo\": false,
    \"timeout_sec\": 60
  }" | jq
```

La respuesta contiene el ID del trabajo; obtén el resultado con
`GET /clients/{client_id}/commands/{job_id}`, como con los [comandos](/docs/automation/command-execution/#one-device).

En varios dispositivos, `POST /scripts` acepta los mismos campos más `client_ids`, `group_ids` o `tags`,
`execute_concurrently` y `abort_on_error`, y devuelve un multitrabajo (`GET /commands/{job_id}`). Para la salida en directo,
usa el endpoint WebSocket `/api/v1/ws/scripts`.

Las peticiones a la API están limitadas a 10 KB de forma predeterminada (`[api] max_request_bytes` en servidores autoalojados). Para un script
más largo, guárdalo como elemento de la biblioteca y ejecuta el elemento: esa petición sigue siendo pequeña, por largo que sea el script.

### Tacoscript {#tacoscript}

[Tacoscript](https://github.com/openrport/tacoscript) ejecuta scripts en un formato parecido a los states de SaltStack en Linux y
Windows, sin necesidad de otras herramientas: condiciones sobre códigos de salida, archivos y datos del host, instalación de paquetes, creación de archivos,
dependencias entre tareas y variables. Instálalo en el dispositivo (opción del instalador **Instalar Tacoscript junto con
el cliente Procy**, `-i`) y usa `tacoscript` como intérprete:

```yaml
# Muestra la fecha actual.
date command:
  cmd.run:
    - names:
      - date
```
