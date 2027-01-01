---
title: "Conectarse con procy"
weight: 9
slug: connecting-with-procy
source_hash: 212a00994d2642fe41a39831ddeb4a0ba19bc4cbdd61aac0f6bdb8eb599cb69d
---
{{< toc >}}

El comando `procy` conecta tu equipo con un servicio de un dispositivo (SSH, escritorio remoto, una página web, una base
de datos, cualquier puerto TCP) a través de tu inicio de sesión. Para ello no se abre ningún puerto en el servidor de
Procy, y tu equipo solo necesita HTTPS saliente (puerto 443) hacia tu servidor de Procy. Funciona con Procy alojado y
con servidores autoalojados, en Linux, macOS y Windows.

```shell
procy ssh web-01                    # una sesión SSH
procy rdp office-pc                 # tu aplicación de escritorio remoto
procy forward erp-gateway 11112     # un puerto del dispositivo en localhost:11112
```

## Instalación {#install}

En Linux, y en macOS desde Terminal (vuelve a ejecutarlo para actualizar):

```bash
curl -fsSL https://procy.sh/install-cli | bash
```

En macOS el instalador no puede añadir por ti los programas que falten; si menciona alguno, como `jq`, instálalo (por
ejemplo con Homebrew) y vuelve a ejecutar el instalador.

En Windows, en PowerShell (vuelve a ejecutarlo para actualizar):

```powershell
irm https://procy.sh/install-cli.ps1 | iex
```

Después inicia sesión, con el nombre de tu propio servidor si lo alojas tú:

```shell
procy login --host procy.sh
```

Las conexiones las establece un pequeño programa que viene con procy-cli: `procy.exe` en Windows, y en Linux y macOS
`procy-drive`, que `procy` descarga la primera vez desde la [versión
publicada](https://github.com/pohcee/procy-cli/releases) que le corresponde y verifica. Funciona en Linux (64 y 32 bits,
Intel y ARM), macOS (Intel y Apple silicon) y Windows. Consulta [procy-cli](/docs/api-and-cli/cli/) para ver todos los
comandos.

Necesitas el permiso de **túneles** y acceso al dispositivo, igual que para los túneles en la interfaz web.

`procy` es para personas. Para una máquina que no puede ejecutarlo ni iniciar sesión, como un terminal de almacén, usa
un [túnel entre dispositivos](/docs/remote-access/tunnels-between-devices/) (beta).

## Reenviar un puerto {#forward-a-port}

```shell
procy forward erp-gateway 11112
procy forward --local 8443 web-01 443
procy forward web-01 192.168.1.50:80
```

`procy forward DEVICE [HOST:]PORT` escucha en tu equipo, solo en `localhost` (`127.0.0.1` y `::1`), y pasa al
dispositivo cada conexión a ese puerto. Indica un host para llegar a otra máquina de la red del dispositivo; sin él, el
destino es el propio dispositivo. Muestra:

```text
Connected to erp-gateway as jason. Encrypted from this computer to erp-gateway.
localhost:11112 → erp-gateway 127.0.0.1:11112        Ctrl+C to stop
```

* El puerto local es el mismo que el del dispositivo, salvo que indiques otro con `--local`. Si está en uso, `procy` lo
  dice y se detiene; nunca elige otro puerto por su cuenta.
