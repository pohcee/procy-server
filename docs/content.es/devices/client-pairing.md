---
title: "Emparejar y actualizar clientes"
weight: 20
slug: client-pairing
source_hash: f2f4e567af02b26c57afb9d95002e04dfb62dead36c45e4afc6c975ba4eec33e
---
{{< toc >}}

El emparejamiento instala un cliente con un comando de una sola línea. Creas un código de emparejamiento, ejecutas el comando generado en el dispositivo
y el instalador configura `rport` con la dirección del servidor, la huella y las credenciales correctas. El mismo servicio te ofrece
un script para actualizar los clientes de forma segura. En Procy alojado, el emparejamiento está siempre activado. En un servidor autoalojado se activa en
`rportd.conf`. Para los pasos en la interfaz web, consulta [Añadir un dispositivo](/docs/devices/install-and-run-a-client/).

![Emparejamiento: crea un código en la interfaz web, ejecuta el comando de una línea en el dispositivo, el instalador
configura el cliente de Procy y el cliente se conecta](/docs/images/procy-pairing.svg)

## Cómo funciona el emparejamiento {#how-pairing-works}

1. La interfaz web crea credenciales de cliente y las deposita en el servidor (`POST /pairing`). El servidor
   responde con un código de emparejamiento y los comandos de Linux y Windows.
2. En el dispositivo, el comando descarga `<server>/pairing/<code>`. El servidor devuelve un instalador que lleva integradas las
   credenciales, la URL de conexión y la huella del servidor: un script de shell para `curl` y `wget`,
   y PowerShell para `Invoke-WebRequest`.
3. El instalador descarga el paquete del cliente, lo comprueba con las sumas de verificación publicadas, escribe `rport.conf`,
   instala el servicio y lo inicia. El cliente se conecta.

En Procy alojado, el servidor es `https://procy.sh` y los clientes se conectan a `https://connect.procy.sh`.

### Seguridad {#security}

- Un código de emparejamiento da acceso a las credenciales del cliente que contiene el instalador. Los códigos tienen 20
  caracteres aleatorios, funcionan una sola vez
  y caducan al cabo de una hora (autoalojado: `code_ttl`).
- Los códigos se guardan en memoria. En un servidor autoalojado, reiniciar `rportd` invalida todos los códigos abiertos.
- Las búsquedas fallidas de códigos tienen un límite de frecuencia por dirección IP, y las respuestas nunca se guardan en caché.
- El instalador rechaza un paquete cuya suma de verificación no coincide.

## Activar el emparejamiento (autoalojado) {#enable-pairing-self-hosted}

Añade una sección `[pairing]` a `/etc/rport/rportd.conf`:

```toml
[pairing]
  enabled = true
  ## URL base pública de rportd que se usa en los comandos. Por defecto, [api] base_url,
  ## y sin ella, el esquema y el host de cada petición.
  url = "https://procy.example.com"
  ## Desde dónde descarga el instalador los paquetes del cliente. Obligatorio.
  downloads_url = "https://procy.example.com/downloads"
  ## Cuánto tiempo es válido un código. Por defecto, 1h.
  #code_ttl = "1h"
  ## Un código deja de funcionar tras su primera descarga. Ponlo a true para permitir reutilizarlo hasta que caduque.
  #allow_code_reuse = false
```

Enumera en `[server] url` las direcciones a las que deben conectarse los clientes. La primera es la predeterminada en la interfaz web.
Las direcciones no especificadas y de loopback (`0.0.0.0`, `127.0.0.1`, `localhost`) nunca se dan a los clientes.

```toml
[server]
  url = ["https://connect.example.com", "http://connect.example.com"]
```

Reinicia el servidor con `sudo systemctl restart rportd.service`. Sirve `rportd` por
[HTTPS](/docs/self-hosting/securing-rportd-with-https/), ya que los instaladores llevan credenciales.

Con el emparejamiento activado, `rportd` sirve estas rutas:

| Ruta | Acceso | Devuelve |
| --- | --- | --- |
| `POST /pairing` | administradores de la API | un código de emparejamiento y los comandos de Linux y Windows |
| `GET /pairing/<code>` | cualquiera que tenga el código | el instalador |
| `GET /pairing/update` | cualquiera | el script de actualización del cliente |

