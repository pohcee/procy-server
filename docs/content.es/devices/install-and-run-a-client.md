---
title: "Añadir un dispositivo: instalar el cliente de Procy"
weight: 10
slug: install-and-run-a-client
source_hash: f4bd826a95c2ea743ad085824be75d37e4df83397bb7639c96fb486a3668798f
---
{{< toc >}}

Un dispositivo se une a Procy cuando el cliente de Procy (`rport`) se ejecuta en él y se conecta a tu servidor. Esta página muestra cómo
instalar el cliente: con el instalador de una línea de la interfaz web en Linux y Windows, o a mano en macOS
y otros sistemas. Se aplica a Procy alojado y a los servidores autoalojados.

## Con el instalador (Linux y Windows) {#with-the-installer-linux-and-windows}

La interfaz web crea las credenciales del dispositivo y te da un comando de una línea que instala y configura el
cliente. Esto se llama [emparejamiento](/docs/devices/client-pairing/). En Procy alojado funciona sin más. En un
servidor autoalojado, [activa el emparejamiento](/docs/devices/client-pairing/#enable-pairing-self-hosted) primero.

1. Abre **Dispositivos** y elige **Añadir dispositivo**.
2. Escribe un **ID** para el dispositivo, o conserva el generado, y una **Contraseña** de al menos 12 caracteres (letras,
   dígitos y `_ + - . :`), y confirma.
3. En el diálogo **Instalar cliente**, elige la URL de conexión que debe usar el dispositivo. En Procy alojado, deja
   `https://connect.procy.sh`.
4. Elige las [opciones del instalador](#installer-options).
5. Copia el comando para el sistema del dispositivo y ejecútalo en el dispositivo.

En Linux, como root o con `sudo`:

```shell
curl -fsSL https://procy.sh/pairing/<code> -o rport-installer.sh && sudo sh rport-installer.sh -x -r
```

En Windows, en PowerShell como administrador:

```powershell
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$url="https://procy.sh/pairing/<code>"
try {
  Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile "rport-installer.ps1"
} catch {
  Write-Warning "Download failed: $_"
  Remove-Item rport-installer.ps1 -ErrorAction SilentlyContinue
}
powershell -ExecutionPolicy Bypass -File .\rport-installer.ps1 -x -r
```

El instalador comprueba que el dispositivo puede llegar al servidor, descarga y comprueba el cliente, escribe su configuración,
lo instala como servicio y lo inicia. Los problemas de conexión y los errores temporales del servidor se reintentan durante un breve
tiempo; si el servidor sigue inaccesible, el instalador se detiene y lo indica. Unos
segundos después, el dispositivo aparece en la página **Dispositivos**.

El comando contiene un código que funciona una sola vez y caduca al cabo de una hora. Si falla la descarga del instalador (por
ejemplo, con «error: 404» para un código usado o caducado), no se ejecuta nada. Para obtener un código nuevo, abre **Ajustes → Credenciales
de dispositivo**, busca el ID del dispositivo y elige **Instalar cliente** en su menú de acciones.

En Procy alojado, y en cualquier servidor con Postgres, la contraseña solo se guarda como hash, así que no se puede volver a mostrar una vez
cerrado el diálogo **Añadir dispositivo**. **Instalar cliente** ofrece entonces **Generar una contraseña nueva**: sustituye la
contraseña de la credencial por una nueva, la muestra una vez y crea con ella el comando de instalación. Un dispositivo que ya
usa la contraseña antigua sigue conectado hasta su siguiente inicio de sesión (una reconexión o un reinicio), y después deja de conectarse hasta que
reinstales el cliente con el nuevo comando o pongas la nueva contraseña en su ajuste `auth`. La
[API](/docs/self-hosting/client-authentication/#manage-credentials-through-the-api) hace lo mismo con
`POST /clients-auth/{id}/password`.

{{< hint type=note >}}
Cada conjunto de credenciales está pensado para un solo dispositivo. Para añadir otro dispositivo, vuelve a elegir **Añadir dispositivo**.
{{< /hint >}}

### Opciones del instalador {#installer-options}

| Opción | Parámetro | Qué hace |
| --- | --- | --- |
| Activar scripts y comandos remotos | `-x` | Permite a Procy ejecutar cualquier [comando o script](/docs/automation/command-execution/) en el dispositivo. Sin ella, los comandos remotos están desactivados. |
| Dar permisos de sudo a scripts y comandos remotos | `-s` | Solo Linux. Permite al usuario del cliente ejecutar cualquier cosa con `sudo` (`/etc/sudoers.d/rport-all-cmd`). |
| Activar la transferencia de archivos | `-r` | Te permite [enviar archivos](/docs/automation/file-reception/) al dispositivo. |
| Activar permisos de sudo para la transferencia de archivos | `-b` | Solo Linux. Permite escribir los archivos recibidos en cualquier lugar. Requiere `-r`. |
| Instalar Tacoscript junto con el cliente Procy | `-i` | Instala también Tacoscript, un intérprete de scripts. |

{{< hint type=note >}}
En Linux, el instalador ignora actualmente `-r` y `-b`: la recepción de archivos está activada, sin permisos de sudo, tras cualquier instalación.
El [script de actualización](/docs/devices/client-pairing/#updating-clients) aplica ambos parámetros. En Windows, la recepción de archivos
solo está activada con `-r`.
{{< /hint >}}

El instalador de Linux también acepta `-g <tag>` (añadir una etiqueta), `-a <user>` (ejecutar el cliente con un usuario distinto de `rport`),
`-l` (SELinux), `-d` (un ID aleatorio en lugar de `/etc/machine-id`) y `-u` (desinstalar). Ejecuta `sh rport-installer.sh -h`
para ver la lista completa.

### Qué configura el instalador {#what-the-installer-sets-up}

| | Linux | Windows |
| --- | --- | --- |
| Programa | `/usr/local/bin/rport` | `C:\Program Files\rport\rport.exe` |
| Configuración | `/etc/rport/rport.conf` | `C:\Program Files\rport\rport.conf` |
| Registro | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| Servicio | `rport` (systemd u OpenRC) | `rport` |
| Se ejecuta como | el usuario `rport` | Local System |
| [`procy`](/docs/devices/procy-on-a-device/) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`, en el `PATH` del sistema |
| Sus ajustes | `/etc/rport/procy.json` | `C:\Program Files\rport\procy.json` |

Los instaladores de las versiones del cliente que incluyen `procy` también lo colocan junto al cliente, para que puedas comprobar, reiniciar y
actualizar el cliente en el dispositivo con `procy service` (consulta [procy en un dispositivo](/docs/devices/procy-on-a-device/)).
`procy.json` contiene la dirección de emparejamiento que usa `procy service update`, y ninguna credencial. Si `/usr/local/bin/procy`
ya es otro programa, el instalador no lo toca y lo indica. Instalar `procy` de esta forma no inicia la sesión de
nadie.

También escribe un [archivo de atributos](/docs/devices/attributes/) con la ciudad y el país del dispositivo como rótulos y, en
Debian, Ubuntu y SUSE, las reglas de sudo que el cliente necesita para leer el [estado de actualizaciones](/docs/devices/supervising-update-status/).

Para mantener los clientes al día, consulta [Actualizar los clientes](/docs/devices/client-pairing/#updating-clients).

## A mano (macOS y otros sistemas) {#by-hand-macos-and-other-systems}

El instalador cubre Linux y Windows. En macOS, FreeBSD o un sistema sin instalador, instala el cliente
a mano. Necesitas:

- la **URL de conexión**: `https://connect.procy.sh` en Procy alojado, o el `[server] url` de tu servidor;
- la **huella** del servidor, que se muestra en **Ajustes → Información del servidor**;
- un **ID de cliente y una contraseña**: créalos en **Ajustes → Credenciales de dispositivo** con **Añadir credencial**.

Los paquetes del cliente para todos los sistemas están en la [página de versiones](https://github.com/pohcee/procy-server/releases/latest).

### macOS {#macos}

Descarga el cliente y crea sus directorios:

```shell
VERSION=$(curl -fsSL https://api.github.com/repos/pohcee/procy-server/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
curl -L -o rport-mac.tar.gz \
  "https://github.com/pohcee/procy-server/releases/download/${VERSION}/rport_${VERSION}_darwin_$(uname -m).tar.gz"
test -e /usr/local/bin/ || sudo mkdir /usr/local/bin
sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ rport
rport --version
tar tzf rport-mac.tar.gz | grep -qx procy && sudo tar xzf rport-mac.tar.gz -C /usr/local/bin/ procy
sudo mkdir -p /etc/rport /private/var/log/rport /private/var/lib/rport
sudo tar xzf rport-mac.tar.gz -C /etc/rport rport.example.conf
sudo mv /etc/rport/rport.example.conf /etc/rport/rport.conf
```

Define el servidor, las credenciales y la huella en la configuración:

```shell
CONNECT_URL="https://connect.procy.sh"
FINGERPRINT="<FINGERPRINT>"
CLIENT_ID="<CLIENT_ID>"
PASSWORD="<CLIENT_PASSWORD>"
CONFIG_FILE=/etc/rport/rport.conf
sudo sed -i '' "s|#*server = .*|server = \"${CONNECT_URL}\"|g" "$CONFIG_FILE"
sudo sed -i '' "s/#*auth = .*/auth = \"${CLIENT_ID}:${PASSWORD}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*fingerprint = .*/fingerprint = \"${FINGERPRINT}\"/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = .*C.*Program Files.*/""/g" "$CONFIG_FILE"
sudo sed -i '' "s/#*log_file = /log_file = /g" "$CONFIG_FILE"
```

Pruébalo primero en primer plano:

```shell
sudo rport -c /etc/rport/rport.conf
```

No muestra nada cuando funciona, y el dispositivo aparece en la interfaz web. Detenlo con Ctrl+C.

El cliente debe ejecutarse con su propio usuario, no como root ni como el usuario integrado `daemon`. Crea un usuario del sistema
`rport`:

```shell
cat <<"EOF" | sudo bash
set -e
username="rport"
if id ${username} >/dev/null 2>&1; then echo "User ${username} exists"; exit 0; fi
for (( uid = 500;; --uid )); do
  if ! id -u $uid &>/dev/null && ! dscl /Local/Default -ls Groups gid | grep -q [^0-9]$uid\$; then
    dscl /Local/Default -create Groups/_$username
    dscl /Local/Default -create Groups/_$username Password \*
    dscl /Local/Default -create Groups/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Groups/_$username RealName "Procy client"
    dscl /Local/Default -create Groups/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username
    dscl /Local/Default -create Users/_$username NFSHomeDirectory /private/var/lib/rport
    dscl /Local/Default -create Users/_$username Password \*
    dscl /Local/Default -create Users/_$username PrimaryGroupID $uid
    dscl /Local/Default -create Users/_$username RealName "Procy client"
    dscl /Local/Default -create Users/_$username RecordName _$username $username
    dscl /Local/Default -create Users/_$username UniqueID $uid
    dscl /Local/Default -create Users/_$username UserShell /bin/sh
    dscl /Local/Default -delete /Users/_$username AuthenticationAuthority
    dscl /Local/Default -delete /Users/_$username PasswordPolicyOptions
    break
  fi
done
chown rport /private/var/log/rport /private/var/lib/rport
EOF
```

Instala e inicia el servicio con `procy`, que primero comprueba que `rport.conf` tiene un servidor y credenciales:

```shell
procy service install --config /etc/rport/rport.conf
procy service status
```

Las versiones anteriores a la llegada de `procy` no incluyen `procy` en el archivo. En ese caso, instala e inicia el servicio con el propio
`rport`:

```shell
sudo rport --service install --service-user rport -c /etc/rport/rport.conf
sudo rport --service start
sudo launchctl list | grep "rport$"
```

La primera columna muestra el ID del proceso cuando el cliente está en marcha, por ejemplo `9942 0 rport`. Un `-` en su lugar significa que el
servicio está instalado, pero el cliente no puede arrancar. La causa habitual es que el usuario `rport` no puede escribir en el directorio
de registro. Para ver el error, define `StandardOutPath` y `StandardErrorPath` en `/Library/LaunchDaemons/rport.plist` con
archivos dentro de `/tmp` y vuelve a cargarlo:

```shell
sudo launchctl unload /Library/LaunchDaemons/rport.plist
sudo launchctl load /Library/LaunchDaemons/rport.plist
sudo launchctl start rport
```

El servicio se inicia con el arranque del sistema. `procy service restart` y `procy service logs` reinician el cliente y muestran su
registro. macOS aún no tiene script de actualización: para actualizar el cliente, sustituye `rport` (y `procy`) por los archivos de un
archivo comprimido más reciente y reinicia el servicio.

### Otros sistemas {#other-systems}

En otros sistemas, descarga el archivo comprimido para tu sistema y arquitectura de la
[página de versiones](https://github.com/pohcee/procy-server/releases/latest), copia `rport` a un directorio del PATH y
parte del `rport.example.conf` incluido: define `server`, `auth` y `fingerprint` en la sección `[client]`.
Si el archivo comprimido incluye `procy` (en FreeBSD, por ejemplo), cópialo junto a `rport`, crea un usuario del sistema `rport` y ejecuta
`procy service install --config <config file>`: registra el servicio, que se ejecuta como el usuario `rport`, y
lo inicia. Sin `procy`, `rport --service install -c <config file>` lo registra como servicio cuando el sistema
lo admite.

## Qué acepta el dispositivo {#what-the-device-accepts}

De forma predeterminada, un dispositivo acepta todas las conexiones que Procy puede establecer con él. La sección `[connections]` de su `rport.conf`
puede rechazar dos tipos:

```toml
[connections]
  ## Conexiones que establece el propio servidor de Procy: terminal, escritorio, archivos y páginas web del sitio web, unidades
  ## (procy mount), puertos públicos y versiones antiguas de procy. Estas se pueden leer en el servidor.
  #accept_from_server = true
  ## Personas que usan procy en su propio equipo. Sus conexiones están cifradas hasta este dispositivo.
  #accept_people = true
```

Reinicia el cliente después de un cambio.

**`accept_from_server = false`** rechaza lo que hace el propio servidor de Procy: el terminal, el escritorio
remoto y los archivos del sitio web, las [unidades](/docs/remote-access/drives/), los [túneles de puerto](/docs/remote-access/managing-tunnels/),
incluidos los `remotes` propios del dispositivo, y las conexiones de `procy` que no estarían cifradas hasta el dispositivo. Las personas siguen
conectándose con `procy ssh`, `procy rdp` y `procy forward`, cifrado desde su equipo hasta el dispositivo.

**`accept_people = false`** rechaza [`procy`](/docs/remote-access/connecting-with-procy/) en los equipos de las personas:
`forward`, `connect`, `ssh`, `scp`, `rsync`, `sshfs` y `rdp`, también en scripts con un token de API. El sitio web, las unidades
y los túneles siguen funcionando, salvo que `accept_from_server` también sea `false`.

- **Los comandos, los scripts y la recepción de archivos no se ven afectados.** Son la forma de gestionar el dispositivo, no conexiones con
  él, y tienen sus propios ajustes.
- **`tunnel_allowed` se aplica a ambos**, como antes: lo que se acepta solo puede llegar a los destinos que enumera.
- **Los `remotes` propios del dispositivo necesitan `accept_from_server`.** Con `accept_from_server = false`, el cliente los ignora,
  registra `remotes are ignored: [connections] accept_from_server = false` y se conecta sin ellos.
- **El dispositivo lo hace cumplir.** Rechaza una conexión que no acepta, haga lo que haga el servidor. El servidor
  también conoce los ajustes y rechaza la conexión de antemano, con un mensaje que indica qué funciona en su lugar.

La página del dispositivo muestra lo que acepta: «Acepta conexiones de»: «El servidor de Procy» y «Personas con procy», cada uno con
sí o no. Los clientes más antiguos no tienen estos ajustes y aceptan ambos; su página no muestra nada.

Cuando un dispositivo no acepta al servidor, el sitio web indica «NAME no acepta conexiones hechas por el servidor de Procy,
así que el sitio web no puede abrir allí un terminal, un escritorio ni archivos. Desde tu equipo: …» con la forma de entrar: `procy ssh NAME`,
o `procy rdp NAME` para un dispositivo Windows. Nada en Windows necesita SSH.

**Para dejar fuera a un servidor de Procy bajo el control de otra persona**, pon ambos a `false`. De lo contrario, un servidor podría avalar la
clave de una persona elegida por él. Todavía no existe una lista de claves de personas que el dispositivo acepte diga lo que diga el servidor
(`people_keys`). Con ambos a `false`, solo quedan los comandos, los scripts y la recepción de archivos.

### Conexiones que sobreviven a una interrupción {#connections-that-survive-a-break}

La conexión `procy` de una persona (`ssh`, `scp`, `rsync`, `rdp`, `forward`) continúa después de una breve interrupción de su camino: un
reinicio o una actualización del servidor de Procy, o un cambio de red en cualquiera de los dos lados. La aplicación ve una pausa y después
continúa; no se pierde ni se repite nada. Mientras tanto, el dispositivo mantiene abierta su conexión con el servicio (sshd, RDP, …).
Tres ajustes de `[connections]` lo controlan:

```toml
[connections]
  #resume = true
  #resume_hold = '90s'
  #resume_memory = '64MiB'
```

- **`resume`** lo desactiva con `false`. Las conexiones terminan entonces con una interrupción, como antes.
- **`resume_hold`** es cuánto tiempo mantiene el dispositivo una conexión cuyo camino se ha roto, de `10s` a `10m`. Pasado ese tiempo,
  cierra la conexión con el servicio.
- **`resume_memory`** es la memoria máxima para los datos de todas estas conexiones, de `1MiB` a `4GiB`. Por encima de ella, las conexiones
  nuevas siguen funcionando, pero terminan con la siguiente interrupción. Un dispositivo pequeño puede usar `'8MiB'`.

Un valor que no se puede usar no detiene el cliente: registra el error y usa el valor predeterminado. Reinicia el cliente después de
un cambio.

Mientras hay una conexión así abierta, el dispositivo comprueba su conexión con el servidor cada 5 segundos y la da por perdida
tras 20 segundos sin recibir nada. Mientras mantiene una conexión cuyo camino se ha roto, se vuelve a conectar en 5
segundos. Una conexión que mantiene se cierra en unos 15 segundos cuando la persona ha perdido el acceso al dispositivo. Si la
persona cerró sesión durante la interrupción, nadie puede continuarla, y se cierra al final de su tiempo de espera.

Lo que no puede hacer: un reinicio del cliente, o del `procy` de la persona, termina las conexiones, como antes. Requiere un
cliente, un servidor y un `procy` que lo admitan; con uno más antiguo, las conexiones funcionan como antes.

## Comprobar la conexión {#check-the-connection}

Si el dispositivo no aparece:

- Consulta el registro del cliente (ver la tabla anterior).
- Comprueba que el dispositivo puede llegar al servidor. Para Procy alojado, consulta
  [Requisitos de red](/docs/hosted/network-requirements/#checking-from-a-device).
- Comprueba que las credenciales siguen existiendo en **Ajustes → Credenciales de dispositivo** y que ningún otro dispositivo las usa.

## Quitar un dispositivo {#remove-a-device}

1. En el dispositivo, desinstala el cliente: ejecuta `procy service uninstall` (en Windows pide derechos de
   administrador), o en Linux el instalador con `-u`; en otros sistemas sin `procy`, ejecuta
   `rport --service uninstall` y elimina los archivos. El inicio de sesión de `procy` de una persona en el dispositivo se mantiene.
2. En la interfaz web, elimina el dispositivo y sus credenciales en **Ajustes → Credenciales de dispositivo**. Un dispositivo cuyas
   credenciales siguen existiendo puede volver a conectarse.