* Funciona hasta que pulsas Ctrl+C. No hay límite de inactividad. Se detiene cuando cierras sesión, pierdes el acceso al
  dispositivo, o el dispositivo o su configuración rechazan la conexión. Cuando el servidor o el dispositivo no están
  disponibles un momento, sigue escuchando (consulta [más abajo](#when-the-server-or-the-device-is-away-for-a-moment)).
* Apunta tu programa a `localhost:11112`.

## SSH, archivos y escritorio remoto {#ssh-files-and-remote-desktop}

Estos comandos usan la misma conexión y no necesitan ningún puerto en el servidor:

```shell
procy ssh web-01
procy ssh web-01 "uptime"
procy scp ./backup.tar web-01:/tmp/
procy rsync ./site/ web-01:/var/www/site/
procy sshfs web-01:/home/admin ~/web-01
procy rdp office-pc
```

`procy rdp` escucha en un puerto local libre, abre en él tu aplicación de escritorio remoto y se detiene cuando cierras la aplicación.

**En Windows**, `procy rdp`, `procy forward` y `procy clients` no necesitan nada más: no hace falta SSH ni en tu equipo
ni en el dispositivo. Solo `procy ssh` y `procy scp` usan el cliente OpenSSH de Windows; si no está instalado, indican
cómo añadirlo (Configuración → Sistema → Características opcionales → Cliente OpenSSH).

`procy rsync` y `procy sshfs` están disponibles en Linux y macOS.

## Directamente al dispositivo {#straight-to-the-device}

Normalmente los datos pasan por el servidor de Procy, cifrados hasta el dispositivo. También pueden ir directamente de tu equipo
al dispositivo, sin el servidor en medio, cifrados con las mismas claves. Entonces no
cuentan como tráfico de tu organización:

```shell
procy scp --path direct-first backup.tar web-01:/srv/
procy --path direct forward web-01 8443
export PROCY_PATH=direct-first
```

| `--path` | Qué hace |
| --- | --- |
| `relay` | A través del servidor de Procy. |
| `direct-first` | Directamente donde las redes lo permiten; si no, a través del servidor. |
| `direct` | Solo directamente. Si no es posible, `procy` se detiene con el código de salida 5 tras 15 segundos como máximo. |

* Con `direct-first`, la primera conexión espera hasta 4 segundos a la vía directa, o un segundo si
  últimamente no se llegó al dispositivo directamente. Tras un fallo, las conexiones a ese
  dispositivo pasan por el servidor durante 2 minutos sin intentarlo.
* Funciona con `ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` y `connect`. Pon `--path` el primero entre las opciones, o
  antes del comando. `PROCY_PATH` lo define para todos los comandos.
* Sin ninguno de los dos, se aplica lo que eligió tu organización: **Ajustes → Organización → Conexiones directas →
  Conexiones de las personas**, o `procy direct path` para los administradores. Es `relay` salvo que un administrador lo haya
  cambiado. Es un valor predeterminado y no una regla: un comando puede elegir otro camino, y un `procy` anterior a 1.17.0 siempre
  pasa por el servidor.
* La primera línea de un comando dice por qué vía fue.
* Necesita `procy` 1.17.0, y la versión 0.52.0 del cliente de Procy del dispositivo y del servidor si lo alojas tú. La conexión
  tiene que ser de las que van cifradas hasta el dispositivo.
* Tu acceso cuenta como siempre: el servidor pone en contacto a los dos extremos, y una conexión directa termina cuando termina
  tu sesión o tu acceso.
* Una conexión directa [continúa tras una interrupción](#connections-that-go-on-after-a-break) como las demás: de nuevo
  directamente o, con `direct-first`, a través del servidor si ya no hay vía directa.
* `procy mount` siempre pasa por el servidor, que inicia sesión en el dispositivo por él.

Lo que deben permitir las redes está en [conexiones directas](/docs/devices/direct-connections/#what-the-network-must-allow).

## Tu propia configuración de SSH {#your-own-ssh-configuration}

`procy connect --stdio DEVICE [HOST:]PORT` conecta su entrada y salida estándar con el puerto del dispositivo. Úsalo
como `ProxyCommand`, por ejemplo en `~/.ssh/config`:

```text
Host web-01.procy
    User admin
    HostKeyAlias procy-web-01
    ProxyCommand procy connect --stdio --scheme ssh -- web-01 22
```

Así, `ssh web-01.procy`, `scp`, `rsync -e ssh`, Git, VS Code Remote y cualquier otro programa que lea este archivo
funcionan a través de Procy. `--scheme` solo sirve para nombrar el servicio en la [actividad de
túneles](/docs/remote-access/tunnel-activity/).

`procy connect --check DEVICE PORT` solo pregunta al servidor si puedes conectarte, y muestra su respuesta en JSON.

`procy connect` termina con uno de estos códigos de salida:

| Código | Significado |
| --- | --- |
| `0` | terminado |
| `1` | un error: la red, un proxy, la sesión ha caducado |
| `2` | el servidor o el dispositivo rechazó la conexión; `procy` no intenta otra vía |
| `3` | el servidor de Procy es demasiado antiguo para esto (consulta [servidores más antiguos](#older-servers-and-devices)) |
| `4` | se indicó `--end-to-end` y la conexión no iría cifrada hasta el dispositivo |
| `5` | se indicó `--path direct` y no hay conexión directa |

`procy ssh`, `scp`, `rsync` y `sshfs` se detienen con los mismos códigos `2`, `4` y `5` cuando no pueden conectarse; en los
demás casos terminan con el código de `ssh`, `scp`, `rsync` o `sshfs`.

## Cuando el servidor o el dispositivo no están disponibles un momento {#when-the-server-or-the-device-is-away-for-a-moment}

El servidor de Procy se reinicia para actualizarse, y los dispositivos se reconectan de vez en cuando. `procy ssh`,
`scp`, `rsync`, `sshfs`, `rdp`, `forward` y `connect --stdio` esperan a que vuelva mientras se conectan, y lo indican en
una línea:

```text
The Procy server is stopping. Trying again for up to 60 s (Ctrl+C to stop).
```

* Esperan hasta 60 segundos, con pausas de 1 a 8 segundos que varían de un equipo a otro, para que los equipos de una
  organización no vuelvan todos a la vez. Solo se reintenta la conexión: nunca se envía nada dos veces.
* No se espera a un dispositivo que lleva más de dos minutos desconectado.
* Los rechazos nunca se reintentan: tu inicio de sesión, tu acceso, las reglas de tu organización, la configuración del
  dispositivo. Esperar nunca rebaja `--end-to-end` ni abre en su lugar un túnel de puerto.
* `PROCY_CONNECT_WAIT=SECONDS` fija la espera, y `PROCY_CONNECT_WAIT=0` la desactiva; `procy connect` y `procy forward`
  también aceptan `--wait SECONDS`. `procy connect --check` responde al instante, salvo que se indique alguno de ellos.

### Conexiones que continúan tras una interrupción {#connections-that-go-on-after-a-break}

Una conexión cifrada desde tu equipo hasta el dispositivo continúa tras una breve interrupción en su camino: un reinicio
o una actualización del servidor de Procy, el balanceador de carga cortando conexiones largas, la red del dispositivo o
la de tu equipo, o tu equipo suspendido un momento. El dispositivo mantiene abierta su conexión con el servicio (sshd,
Escritorio remoto, una base de datos) mientras `procy` se vuelve a conectar por sí solo, a través de cualquier servidor,
y cada extremo envía lo que el otro se perdió. Tu programa ve una pausa, nunca un hueco ni una repetición: el shell es
el mismo y una copia sigue donde estaba.

```text
Connection to web-01 paused (server restarting); continuing…
Connection to web-01 continued after 7 s.
```

* No se muestra nada para una pausa de menos de 3 segundos; con `--quiet` no se dice nada de las pausas.
* Requiere el servidor 0.42.0, el cliente de Procy 0.42.0 en el dispositivo y `procy` 1.13.0, o versiones más recientes.
  Con versiones anteriores, o con un dispositivo que lo tenga desactivado, las conexiones funcionan como antes.
  `PROCY_RESUME=0` lo desactiva en `procy`. `PROCY_CONNECT_WAIT` no le afecta.
* El dispositivo mantiene una conexión en pausa durante 90 segundos, salvo que su configuración indique otra cosa;
  `procy` lo intenta durante ese tiempo y 15 segundos más, de forma escalonada para que muchos equipos no vuelvan a la
  vez.
* Cada nuevo intento se comprueba como una conexión nueva: tu inicio de sesión, tu acceso, que el dispositivo no esté en
  pausa. Un rechazo termina la conexión, y también la termina el servidor si la cierra (un cierre de sesión, la pérdida
  del acceso, el límite de transferencia). El dispositivo debe demostrar la misma clave que antes, y solo tu `procy`
  puede continuarla: necesita la clave de tu equipo y un secreto que el servidor nunca ve. Un intento que se encuentra
  con otra clave no envía nada y cuenta como fallido: los siguientes intentos continúan y, si ninguno funciona a tiempo,
  `procy` indica que la clave no coincidía.
* Si pierdes el acceso mientras la conexión está en pausa, el dispositivo la termina. El servidor de Procy no puede continuarla para nadie.
* Un servidor autoalojado puede desactivar esto con `resume = false` en la sección `[connect]` de `rportd.conf`.
* Ctrl+C, o el final del programa, termina al instante una conexión en pausa; `procy` le pide al dispositivo que cierre
  su lado cuando puede llegar a él; si no, el dispositivo lo cierra al acabar su tiempo de espera.
* Un reinicio del cliente de Procy del dispositivo, o del propio `procy`, termina la conexión: entonces se pierde, como se describe a continuación.

Cuando se pierde una conexión que ya estaba abierta (no pudo continuar, o no es de las que pueden hacerlo):

* `procy ssh` en un terminal, sin comando, se vuelve a conectar, abre un shell nuevo e indica que es nueva. Lo hace como
  máximo tres veces seguidas. Ctrl+C lo detiene.
* `procy ssh` con un comando nunca lo ejecuta por segunda vez. Indica que se perdió la conexión y que el comando puede
  haber terminado o no, y termina con el código de `ssh` (`255`).
* `procy scp` y `procy rsync` vuelven a copiar desde el principio, como máximo tres veces, salvo que uno de los lados
  sea la entrada o la salida estándar, una tubería o un archivo especial.
* `procy forward` y `procy rdp` siguen escuchando. La conexión abierta termina; las nuevas esperan al servidor o al
  dispositivo, y una que esté esperando termina en cuanto su programa la cierra.
* `procy sshfs` se vuelve a conectar por sí solo, y cada nueva conexión espera como se ha descrito.

## Qué significan los mensajes {#what-the-messages-mean}

Al conectarse, `procy` indica por dónde va la conexión. Solo dice lo que es cierto para esa conexión:

* **"Encrypted from this computer to DEVICE."** (Cifrada desde este equipo hasta el dispositivo). El cliente de Procy
  del dispositivo es lo bastante reciente, y la conexión va cifrada desde `procy` en tu equipo hasta el dispositivo. Los
  servidores de Procy retransmiten este tráfico cifrado y no ven su contenido.
* **"Encrypted to Procy, and from Procy to DEVICE."** (Cifrada hasta Procy, y desde Procy hasta el dispositivo). El
  cliente de Procy del dispositivo es más antiguo. La conexión va cifrada desde tu equipo hasta el servidor de Procy y
  desde allí hasta el dispositivo; entre medias, el servidor puede leerla, igual que en un túnel.
* **"Not encrypted between this computer and Procy."** (Sin cifrar entre este equipo y Procy). Aparece en lugar de la
  segunda frase cuando se accede a tu servidor autoalojado por `http://`. Configúralo con `https://`.

El primer caso solo se da con `procy forward`, `procy connect` y los comandos basados en ellos, hacia un dispositivo con
un cliente reciente. No se da en el sitio web (terminal y escritorio remoto en el navegador), las
[unidades](/docs/remote-access/drives/), los túneles de puerto ni los dispositivos con un cliente más antiguo.

La [actividad de túneles](/docs/remote-access/tunnel-activity/) muestra, para cada conexión, quién la abrió y cuál de los dos primeros casos era.

### Solo cifrada hasta el dispositivo {#only-encrypted-to-the-device}

Para rechazar cualquier conexión que no vaya cifrada hasta el dispositivo, añade `--end-to-end`, o define `PROCY_END_TO_END=1` para todos los comandos:

```shell
procy forward --end-to-end erp-gateway 11112
PROCY_END_TO_END=1 procy ssh web-01
```

Entonces `procy` se detiene con el código de salida 4 antes de enviar nada, y nunca recurre a un túnel de puerto.

## Servidores y dispositivos más antiguos {#older-servers-and-devices}

* **Un dispositivo con un cliente de Procy más antiguo** sigue funcionando: la conexión se establece como en un túnel, y
  `procy` indica "Encrypted to Procy, and from Procy to DEVICE." Actualiza el cliente del dispositivo para cambiarlo.
  Igual que con un túnel, cuando tu lado de una conexión así deja de enviar, el dispositivo termina la conexión en ambos
  sentidos: un programa que deja de enviar y luego espera el resto de la respuesta puede no recibirla entera. SSH, `scp`
  y `rsync` no se ven afectados.
* **Mientras se actualizan los servidores de Procy**, una conexión puede ir "Encrypted to Procy, and from Procy to
  DEVICE." durante unos minutos, y `--end-to-end` se detiene con "The Procy server is being updated. Try again in a few
  minutes."
* **Un servidor de Procy más antiguo** no puede conectar a través de tu inicio de sesión. En ese caso `procy forward`,
  `ssh`, `scp`, `rsync`, `sshfs` y `rdp` abren un [túnel bajo demanda](/docs/remote-access/on-demand-tunnels/) abierto
  solo a tu dirección, como hacían antes, y lo indican: "This Procy server can't connect through a sign-in yet; using a
  tunnel." Con `--end-to-end` se detienen. Si tu organización tiene los puertos públicos desactivados, no existe ese
  túnel: se detienen con "This Procy server can't connect through a sign-in, and public ports are off in your
  organization. Ask an administrator."
* **Una conexión rechazada** (sin acceso, el dispositivo está desconectado, `tunnel_allowed` del dispositivo no incluye
  el puerto) nunca se reintenta por otra vía.

## Con los puertos públicos desactivados {#with-public-ports-off}

`procy` no necesita ningún puerto público. Cuando tu organización desactiva los [puertos
públicos](/docs/hosted/organizations/#public-ports), `procy forward`, `connect`, `ssh`, `scp`, `rsync`, `sshfs` y `rdp`
siguen funcionando como antes, al igual que [`procy mount`](/docs/remote-access/drives/) y el sitio web.

Solo `procy tunnel` abre un puerto público. Con los puertos desactivados, se detiene con el código de salida 2 e indica qué usar:

```text
$ procy tunnel web-01 443
Public ports are off in your organization. Use procy forward DEVICE PORT instead.
```

Si la organización exige una lista de IP, o la indicada es demasiado amplia, muestra el mensaje del servidor. UDP
necesita un puerto público: `procy forward` solo transporta TCP.

## Dispositivos que rechazan conexiones {#devices-that-refuse}

Un dispositivo puede rechazar algunas conexiones en su `rport.conf` (consulta [qué acepta el
dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Entonces `procy` se detiene con el
código de salida 2 y el mensaje del servidor, y no intenta ninguna otra vía:

* **Un dispositivo que no acepta el procy de las personas:** "NAME doesn't accept connections from people's procy (its
  [connections] accept_people setting)." Nada de `procy` llega a él. Usa el sitio web, si el dispositivo lo acepta.
* **Un dispositivo que no acepta conexiones establecidas por el servidor** sigue aceptando `procy forward`, `ssh` y
  `rdp`, cifrados desde tu equipo hasta el dispositivo. Se rechaza una conexión que no se pueda cifrar hasta el
  dispositivo.

## Proxies {#proxies}

`procy` llega al servidor a través de un proxy HTTPS si configuras uno:

* `HTTPS_PROXY` (o `HTTP_PROXY`), por ejemplo `http://proxy.example.com:3128`, con `user:password@` si el proxy lo
  requiere. `NO_PROXY` enumera los hosts a los que se llega sin el proxy. Funcionan tanto en mayúsculas como en
  minúsculas.
* En Windows, sin estas variables, se usa el proxy configurado en Opciones de Internet. La configuración automática
  (scripts PAC, WPAD) no es compatible: define `HTTPS_PROXY` en su lugar.
* El proxy debe permitir conexiones WebSocket hacia tu servidor de Procy.
* Un proxy que inspecciona TLS presenta su propio certificado. Añade su certificado de CA al almacén de certificados de
  tu equipo, o apunta `PROCY_CA_FILE` a él (un archivo PEM, con uno o varios certificados).

## Scripts y tokens de API {#scripts-and-api-tokens}

Con un [token de API](/docs/api-and-cli/api-authentication/) en lugar de un inicio de sesión, define `PROCY_HOST` y
`PROCY_CREDENTIALS` como se describe en [procy-cli](/docs/api-and-cli/cli/#with-an-api-token). El token necesita el
ámbito **Lectura + escritura**: los tokens de solo lectura no pueden conectarse.

## Límites {#limits}

* Cada conexión es una conexión HTTPS (un WebSocket) con el servidor. En Procy alojado, el balanceador de carga la
  termina a las 24 horas; `procy forward` sigue escuchando, y la siguiente conexión es una nueva.
* Solo TCP. Para UDP, usa un [túnel de puerto](/docs/remote-access/managing-tunnels/), allí donde tu organización permita puertos públicos.
* Tu equipo necesita el puerto 443 saliente hacia el servidor de Procy, nada más, salvo que los datos vayan
  [directamente al dispositivo](#straight-to-the-device). Consulta los [requisitos de red](/docs/hosted/network-requirements/).