La [API de estado](/docs/api/) devuelve `<url>/pairing` como `pairing_url`, así que la interfaz web lo encuentra sin más
configuración.

### Servir los paquetes del cliente {#serve-the-client-packages}

El instalador no descarga desde GitHub. Espera encontrar los paquetes del cliente en `downloads_url` con esta estructura:

```text
<downloads_url>/rport/stable/VERSION
<downloads_url>/rport/stable/SHA256SUMS
<downloads_url>/rport/stable/rport_linux_<arch>.tar.gz
<downloads_url>/rport/stable/rport_windows_x86_64.zip
```

`VERSION` contiene el número de versión y `SHA256SUMS`, las sumas de verificación de los archivos. `<arch>` es la salida de
`uname -m`, con `aarch64` como `arm64` y `armv6l`/`armv7l` como `armv6`/`armv7`. Toma los archivos de la
[página de versiones](https://github.com/pohcee/procy-server/releases/latest) y renómbralos sin la versión. Para
la opción `-t` (inestable), publica la misma estructura en `rport/unstable/`. Para ofrecer Tacoscript, publícalo en
`<downloads_url>/tacoscript/stable/`.

Vale cualquier servidor web estático, por ejemplo una carpeta dentro del `doc_root` de `rportd`.

### Crear un código a través de la API {#create-a-code-through-the-api}

Puedes crear un código sin la interfaz web. Necesitas un administrador y credenciales de cliente que el servidor
acepte, por ejemplo del [endpoint `/clients-auth`](/docs/self-hosting/client-authentication/):

```shell
curl -s -u admin:$TOKEN https://procy.example.com/pairing \
  -H "Content-Type: application/json" \
  --data-raw '{
    "connect_url": "https://connect.example.com",
    "fingerprint": "<FINGERPRINT>",
    "client_id": "client7",
    "password": "<CLIENT_PASSWORD>"
  }'
```

La respuesta contiene `pairing_code`, `expires` y los comandos en `installers.linux` e `installers.windows`. La
huella se muestra en **Ajustes → Información del servidor**.

## Actualizar los clientes {#updating-clients}

`GET /pairing/update` devuelve el script de actualización del cliente. Ejecútalo como root en Linux o como administrador en Windows,
en el dispositivo o como comando remoto. La forma más sencilla es el elemento integrado **Client update** de la
**Biblioteca de scripts**: ejecútalo en un dispositivo, en un grupo de clientes o en todos.

A mano en Linux:

```shell
curl -fsSL https://procy.sh/pairing/update -o rport-update.sh && sudo sh rport-update.sh -n -m
```

En Windows:

```powershell
Invoke-WebRequest -UseBasicParsing https://procy.sh/pairing/update -OutFile rport-update.ps1
powershell -ExecutionPolicy Bypass -File .\rport-update.ps1 -m
```

En un servidor autoalojado, usa la dirección de tu propio servidor en lugar de `https://procy.sh`.

En un dispositivo que tiene [`procy`](/docs/devices/procy-on-a-device/), `procy service update` hace lo mismo: descarga
el script de actualización del servidor desde el que se instaló el dispositivo y lo ejecuta igual que el elemento **Client update**.

```shell
procy service update
procy service update --status
```

En Windows, `procy service update` pide derechos de administrador cuando lo ejecutas en un terminal. Añade
`--server https://procy.sh` (o la dirección de tu propio servidor) en un dispositivo instalado antes de que existiera `procy`, hasta su
primera actualización. El elemento de la biblioteca y los comandos anteriores siguen funcionando tal cual.

La página Dispositivos considera que un cliente está desactualizado cuando es más antiguo que el cliente más reciente de tu flota o que la
versión publicada en el canal estable de tu sitio de descargas (`<downloads_url>/rport/stable/VERSION`, la que
instala el script de actualización), la que sea más reciente. El servidor lee ese archivo cada 10 minutos.

La actualización está supervisada, de modo que una actualización fallida no deja un dispositivo inaccesible:

1. El script descarga el cliente más reciente, lo comprueba con `SHA256SUMS` y hace una copia de seguridad del programa actual,
   de `rport.conf` y de `procy` (si lo puso ahí un instalador o una actualización). Las descargas que fallan por la
   conexión o por un error temporal del servidor se reintentan, hasta 100 segundos en total. Un archivo que falta o una suma de verificación
   incorrecta terminan la actualización de inmediato; el cliente sigue funcionando sin cambios.
2. Un supervisor, iniciado por separado del cliente (una unidad `systemd-run` en Linux, una tarea que se ejecuta como SYSTEM en
   Windows), detiene el cliente, instala la nueva versión y lo vuelve a iniciar. Cuando el nuevo paquete incluye `procy`, el
   supervisor lo instala en el mismo paso, junto al cliente (`/usr/local/bin/procy`,
   `C:\Program Files\rport\procy.exe`), salvo que ya haya allí otro programa con ese nombre.
3. El nuevo cliente debe conectarse al servidor en 120 segundos y seguir funcionando 20 más. Si no lo hace, el
   supervisor restaura el programa y la configuración anteriores y reinicia el cliente. También restaura el
   `procy` anterior, o lo quita si el dispositivo no lo tenía antes.

Ejecutado como comando remoto, el script termina en cuanto se ha iniciado el supervisor, y el cliente se reinicia unos
segundos después. El resultado está en `/var/lib/rport-update/status.json` en Linux y en
`C:\Program Files\rport\update\status.json` en Windows, junto a un `update.log`. Windows también lo anota en el
registro de eventos de aplicación (origen `rport-update`). `status` es `success`, `rolled_back` o `rollback_failed`.
`procy service update --status` muestra el mismo resultado, y su código de salida los distingue (consulta
[códigos de salida](/docs/devices/procy-on-a-device/#exit-codes)).

Usa `-t` para el canal inestable. Para instalar un paquete concreto, pasa `-z <url or file>` en Linux (`tar.gz`, `deb`
o `rpm`; define `PKG_SHA256` para comprobarlo) o `-pkgUrl <url or file>` en Windows. Ejecuta el script con `-h` para ver todas las
opciones.

{{< hint type=note >}}
Las versiones de Windows anteriores a Windows 11 y Server 2022 no pueden usar TLS 1.3. En un servidor autoalojado con dispositivos así, deja
`tls_min` en `[api]` con su valor predeterminado, `"1.2"`. Con `"1.3"` no pueden descargar el instalador, el script de actualización ni
el cliente.
{{< /hint >}}

## Trasladar los clientes a una nueva dirección del servidor (autoalojado) {#moving-clients-to-a-new-server-address-self-hosted}

Los clientes se conectan al `server` de su `rport.conf` y prueban `fallback_servers` cuando no pueden llegar a él. Para trasladarlos
a una dirección nueva, por ejemplo después de un cambio de dominio, mantén la dirección antigua funcionando hasta que se hayan trasladado todos los clientes:

1. Haz que los nuevos nombres apunten al servidor y enuméralos en `[server] url` en `rportd.conf`, primero el que deben usar
   los clientes. Los demás pasan a ser los servidores de respaldo de los clientes:

   ```toml
   [server]
     url = ["http://connect.example.com", "http://eu.connect.example.com"]
   ```

   Reinicia `rportd`. Los nuevos comandos de instalación usan ahora la primera URL.
2. Ejecuta el elemento integrado de la biblioteca **Switch server** en unos pocos clientes de prueba y después en el resto. Solo cambia
   `server` y `fallback_servers` en la sección `[client]` y reinicia el cliente con el mismo supervisor que una
   actualización: si el cliente no se reconecta en dos minutos, se restaura el `rport.conf` anterior. El resultado está
   en el mismo `status.json`.
3. Sigue el progreso. Cada dispositivo muestra el nombre de host con el que se conectó: **Conectado mediante** en la pestaña Resumen
   del dispositivo y `connected_host` en la API:

   ```text
   GET /api/v1/clients?fields[clients]=id,name,connected_host,disconnected_at
   ```

   Un cliente se ha trasladado cuando su `connected_host` es uno de los nombres nuevos. Un `connected_host` vacío significa que el cliente
   no se ha conectado desde que el servidor empezó a registrarlo: cuéntalo como no trasladado. Los clientes sin conexión conservan el nombre de
   su última conexión hasta que vuelven y se cambian.
4. Mantén el nombre antiguo apuntando al servidor hasta que todos los clientes muestren un nombre nuevo, más un período de gracia para los dispositivos que
   rara vez están en línea.
