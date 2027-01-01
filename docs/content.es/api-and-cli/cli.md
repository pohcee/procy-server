---
title: "procy-cli: la línea de comandos de Procy"
weight: 20
slug: cli
source_hash: 00a0a0ede4f7e9a655c1b264f3bb0903a862091199886110f9cd924b48a513b3
---
{{< toc >}}

`procy` es un único programa para trabajar con dispositivos desde tu terminal: enumerarlos, abrir sesiones SSH y escritorios
remotos, copiar y sincronizar archivos, conectar unidades, reenviar puertos y abrir túneles, todo con tu inicio de sesión en Procy. Funciona en
Linux, macOS, FreeBSD y Windows, con Procy alojado y con servidores autoalojados. El código fuente está en
[github.com/pohcee/procy-cli](https://github.com/pohcee/procy-cli).

## Instalación {#install}

En Linux, macOS y FreeBSD (vuelve a ejecutarlo para actualizar):

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

En Windows, en PowerShell (vuelve a ejecutarlo para actualizar):

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Después inicia sesión, con el nombre de tu propio servidor si lo alojas tú:

```shell
procy login --host procy.sh
```

El instalador instala la versión más reciente solo para ti, sin necesidad de administrador. En Linux, macOS y FreeBSD, los
comandos de `~/.local/bin` llevan todos al mismo programa, con autocompletado para bash y zsh. Algunos comandos usan programas del
sistema: `ssh`, `scp`, `rsync`, `sshfs` y, para las [unidades](#procy-mount), FUSE 3. El instalador indica cuáles
faltan y no instala nada más. Con `PROCY_INSTALL_PACKAGES=yes` los instala con tu gestor de
paquetes (Debian, Ubuntu, Fedora, openSUSE, Arch y sus derivados), para lo cual `sudo` puede pedirte la contraseña.

En Windows, `procy.exe` tiene los mismos comandos excepto `rsync` y `sshfs`. El instalador también instala el controlador de
las unidades, para lo cual Windows pide un administrador.

Los comandos usan el proxy de `HTTPS_PROXY` o `ALL_PROXY` (también SOCKS5) y respetan `NO_PROXY`. Detrás de un proxy que
inspecciona HTTPS, define `PROCY_CA_FILE` con su certificado.

Para quitar los comandos de Linux, ejecuta `~/.local/share/procy/cli/uninstall.sh`.

### Con un token de API {#with-an-api-token}

Para automatizar, o en lugar de iniciar sesión, crea un [token de API](/docs/api-and-cli/api-authentication/) (alcance
**Lectura + escritura**, ya que los comandos crean túneles) y define esto en el perfil de tu shell:

```bash
export PROCY_HOST=procy.sh                          # el servidor; la API está en https://$PROCY_HOST/api/v1
export PROCY_CREDENTIALS='you@example.com:<api-token>'
```

Para un servidor autoalojado, pon en `PROCY_HOST` su nombre de host. El servidor debe estar accesible por HTTPS.

{{< hint type=note >}}
Antes, los comandos se llamaban `rport-*`. `rport-clients`, `rport-ssh` y los demás siguen instalándose como
envoltorios que ejecutan el comando `procy-*` correspondiente, y `RPORT_HOST` / `RPORT_CREDENTIALS` se siguen leyendo cuando las
variables `PROCY_*` no están definidas. Pásate a los nombres nuevos; los antiguos se eliminarán en una futura versión mayor.
{{< /hint >}}

## Cómo encuentra los dispositivos y llega a ellos {#how-it-finds-and-reaches-devices}

Los comandos identifican un dispositivo por su **nombre**, que debe coincidir con exactamente un dispositivo.

Para llegar a un dispositivo, `procy ssh`, `scp`, `rsync`, `sshfs` y `rdp` se conectan con tu inicio de sesión, mediante
[`procy connect`](#procy-connect): no se abre ningún puerto en el servidor, y tu equipo solo necesita el puerto 443 saliente.
Consulta [conectarse con procy](/docs/remote-access/connecting-with-procy/) para saber qué significan los mensajes sobre el cifrado.

Cuando el servidor todavía no puede hacerlo, abren (o reutilizan) en su lugar un [túnel bajo demanda](/docs/remote-access/on-demand-tunnels/)
hacia el puerto del dispositivo, permitido solo desde tu dirección IP pública actual y cerrado tras 5 minutos de inactividad, y
lo indican. Con `--end-to-end` o `PROCY_END_TO_END=1` se detienen en su lugar. Si tu organización tiene los
[puertos públicos](/docs/hosted/organizations/#public-ports) desactivados, también se detienen, con el código de salida 2: «This Procy server can't
connect through a sign-in, and public ports are off in your organization. Ask an administrator.»

Un dispositivo puede rechazar conexiones (consulta
[qué acepta el dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). En ese caso, los comandos muestran
el mensaje del servidor, como «NAME doesn't accept connections from people's procy (its [connections] accept_people
setting).», y se detienen con el código de salida 2. No se intenta nada más.

El nombre de usuario SSH procede de la [credencial](/docs/remote-access/terminal/#credentials) SSH predeterminada del dispositivo; añade una en
la pestaña **Ajustes → Credenciales y metadatos** del dispositivo. Si no la hay, se usa la entrada `ssh-user` del almacén seguro del dispositivo y, después, el nombre de usuario de su
credencial RDP: un dispositivo Windows no necesita credencial SSH. Solo se lee el nombre de usuario: autentícate en SSH como de costumbre, por
ejemplo con tu clave SSH.

Con `--path direct-first` o `--path direct`, o con `PROCY_PATH`, los datos van directamente al dispositivo en lugar de pasar por el
servidor de Procy. Consulta [directamente al dispositivo](/docs/remote-access/connecting-with-procy/#straight-to-the-device).

## Comandos {#commands}

Todos los comandos muestran su ayuda con `-h` o `--help`.

### procy-clients {#procy-clients}

Enumera los dispositivos con su estado, su nombre de host y su número de túneles.

```text
$ procy-clients
CLIENT_NAME   CLIENT_ID                              STATUS   HOSTNAME    TUNNELS
client-01     e0668077-d9b8-40aa-b5e6-420f38b05637   online   10.2.20.10  1
client-02     e0668077-d9b8-40aa-b5e6-420f38b05638   offline  10.2.20.11  0
```

* `--status=online` o `--status=offline` (`-o` es la forma corta de online) filtra por estado.
* `--json` muestra la respuesta tal cual de la API, para scripts.

### procy forward {#procy-forward}

Reenvía un puerto de un dispositivo, o de un host de su red, a `localhost` en tu equipo:

```text
$ procy forward erp-gateway 11112
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
$ procy forward --local 8443 web-01 192.168.1.50:443
```

* `--local PORT` escucha en un puerto local distinto del del dispositivo. Un puerto en uso es un error.
* `--end-to-end` rechaza las conexiones que no estarían cifradas hasta el dispositivo.
* `--path` indica por dónde van las conexiones: `relay`, `direct-first` o `direct`.
* `--wait SECONDS` es cuánto espera a un servidor o dispositivo que desaparece un momento (60, salvo que
  `PROCY_CONNECT_WAIT` indique otro tiempo; `0` no espera).

Solo escucha en `127.0.0.1` y `::1`, hasta Ctrl+C, un cierre de sesión, la pérdida de tu acceso o un rechazo del
dispositivo. Cuando el servidor o el dispositivo desaparecen un momento, sigue escuchando y las conexiones nuevas esperan. Más detalles en
[conectarse con procy](/docs/remote-access/connecting-with-procy/#forward-a-port).

### procy connect {#procy-connect}

Conecta la entrada y la salida estándar a un puerto de un dispositivo, para `ProxyCommand` en tu configuración de SSH y para scripts:

```text
procy connect --stdio --scheme ssh -- web-01 22
procy connect --check -- web-01 22
```

* `--stdio` transmite los bytes; los mensajes van a la salida de error estándar. `--quiet` omite los primeros, pero nunca la
  frase que indica que la conexión no está cifrada hasta el dispositivo.
* `--check` solo pregunta al servidor si puedes conectarte y muestra su respuesta en JSON. Responde de inmediato, salvo que se indique
  `--wait` o `PROCY_CONNECT_WAIT`.
* `--wait SECONDS`: cuánto esperar al conectarse cuando el servidor o el dispositivo desaparecen un momento (60 de forma
  predeterminada; `0` no espera). Consulta
  [cuando el servidor o el dispositivo desaparecen](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment).
* `--scheme` nombra el servicio (`ssh`, `rdp`, `scp`, `rsync`, `sshfs`, `forward`) en la actividad de túneles.
* Una conexión cifrada hasta el dispositivo continúa después de una breve interrupción de su camino, cuando el servidor y el dispositivo lo admiten;
  `PROCY_RESUME=0` lo desactiva. Consulta
  [conexiones que continúan tras una interrupción](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break).
* `--end-to-end` rechaza una conexión que no estaría cifrada hasta el dispositivo.
* `--path` indica por dónde va la conexión: `relay`, `direct-first` o `direct`.

| Código de salida | Significado |
| --- | --- |
| `0` | hecho |
| `1` | un error: la red, un proxy, la sesión terminó |
| `2` | rechazado (sin acceso, dispositivo sin conexión, no permitido en el dispositivo, ...); no se intenta nada más |
| `3` | el servidor de Procy es demasiado antiguo para esto; quien llama puede abrir un túnel en su lugar |
| `4` | `--end-to-end`, y la conexión no estaría cifrada hasta el dispositivo |
| `5` | `--path direct`, y no hay conexión directa |

Hay un ejemplo de `ssh_config` en [conectarse con procy](/docs/remote-access/connecting-with-procy/#your-own-ssh-configuration).

### procy-status {#procy-status}

Muestra el estado del servidor en JSON (`GET /status`).

### procy-ssh {#procy-ssh}

Abre una sesión SSH en un dispositivo o ejecuta allí un comando:

```text
procy-ssh client-01
procy-ssh client-01 "ls -l /tmp"
```

`-v` muestra lo que hace, para diagnosticar problemas, incluido el `ProxyCommand` que pasa a SSH. Las comprobaciones de la clave de host se omiten,
como antes.

En Windows, `procy ssh` usa el cliente OpenSSH de Windows (Configuración → Sistema → Características opcionales → Cliente OpenSSH).
Nada más en procy lo necesita.

### procy-rdp {#procy-rdp}

Abre el programa de escritorio remoto de tu propio equipo en un dispositivo:

```text
procy rdp client-01
procy rdp -u 'CORP\jo' client-01
procy rdp client-01 3389 192.168.1.50
```

El puerto del dispositivo es `3389`, salvo que indiques otro. Con un tercer argumento te conectas a través del dispositivo a otro
host de su red.

Reenvía un puerto local libre al dispositivo (como hace [`procy forward`](#procy-forward)), inicia en él tu programa de escritorio
remoto y se detiene cuando se cierra el programa. Inicia el primer programa que encuentra: Conexión a Escritorio remoto
(Windows), FreeRDP, Remmina, KRDC, rdesktop o la app para archivos `.rdp` en macOS (Windows App). Si no hay ninguno, lo
indica y no conecta nada.

El nombre de usuario es el de la [credencial](/docs/remote-access/terminal/#credentials) de escritorio remoto predeterminada del dispositivo,
o el que indiques con `-u`. El programa pide la contraseña: no se usan las contraseñas guardadas. `procy rdp` requiere
procy-cli 1.3.0 o posterior.

### procy-scp {#procy-scp}

Copia archivos a un dispositivo o desde él. Escribe el lado remoto como `<device name>:<path>`:

```text
procy-scp local-file.txt client-01:/tmp/remote-file.txt
procy-scp client-01:/var/log/syslog ./
```

### procy-rsync {#procy-rsync}

Sincroniza archivos o carpetas con rsync sobre SSH. `-d` elimina en el destino los archivos que no están en el origen
(`rsync --delete`):

```text
procy-rsync ./site/ client-01:/var/www/site/
procy-rsync -d client-01:/etc/nginx/ ./nginx-backup/
```

### procy-sshfs {#procy-sshfs}

Monta localmente una carpeta de un dispositivo con SSHFS:

```text
procy-sshfs client-01:/home/admin /mnt/client-01
```

### procy mount {#procy-mount}

{{< hint type=note >}}
Esto es una beta, desde procy-cli 1.4.0. Guarda una copia de seguridad de los archivos importantes.
{{< /hint >}}

[Conecta una carpeta de un dispositivo](/docs/remote-access/drives/), o un recurso compartido de su red, como una unidad de este equipo. Esto
no usa SSH en tu equipo, y un dispositivo Windows tampoco lo necesita.

```bash
procy mount web-01:/var/www ~/www               # una carpeta de un dispositivo
procy mount web-01://nas/projects ~/projects    # un recurso compartido al que llega el dispositivo
procy mount 'office-pc:C:\Data' ~/data          # una carpeta de un dispositivo Windows
procy mounts                                    # tus unidades y lo que aún no está guardado
procy mount                                     # lo mismo, y cómo montar el almacenamiento compartido si puedes
procy unmount ~/www
```

| Opción | Qué hace |
| --- | --- |
| `--as 'DOMAIN\user'` | inicia sesión con esta cuenta: con su contraseña guardada en Procy, o se te pide |
| `--read-only` | no cambia nada en el dispositivo |
| `--at-login` | vuelve a conectar la unidad cada vez que inicias sesión en este equipo |
| `procy unmount --now` | no espera a los archivos que aún no se han guardado; se envían cuando vuelves a conectar la unidad |
| `procy unmount --forget` | también termina `--at-login` y elimina lo que se guarda para la unidad en este equipo |
| `procy unmount --all` | desconecta todas tus unidades |

`--forget` también elimina los archivos que aún no se han guardado, si añades `--now` o la unidad no está conectada.

**En Linux** necesitas FUSE 3 (el paquete `fuse3`), en amd64 o arm64. La primera vez, el comando descarga el programa
`procy-drive` de la [versión](https://github.com/pohcee/procy-cli/releases) correspondiente y lo comprueba.

**En Windows** no necesitas Bash ni los demás comandos. Ejecuta esto en PowerShell. Instala `procy.exe` y el controlador
de unidades [WinFsp](https://winfsp.dev), para lo cual Windows pide un administrador:

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Después inicia sesión en tu servidor y conecta una unidad a una letra:

```shell
procy login --host procy.sh
procy mount office-pc:C:/ P:
```

Un dispositivo con `accept_from_server = false` no admite unidades. `procy mount` muestra entonces «NAME doesn't accept connections
made by the Procy server (its [connections] accept_from_server setting).», y en Linux y macOS
«Use procy sshfs DEVICE instead.», y se detiene con el código de salida 2.

### procy mount shared {#procy-mount-shared}

{{< hint type=note >}}
Es una beta, desde procy-cli 1.16.0. Necesita un servidor con almacenamiento compartido (0.45.0 o posterior).
{{< /hint >}}

Abre el [almacenamiento compartido](/docs/remote-access/shared-storage/) de tu organización como unidad de este
ordenador. Un administrador lo activa y da acceso a los grupos de usuarios en el sitio web (**Ajustes → Almacenamiento
en la nube → Almacenamiento compartido**).

```shell
procy mount shared S:                     # Windows: una letra de unidad
procy mount shared ~/shared               # Linux: una carpeta vacía
procy mount shared S: --read-only
procy mount shared S: --cache-size 20GB   # cuánto de lo que solo se leyó se guarda aquí (10 GiB por defecto)
procy unmount shared
```

Los archivos van directamente entre este ordenador y Google; el servidor solo da acceso, durante 15 minutos cada vez, a
las carpetas que pueden usar tus grupos de usuarios. Las carpetas que solo puedes leer son de solo lectura en la unidad,
y las carpetas que no puedes ver no aparecen. `--at-login` la vuelve a montar en cada inicio de sesión, como las demás
unidades. `--as` no sirve para el almacenamiento compartido: usa tu inicio de sesión de Procy. Como `procy mount`,
funciona en Linux (amd64 y arm64) y Windows.

| Mensaje | Qué significa |
| --- | --- |
| «shared storage isn't turned on in this organization» | un administrador lo activa en el sitio web |
| «you have no access to shared storage» | ninguna regla da acceso a uno de tus grupos de usuarios |
| un programa no puede guardar: solo lectura | solo puedes leer esta carpeta. `procy mounts` muestra los guardados pendientes de entonces con «Read only: …» |
| un programa no puede guardar: disco lleno | el almacenamiento de Procy está lleno. Lo pendiente se queda aquí (`procy mounts`) y sube después |
| «Shared storage can't be used: …» | el almacenamiento compartido se desactivó, o ahora no se puede usar su lugar |
| «An administrator ended this session of shared storage.» | la unidad se desconectó en el sitio web. Lo no guardado se queda en este ordenador |
| «An administrator moved shared storage to another place.» | vuelve a montarlo: `procy mount shared` |
| «this Procy server has no shared storage» | el servidor es anterior a la 0.45.0 |

### procy storage {#procy-storage}

{{< hint type=note >}}
Es una beta, desde procy-cli 1.15.0. Necesita un servidor con almacenamiento en la nube (0.44.0 o posterior).
{{< /hint >}}

Consulta y ejecuta el [almacenamiento en la nube](/docs/remote-access/cloud-storage/) de tu organización: copias de carpetas de
dispositivos a buckets de Google Cloud Storage, y unidades en la nube. Se configuran en el sitio web; estos comandos las muestran e
inician, pausan y reanudan copias.

```shell
procy storage locations          # las ubicaciones de almacenamiento (buckets) y cómo acceden a ellas los dispositivos
procy storage list               # cada copia y unidad en la nube, con su estado
procy storage list file-server   # las de un dispositivo
procy storage run COPY           # inicia una copia ahora, no en su próxima comprobación
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # deja seguir una copia retenida que eliminaría muchos archivos
```

`COPY` es el id que muestra `procy storage list`. `--json` imprime lo que respondió el servidor. Ejecutar, pausar, reanudar y
continuar copias es cosa de los administradores. Con un servidor sin almacenamiento en la nube, los comandos lo indican.

`procy storage drive` y `procy storage capabilities` son para el cliente de Procy de un dispositivo, que los usa para ejecutar las
unidades en la nube. No son para personas.

### procy operator {#procy-operator}

Para los operadores de la plataforma, los administradores de la organización `_system`: las [funciones que activan los
operadores](/docs/self-hosting/multi-tenancy/#operator-enabled-features) para cada organización, y las solicitudes de
las organizaciones. Desde procy-cli 1.16.0, con un servidor 0.45.0 o posterior.

```shell
procy operator org show ORG                                # las funciones y solicitudes abiertas de una organización
procy operator org set ORG procy-storage on --limit 50GB   # almacenamiento de Procy, con su límite de tamaño
procy operator org set ORG desktop-recordings off
procy operator requests                                    # las solicitudes abiertas de todas las organizaciones
procy operator requests --decline ID --answer "TEXT"       # los administradores reciben la respuesta por correo
```

`ORG` es el id o el nombre de una organización. Activar una función también cierra su solicitud abierta. Sin `--limit`,
la organización mantiene su límite, o el predeterminado del servidor. Desactivar el almacenamiento de Procy detiene su
acceso de inmediato, y sus archivos se eliminan a los 30 días salvo que se vuelva a activar antes. `--json` muestra lo
que respondió el servidor. Cualquier otra persona recibe «Only Procy's operators (administrators of the organization
_system) may do this.»

### procy direct {#procy-direct}

Para administradores: [conexiones directas](/docs/devices/direct-connections/).

```text
procy direct                                      # lo que está configurado para la organización
procy direct path direct-first                    # cómo se conecta procy salvo que un comando diga otra cosa
procy direct key add 2026-a public.pem            # la clave con la que firma tu aplicación web
procy direct page add https://app.example.com     # sus páginas
procy direct tunnel DEVICE 8090                   # deja que las páginas lleguen a este único puerto del dispositivo
procy direct tunnel DEVICE 8090 --path direct     # lo mismo, pero nunca por el servidor de Procy
procy direct port DEVICE 7651                     # un puerto UDP que el router del sitio reenvía al dispositivo
procy direct check DEVICE                         # si las conexiones directas pueden funcionar allí
```

`procy direct --help` enumera todos los comandos. `--json` muestra lo que respondió el servidor.

### procy-tunnel {#procy-tunnel}

Abre (o reutiliza) un túnel y muestra cómo llegar a él, para usarlo en tus propios scripts. Para llegar a un puerto sin abrir uno en
el servidor, usa en su lugar [`procy forward`](#procy-forward). El segundo argumento es el puerto del
dispositivo (por defecto `22`):

```text
$ procy-tunnel client-01
admin|usc1-1.connect.procy.sh|20417
$ procy-tunnel client-01 3389
|usc1-1.connect.procy.sh|20533
```

La salida es `<ssh-user>|<host>|<port>`; para un escritorio remoto (puerto 3389) no hace falta nombre de usuario SSH y queda vacío.
Indica un tercer argumento para reenviar a través del dispositivo a otro host de su red; la salida es entonces
`<host>|<port>` y el túnel se cierra tras 60 minutos de inactividad:

```text
$ procy-tunnel client-01 80 192.168.1.50
usc1-1.connect.procy.sh|20871
```

Un túnel es un puerto público, así que necesita que los [puertos públicos](/docs/hosted/organizations/#public-ports) de tu organización
lo permitan. Cuando no es así, `procy tunnel` explica el motivo en la
salida de error estándar y se detiene con el código de salida 2:

* **Puertos públicos desactivados:** «Public ports are off in your organization. Use procy forward DEVICE PORT instead.» Para SSH y
  escritorio remoto añade «(procy ssh DEVICE / procy rdp DEVICE connect without a port.)»
* **Se exige una lista de IP, o la indicada es demasiado amplia:** el mensaje del servidor, como «This organization allows public
  ports only with an IP list. Add the addresses that may connect.»

### procy-metadata {#procy-metadata}

Muestra todas las entradas del [almacén seguro](/docs/automation/vault/) de un dispositivo como un único objeto JSON:

```text
$ procy-metadata client-01
{
  "ssh-user": "admin"
}
```

### procy credentials {#procy-credentials}

Enumera las credenciales guardadas de un dispositivo, sin contraseñas ni claves. `--json` las muestra en JSON:

```shell
procy credentials client-01
```

## Solución de problemas {#troubleshooting}

* **Authentication failed (HTTP 401):** comprueba `PROCY_CREDENTIALS` (nombre de usuario y token). Los comandos se detienen en el
  primer `401`, porque los fallos repetidos provocan un bloqueo temporal.
* **Rate limited (HTTP 429):** demasiados intentos fallidos; espera antes de volver a intentarlo.
* **Unable to find exact match for client:** el nombre no coincide con ningún dispositivo, o coincide con varios. Compruébalo con `procy-clients`.
* **Client is not connected:** el dispositivo está sin conexión.
* **Un proxy o inspección de TLS:** define `HTTPS_PROXY`, y `PROCY_CA_FILE` para un proxy con su propio certificado; consulta
  [proxies](/docs/remote-access/connecting-with-procy/#proxies).
* **No hay nombre de usuario SSH para el dispositivo:** añade una credencial SSH, o en Windows una RDP, en la pestaña **Ajustes → Credenciales y metadatos** del dispositivo.
