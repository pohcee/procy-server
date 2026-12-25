---
title: "procy en un dispositivo: gestionar el cliente de Procy"
weight: 25
slug: procy-on-a-device
source_hash: ad645f2b64741c3d4720aa09f6efbee97b152be057b8a5116180e0443a3d8456
---
{{< toc >}}

`procy` es un solo programa para dos tareas. Las personas lo usan para [conectarse a dispositivos](/docs/remote-access/connecting-with-procy/).
En un dispositivo, el mismo `procy` gestiona el cliente de Procy con `procy service`: muestra si el cliente está en marcha, lo inicia
y lo detiene, muestra su registro y lo actualiza. El propio cliente sigue siendo un programa y un servicio aparte, `rport`, con los
mismos archivos que antes.

Los archivos comprimidos del cliente y los instaladores que incluyen `procy` lo colocan junto al cliente:

| | Linux | Windows |
| --- | --- | --- |
| Instalador (emparejamiento) | `/usr/local/bin/procy` | `C:\Program Files\rport\procy.exe`, añadido al `PATH` del sistema |
| Paquete deb o rpm | `/usr/bin/procy` | |
| MSI | | `C:\Program Files\rport\procy.exe`, añadido al `PATH` del sistema |

Una [actualización del cliente](/docs/devices/client-pairing/#updating-clients) instala o actualiza `procy` junto con el
cliente, y revierte ambos a la vez. Un dispositivo instalado antes de que existiera `procy` lo recibe con su siguiente actualización, y
hasta entonces sigue funcionando igual. Si `/usr/local/bin/procy` ya es otro programa, el instalador y la
actualización no lo tocan y lo indican; el cliente se instala o actualiza de todos modos.

En macOS y FreeBSD no hay instalador: el archivo comprimido del cliente trae `procy` junto a `rport`, y copias ambos a mano
(consulta [Añadir un dispositivo](/docs/devices/install-and-run-a-client/#by-hand-macos-and-other-systems)).

Para comprobar si un dispositivo lo tiene, ejecuta `procy service status`. Si no se encuentra `procy`, o no tiene el comando `service`,
el dispositivo aún no lo tiene: [actualiza el cliente](/docs/devices/client-pairing/#updating-clients)
o usa los comandos de [Sin procy](#without-procy).

## Instalar procy no convierte un equipo en dispositivo {#installing-procy-doesnt-make-a-device}

Instalar `procy` e iniciar sesión en Procy nunca convierten un equipo en dispositivo ni permiten que nadie acceda a él. Solo lo hace
el emparejamiento: el comando de instalación de **Dispositivos → Añadir dispositivo**, que escribe la configuración del cliente con
las credenciales del dispositivo e inicia el cliente.

## Tres interruptores {#three-switches}

Todo equipo con `procy` tiene tres interruptores:

| Interruptor | Qué significa | En un portátil después de `procy login` | En un dispositivo después del emparejamiento |
| --- | --- | --- | --- |
| **Connect out** (conectarse hacia fuera) | Usar servicios de otros dispositivos | Activado | Desactivado, hasta que alguien inicia sesión |
| **Accept connections** (aceptar conexiones) | Dejar que Procy acceda a servicios de este equipo | Desactivado | Activado |
| **Be managed** (ser gestionado) | Comandos remotos, scripts y recepción de archivos | Desactivado | Según lo elegido en las [opciones del instalador](/docs/devices/install-and-run-a-client/#installer-options) |

- **Connect out** está activado para un usuario que ha iniciado sesión con `procy login` o que usa un token de API. Es por usuario: si
  una persona inicia sesión en un dispositivo, solo está activado para esa persona.
- **Accept connections** está activado cuando el cliente está emparejado y en marcha. `tunnel_allowed` en la sección `[client]` de
  `rport.conf` limita a qué servicios puede acceder Procy.
- **Be managed** está activado cuando el dispositivo está emparejado y al menos uno de los comandos remotos (`[remote-commands]`), los scripts
  remotos (`[remote-scripts]`) o la recepción de archivos (`[file-reception]`) está activado en `rport.conf`. Para cambiarlos, edita
  `rport.conf` y ejecuta `procy service restart`.

Accept connections puede estar activado mientras Be managed está desactivado.

### Ver los interruptores {#see-the-switches}

```text
$ sudo "$(command -v procy)" status --switches
This computer: erp-gateway
  Connect out          off   Nobody is signed in to Procy here.
  Accept connections   on    Device erp-gateway on connect.procy.sh. The client is running.
                             Only these services: 127.0.0.1:22, 127.0.0.1:11112
  Be managed           on    Commands on, scripts off, file reception on.
Client: rport 0.31.0 (/usr/local/bin/rport, systemd). Last update: success, 0.30.3 to 0.31.0, 2026-12-20 10:04 UTC.
```

En un portátil donde alguien ha iniciado sesión:

```text
$ procy status --switches
This computer: alex-laptop
  Connect out          on    Signed in to procy.sh as alex (Example Org) until 2027-01-18.
  Accept connections   off   This computer isn't a device. Pairing makes it one.
  Be managed           off   This computer isn't a device.
```

`procy status` sin `--switches` muestra lo mismo que antes. `procy service` y `procy status --switches` también
funcionan en la versión Bash de `procy` en el equipo de una persona, que ejecuta el programa `procy` por ella. En Linux, un usuario normal no puede leer
`rport.conf`: sin `sudo`, `procy status --switches` muestra si el cliente está en marcha e indica que lo ejecutes con `sudo`
para ver los detalles. El ejemplo da a `sudo` la ruta completa, porque en algunos sistemas no busca en `/usr/local/bin`. `--json` muestra lo mismo en JSON.
Ninguno de los dos muestra nunca la contraseña del cliente.

### Lo que dice el propio cliente {#what-the-client-says-itself}

`rport --print-switches` muestra los dos últimos interruptores en JSON y termina. Solo lee el archivo de configuración: no
se conecta ni cambia nada.

```shell
sudo rport --print-switches -c /etc/rport/rport.conf
```

En Windows:

```powershell
& 'C:\Program Files\rport\rport.exe' --print-switches -c 'C:\Program Files\rport\rport.conf'
```

```json
{
  "v": 1,
  "accept_connections": {
    "on": true,
    "device": {
      "id": "",
      "name": "erp-gateway",
      "server": "https://connect.procy.sh"
    },
    "tunnel_allowed": ["127.0.0.1:22", "127.0.0.1:11112"],
    "accept_from_server": null,
    "accept_people": null
  },
  "be_managed": {
    "on": true,
    "commands": true,
    "scripts": false,
    "file_reception": true
  },
  "client": {
    "version": "0.32.0"
  }
}
```

- `v` es la versión del formato.
- Un `id` o `name` vacío significa que el cliente usa el ID o el nombre de host del sistema.
- `tunnel_allowed` es `null` cuando se permiten todos los servicios.
- `accept_from_server` y `accept_people` son `null` cuando `rport.conf` no los define, lo que acepta ambos.

El cliente escribe el mismo JSON en `switches.json` en su directorio de datos cada vez que arranca (`/var/lib/rport` en
Linux, `C:\Program Files\rport\data` en Windows si se instaló con el instalador). Tras un cambio en `rport.conf`,
reinicia el cliente.

Cualquier usuario del dispositivo puede leer el archivo si puede abrir el directorio de datos. Algunos sistemas Linux crean ese
directorio solo para el usuario del cliente; ahí, leerlo sigue requiriendo `sudo`. El archivo nunca contiene una contraseña ni ninguna otra
credencial. Si el cliente no puede escribirlo, lo registra y funciona con normalidad. Los clientes más antiguos no lo escriben.

## procy service {#procy-service}

```shell
procy service status [--json]
procy service start | stop | restart [--yes]
procy service logs [-f] [-n LINES]
procy service install --pairing-code CODE --server URL [-- INSTALLER FLAGS]
procy service install --config FILE
procy service update [--unstable] [--server URL] [--wait | --no-wait] [-- UPDATE SCRIPT FLAGS]
procy service update --status [--json]
procy service uninstall [--server URL] [--yes]
```

| Comando | Qué hace |
| --- | --- |
| `status` | La versión del cliente, su ruta, el gestor de servicios, si está en marcha, su archivo de configuración y el resultado de la última actualización. |
| `start`, `stop`, `restart` | Inicia, detiene o reinicia el cliente con el gestor de servicios del sistema, y comprueba que después está en marcha o detenido. |
| `logs` | El registro del cliente: el `log_file` de `rport.conf` o, si no, el journal de systemd. `-f` lo sigue, `-n` fija el número de líneas. |
| `install --pairing-code` | Descarga y ejecuta el instalador de un código de emparejamiento, igual que el comando de **Añadir dispositivo**. Sus parámetros van después de `--`. |
| `install --config` | Para un cliente instalado a mano: registra e inicia el servicio para un `rport.conf` emparejado. |
| `update` | Ejecuta el [script de actualización](/docs/devices/client-pairing/#updating-clients) igual que **Client update**. Sus parámetros van después de `--`; `--unstable` para el canal inestable. En un terminal espera el resultado; desde un script, solo con `--wait`. `--no-wait` nunca espera. |
| `update --status` | El resultado de la última actualización: `success`, `rolled_back`, `rollback_failed` o `running`, con versiones y horas. |
| `uninstall` | Quita el cliente, igual que la desinstalación del instalador. El inicio de sesión de una persona se mantiene. Pregunta primero; `--yes` responde a la pregunta. |

`--config FILE` es para un archivo de configuración en otro lugar. Funciona con `status`, `logs` e `install`; los demás
comandos siempre usan el servicio instalado.

`status`, `logs` (si el registro se puede leer) y `update --status` funcionan como usuario normal. Los demás necesitan root o un
administrador. En Linux, macOS y FreeBSD, ejecutado desde un terminal sin `sudo`, `procy` vuelve a ejecutarse a sí mismo con `sudo` y
lo indica; desde un script, muestra el comando que hay que ejecutar y termina con 1. En Windows, pide elevación en un terminal;
desde un script, ejecútalo en un terminal abierto como administrador.

En un sistema sin `sudo`, `procy` muestra el comando que hay que ejecutar como root.

`procy service update` y, en Linux, `procy service uninstall` necesitan conocer tu servidor. Usan `--server`, o la dirección que el instalador o la última actualización
guardaron en `procy.json`. Un dispositivo instalado antes de que existiera `procy` no tiene `procy.json` hasta su primera actualización; hasta
entonces, añade `--server https://procy.sh` (o la dirección de tu propio servidor). Usa `https`: con `http` sin cifrar, cualquiera en el
camino puede modificar el script que luego se ejecuta como administrador, y `procy` avisa de ello.

Si escribes `sudo procy` tú mismo: en RHEL, Rocky y otros sistemas cuyo `sudo` no busca en `/usr/local/bin`, aparece
«command not found». Ahí, usa `sudo "$(command -v procy)"`.

macOS y FreeBSD aún no tienen instalador ni script de actualización: allí, `install --pairing-code` y `update` lo indican y
terminan con 1. `install --config` y los demás comandos funcionan.

### A través del propio Procy {#over-procy-itself}

Puede que estés conectado al dispositivo a través del mismo cliente que detienes, por ejemplo con `procy ssh` o como comando
remoto. `procy` lo tiene en cuenta:

- **`restart`** se ejecuta en segundo plano. Tu conexión se corta, pero el cliente se vuelve a iniciar. Conéctate de nuevo y
  consulta `procy service status`.
- **`stop` y `uninstall`** dejan el dispositivo sin conexión, y nadie puede recuperarlo a través de Procy. Por la propia conexión del cliente,
  `procy` lo indica y pregunta primero; desde un script, no cambia nada sin `--yes`. Después termina en
  segundo plano.

`procy` reconoce un comando remoto y una sesión SSH que llegan a través del cliente de este dispositivo. No puede reconocer una
conexión que llega al dispositivo a través de otro dispositivo. En una sesión de escritorio remoto en Windows no puede saberlo, así que
siempre pregunta.

### Desinstalar en Windows {#uninstalling-on-windows}

`procy service uninstall` quita un cliente que configuró el instalador (emparejamiento). Uno instalado con el MSI se quita en
**Configuración → Aplicaciones**; `procy` lo indica. Windows no puede eliminar un programa mientras se ejecuta, así que `procy` ejecuta la desinstalación desde
una copia de sí mismo en una carpeta de `C:\Windows\Temp` que solo pueden abrir los administradores. Windows elimina esa copia en el
siguiente reinicio.

### Códigos de salida {#exit-codes}

| Código | Significado |
| --- | --- |
| 0 | Hecho. Para `update --status`: la última actualización se completó correctamente |
| 1 | Error |
| 2 | Uso incorrecto |
| 10 | Hay una actualización en curso |
| 11 | La actualización se revirtió: vuelve a ejecutarse la versión anterior |
| 12 | La actualización falló, y su reversión también |
| 13 | No hay ninguna actualización registrada |

`procy service update` también termina con 11 y 12 cuando espera el resultado.

## Dos identidades {#two-identities}

Un dispositivo tiene dos tipos de credenciales, y `procy` nunca usa una en lugar de la otra:

| | El inicio de sesión de la persona | La credencial del dispositivo |
| --- | --- | --- |
| Creada por | `procy login` | El emparejamiento |
| Se guarda en | `~/.config/procy` (Windows: `%APPDATA%\Procy`) de ese usuario | `/etc/rport/rport.conf` (Windows: `C:\Program Files\rport\rport.conf`) |
| Concede | Lo que la persona puede hacer, hasta que caduca | Solo la conexión de este dispositivo con el servidor |

- `procy service` y `procy status` nunca envían la credencial del dispositivo a ningún sitio ni la muestran.
- `procy login` nunca escribe en `/etc/rport` ni en `C:\Program Files\rport`, y se niega a ejecutarse con la cuenta propia del
  cliente (`rport`, o Local System en Windows).
- Ejecutado como root, `procy service` toma la dirección del servidor solo de su línea de comandos, de `/etc/rport/procy.json` o de
  `rport.conf`, nunca del inicio de sesión ni del entorno de un usuario.

`procy.json` (`/etc/rport/procy.json`, `C:\Program Files\rport\procy.json`) contiene la dirección de emparejamiento y dónde
se instaló `procy`. Nunca contiene una credencial.

## Windows no necesita SSH {#windows-needs-no-ssh}

Nada en el instalador, la actualización, el MSI ni `procy service` pide SSH ni lo instala. El escritorio remoto funciona
sin él.

## Sin procy {#without-procy}

En un dispositivo sin `procy`, las mismas tareas funcionan como antes:

| Tarea | Linux | Windows |
| --- | --- | --- |
| Estado | `systemctl status rport` | `Get-Service rport` |
| Reiniciar | `sudo systemctl restart rport` | `Restart-Service rport` (como administrador) |
| Registro | `/var/log/rport/rport.log` | `C:\Program Files\rport\rport.log` |
| Actualizar | [el script de actualización](/docs/devices/client-pairing/#updating-clients) | [el script de actualización](/docs/devices/client-pairing/#updating-clients) |
| Última actualización | `/var/lib/rport-update/status.json` | `C:\Program Files\rport\update\status.json` |

En Linux sin systemd, usa `sudo rc-service rport restart` (OpenRC) o `sudo service rport restart`.
