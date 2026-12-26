---
title: "Enviar archivos a dispositivos"
weight: 40
slug: file-reception
source_hash: f0d396d8264b48110e196f82c723ea1f35910e3c659eebc2ad81f051d3378071
---
{{< toc >}}

Copia un archivo desde tu equipo a uno o muchos dispositivos a través del servidor de Procy, por ejemplo para distribuir software
o archivos de configuración. Esto funciona en Procy alojado y en servidores autoalojados.

{{< mermaid class="text-center">}}
flowchart TD
    1[Tu navegador, procy-cli o curl]-->|subida por HTTPS|2[Servidor de Procy]
    2-->|SFTP por la conexión del dispositivo|3[Dispositivo]
    2-->|SFTP por la conexión del dispositivo|4[Dispositivo]
    2-->|SFTP por la conexión del dispositivo|5[Dispositivo]
{{< /mermaid >}}

Subes el archivo una sola vez. El servidor lo guarda en una carpeta temporal y se lo comunica a cada dispositivo por la
conexión que el dispositivo ya mantiene. Cada dispositivo lo descarga con SFTP por esa conexión, comprueba su suma de verificación
MD5, fija el modo y el propietario si se le pide y lo mueve al destino. Después, el servidor elimina su copia.

## Antes de empezar {#before-you-start}

