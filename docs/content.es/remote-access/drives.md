---
title: "Conectar una unidad de red"
weight: 8
slug: drives
source_hash: f5ae3de70ec118f7da72e95120fc8e81c49c78fc4565199e752cb26fcfddd57c
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Las unidades son nuevas. Guarda una copia de seguridad de los archivos importantes y
[avísanos](https://github.com/pohcee/procy-cli/issues) si algo falla.
{{< /hint >}}

Usa una carpeta de un dispositivo, o una unidad compartida de su red, como una unidad en tu equipo Windows o Linux. Los
programas abren y guardan archivos en ella como en cualquier otra unidad. El dispositivo no necesita ningún puerto
abierto ni software nuevo, y el servidor de archivos tampoco.

| Qué conectas | Cómo llega a ello el servidor |
| --- | --- |
| un disco o una carpeta de un dispositivo Windows | el uso compartido de archivos de Windows en el propio dispositivo |
| una carpeta de un dispositivo Linux | el servidor SSH del dispositivo |
| una unidad compartida (Windows, Samba, un NAS) | a través de un dispositivo de la misma red, también uno Linux |

Para copiar una carpeta de un dispositivo a un bucket de Google Cloud Storage, o para convertir un bucket en una unidad
del propio dispositivo, consulta el [almacenamiento en la nube](/docs/remote-access/cloud-storage/). Para un único lugar
que toda la organización abre como unidad, sin un dispositivo de por medio, consulta el [almacenamiento
compartido](/docs/remote-access/shared-storage/).

## Conectar una unidad {#map-a-drive}

1. Abre el dispositivo y su pestaña **Archivos → Unidades**. **Conectar unidad**, en la parte superior de la página, también lleva allí.
2. Haz clic en **Conectar como unidad** en un disco, una carpeta o una unidad compartida.
3. Copia el comando y ejecútalo en tu equipo.

```shell
procy mount office-pc:C:/ P:
procy mount office-pc://nas/projects P:
procy mount web-01:/var/www ~/www
```

La primera vez en un equipo, instala `procy` e inicia sesión con `procy login`:

```text
curl -fsSL https://procy.sh/install-cli | bash      on Linux
irm https://procy.sh/install-cli.ps1 | iex          on Windows, in PowerShell
```

**¿Primera vez en este equipo?**, debajo del comando, también lo muestra. En Windows, el instalador instala además el
controlador de unidades (WinFsp), para el que Windows pide un administrador. Conectar una unidad no lo requiere: hazlo
desde un símbolo del sistema normal, porque el Explorador no muestra las unidades de uno abierto con «Ejecutar como
administrador».

Se inicia sesión con la [credencial](/docs/remote-access/terminal/#credentials) guardada del dispositivo, o se te piden un nombre de usuario y una contraseña.

**Necesitas:** el permiso `tunnels` y acceso al dispositivo (consulta los [permisos](/docs/hosted/permissions-model/)).

Un dispositivo cuyo `rport.conf` tiene `accept_from_server = false` no admite unidades, porque es el propio servidor de
Procy el que inicia sesión en los archivos (consulta [qué acepta el
dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Su botón **Conectar como unidad** está
desactivado, y `procy mount` se detiene con "NAME doesn't accept connections made by the Procy server (its [connections]
accept_from_server setting)." En Linux y macOS, `procy sshfs NAME:/path ~/mountpoint` monta en su lugar una carpeta de
un dispositivo con servidor SSH, cifrada desde tu equipo hasta el dispositivo. Para un dispositivo Windows, usa
`procy rdp NAME`: allí no se necesita SSH.

## Guardar una unidad compartida {#save-a-shared-drive}

Haz clic en **Añadir unidad compartida** en la pestaña Unidades e introduce su dirección, como `\\nas\projects`, y una
cuenta. Así, otras personas la conectan con un clic y nunca ven la contraseña. Esto requiere el permiso `vault`. Puedes
limitar una unidad compartida a un grupo de usuarios y hacerla de **solo lectura** para todos los que la conecten con
esta cuenta. Las unidades abiertas se cierran en menos de un minuto cuando lo haces, o cuando la eliminas.

## Dispositivos Windows {#windows-devices}

El uso compartido de archivos debe estar activado, y la cuenta debe tener permiso para usarlo. Windows solo abre discos
completos (`C$`) a la cuenta Administrador integrada y a los administradores de un dominio. Para otras cuentas, comparte
la carpeta que necesitas y conecta ese recurso compartido, o define `LocalAccountTokenFilterPolicy` en el dispositivo,
lo que da a todos sus administradores locales plenos derechos a través de la red.

Una credencial RDP guardada del dispositivo también abre los recursos compartidos del propio dispositivo, así que no necesitas una segunda.

## Guardado y conexiones interrumpidas {#saving-and-broken-connections}

Un archivo que guardas se conserva primero en tu equipo y se envía unos segundos después. La pestaña Unidades muestra
cuántos archivos están **aún sin guardar**, y `procy mounts` también.

* **Cuando se cae la conexión**, el programa se vuelve a conectar por sí solo. Lo que hayas guardado mientras tanto se envía entonces.
* **Cuando desconectas una unidad**, `procy unmount` espera hasta que todo se haya enviado. Con `--now` no espera, y el
  resto se envía cuando vuelves a conectar la unidad.
* **Cuando tu equipo se apaga demasiado pronto**, el resto también se envía cuando vuelves a conectar la unidad.
* **Cuando otra persona ha cambiado el archivo** después de que tu programa lo leyera, no se sobrescribe nada: tu
  versión se guarda a su lado como una copia con «conflict» en el nombre, y lo mismo ocurre con tus siguientes guardados
  hasta que cambies el nombre de la copia o la elimines.
* **Cuando un archivo no se puede guardar durante varios minutos**, o la unidad necesita tu contraseña, un mensaje en tu pantalla lo indica.

Un programa que ha leído la versión más reciente la reemplaza como siempre. Eliminar un archivo lo elimina, aunque alguien lo haya cambiado desde que lo viste.

Lo que cambian otras personas aparece en menos de medio minuto, y en carpetas enormes en unos pocos minutos.

Abrir un archivo que otro programa ha bloqueado puede fallar, y los bloqueos que pones tú no los ven los demás. No
guardes bases de datos ni archivos de datos de Outlook en una unidad conectada.

## Quién ha conectado qué {#who-has-mapped-what}

**Conectadas ahora**, en la pestaña Unidades, enumera las unidades de un dispositivo: quién las ha conectado, en qué
equipo y qué está aún sin guardar. Allí puedes desconectar tus propias unidades, y los administradores las de todos. La
página Túneles también las muestra: en el mapa, en cada dispositivo y en la lista cuando eliges **Unidades**, junto con
las [unidades en la nube y copias](/docs/remote-access/cloud-storage/#the-tunnels-page) de los dispositivos.

El registro de auditoría recoge quién abrió y cerró una unidad, y el nombre y el tamaño de cada archivo que se cambió a
través de ella. También indica cuándo se dañó un archivo porque su guardado se interrumpió. Nunca recoge el contenido de
un archivo, ni qué archivos se leyeron.

## Seguridad {#security}

* El contenido de los archivos pasa por el servidor de Procy, que no lo almacena. Va cifrado entre tu equipo y el
  servidor, y entre el servidor y el dispositivo.
* Se rechazan las conexiones a una unidad compartida que no está firmada ni cifrada, y también las cuentas de invitado.
  Un recurso compartido firmado pero **sin cifrar** se marca como tal: el dispositivo, y la red entre él y el servidor
  de archivos, podrían leer lo que pasa.
* NFS todavía no es compatible. Conecta la carpeta de un dispositivo Linux que haya montado el recurso compartido NFS.

## Ajustes en servidores autoalojados {#self-hosted-settings}

Las unidades no necesitan configuración. Para cambiar los límites, o desactivar las unidades:

```toml
[drives]
  #disabled = false
  ## a la vez, en este proceso, y de un usuario
  #max_drives = 50
  #max_per_user = 10
  ## de una organización; sin esto, no tiene límite propio
  #max_per_organization = 10
```

Copiar archivos ocupa hasta 30 MB de memoria en `rportd` por cada unidad, y 60 MB en el peor caso, con carpetas muy
grandes. Una unidad inactiva apenas ocupa memoria. Detrás de un proxy inverso, deja que los websockets bajo
`/api/v1/ws/` permanezcan abiertos mucho tiempo, como para el
[terminal](/docs/remote-access/terminal/#self-hosted-settings).