* El dispositivo debe aceptar archivos. Cuando instales un cliente desde la interfaz web, marca **Activar la transferencia de archivos**
  (opción del instalador `-r`). Para que el dispositivo pueda escribir en cualquier lugar y cambiar los propietarios de
  los archivos en Linux, marca también **Activar permisos de sudo
  para la transferencia de archivos** (`-b`); consulta [adónde pueden ir los archivos](#where-files-may-go).
* Tu grupo de usuarios necesita el permiso **uploads** (consulta [permisos](/docs/hosted/permissions-model/)).
* Los archivos están limitados a 10 MB de forma predeterminada (`[api] max_filepush_size` en servidores autoalojados). En Procy alojado, las subidas
  cuentan para la transferencia de tu organización, y las subidas nuevas se rechazan al llegar al
  [límite estricto de transferencia](/docs/hosted/billing-and-usage/#when-you-reach-the-transfer-allowance).

## Enviar un archivo desde la interfaz web {#send-a-file-from-the-web-interface}

Abre la página del dispositivo, pestaña **Archivos**, **Subir un archivo**:

1. **Archivo local**: elige el archivo.
2. **Ruta remota**: la carpeta y el nombre del archivo en el dispositivo, como `/tmp/test.txt` o `C:\Windows\temp\test.txt`.
3. Opcionalmente:
   * **Forzar sobrescritura**: sustituye el archivo si ya existe. Sin esta opción, un archivo existente no se toca.
   * **Sincronizar**: si el archivo existe, lo sustituye solo cuando su contenido es distinto, y aplica el modo y el propietario indicados abajo.
   * **Modo (opcional)**, **Usuario (opcional)**, **Grupo (opcional)** (solo Unix): los permisos del archivo, como
     `0644`, y su propietario. De forma predeterminada, el archivo pertenece al usuario y al grupo que ejecutan el cliente de Procy.
4. Súbelo.

## Enviar un archivo a través de la API {#send-a-file-through-the-api}

`POST /files` recibe un formulario multipart (no JSON). El archivo va en la parte `upload`; las demás partes definen los destinos
y las opciones:

```shell
curl -s -u 'you@example.com:<api-token>' -X POST https://procy.sh/api/v1/files \
  -F 'upload=@./nginx.conf' \
  -F 'client_id=89C4AB76-D90A-555C-85BF-9F8770A3036F' \
  -F 'client_id=b4f795ef-718f-4f69-8f6f-b304b38a904f' \
  -F 'dest=/etc/nginx/nginx.conf' \
  -F 'sync=true' \
  -F 'mode=0644' \
  -F 'user=root' \
  -F 'group=root'
```

`upload` (obligatorio)
: El archivo.

`dest` (obligatorio)
: La ruta absoluta en el dispositivo, incluido el nombre del archivo. Se rechazan las rutas dentro de `/proc/`, `/sys/`, `/dev/` y `/run/`.

`client_id`, `group_id`
: Un dispositivo o un [grupo de clientes](/docs/devices/client-groups/) al que enviar. Repite la parte para añadir más.

`tags`
: En lugar de IDs, envía a los dispositivos por etiqueta, en JSON: `{"tags": ["linux"], "operator": "AND"}`.

`force`
: `true` sobrescribe un archivo existente. Valor predeterminado `false`: un archivo existente se omite.

`sync`
: `true`: si el archivo existe, lo sobrescribe solo cuando las sumas MD5 son distintas, y le aplica `mode`, `user` y `group`.
  Un archivo que no existe se crea como de costumbre.

`mode` (solo Unix)
: El modo del archivo en octal, como `0644`. Valor predeterminado `0764`.

`user`, `group` (solo Unix)
: El propietario y el grupo. Valor predeterminado: el usuario que ejecuta el cliente de Procy y su grupo.

El servidor responde en cuanto ha recibido el archivo. Eso no significa que todos los dispositivos lo tengan ya.

### Seguir los resultados {#follow-the-results}

Cada dispositivo informa del éxito o del fallo. Para seguirlos en directo, abre el WebSocket `/api/v1/ws/uploads`; entrega
mensajes de todas las subidas que ocurren mientras está abierto, por ejemplo:

```json
{
  "client_id": "89C4AB76-D90A-555C-85BF-9F8770A3036F",
  "uuid": "482ae29e-d372-4d21-8cb4-58d75482b7e1",
  "filepath": "/etc/nginx/nginx.conf",
  "size": 17118,
  "message": "file successfully copied to destination",
  "status": "success"
}
```

`uuid` coincide con el ID que devolvió la petición de subida. Los errores llegan con la misma forma, con `"status": "error"` y el
motivo en `message`. El servidor no conserva estos mensajes, pero el **Registro de auditoría** registra cada subida y su
resultado por dispositivo.

**Autoalojado:** para probar el WebSocket en un navegador, define `enable_ws_test_endpoints = true` en `[server]`, reinicia
`rportd` y abre `/api/v1/test/uploads/ui`.

## Adónde pueden ir los archivos {#where-files-may-go}

En Linux, el cliente de Procy se ejecuta con el usuario sin privilegios `rport`, así que solo puede escribir donde ese usuario puede. Mover un
archivo a una carpeta protegida o cambiar su propietario requiere reglas de sudo. La opción del instalador **Activar permisos de sudo para
la transferencia de archivos** (`-b`) crea estas:

```text
# /etc/sudoers.d/rport-filereception
# Permite al cliente de Procy cambiar el propietario de los archivos que recibió del servidor
rport ALL=NOPASSWD: /usr/bin/chown * /var/lib/rport/filepush/*_rport_filepush
# Permite al cliente de Procy mover los archivos recibidos a cualquier carpeta
rport ALL=NOPASSWD: /usr/bin/mv /var/lib/rport/filepush/*_rport_filepush *
```

Restríngelas si el dispositivo solo debe recibir archivos en algunas carpetas.

Permitan lo que permitan las reglas de sudo, el cliente se niega a escribir en las carpetas de `[file-reception] protected` de su
`rport.conf`. La lista contiene [patrones glob](https://en.wikipedia.org/wiki/Glob_(programming)) y se aplica a la
carpeta y a la ruta del archivo:

```toml
[file-reception]
  ## Recibir los archivos que envía el servidor.
  enabled = true
  ## Valor predeterminado en Linux
  protected = ['/bin', '/sbin', '/boot', '/usr/bin', '/usr/sbin', '/dev', '/lib*', '/run']
  ## Valor predeterminado en Windows
  #protected = ['C:\Windows\', 'C:\ProgramData']
```

Por ejemplo, `/bin` rechaza `/bin/yourfile.txt` pero no `/etc/bin/yourfile.txt`, y `C:\Windows\*.exe` rechaza
`C:\Windows\program.exe` pero no `C:\Windows\program.txt`.

Para que un dispositivo deje de recibir archivos, define `[file-reception] enabled = false` y reinicia el cliente.
