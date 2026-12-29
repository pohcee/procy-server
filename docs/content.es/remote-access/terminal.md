---
title: "Terminal en el navegador"
weight: 5
slug: terminal
source_hash: e49020e767853b84725760de4a11215920a95751cf32ef572b29b4666905ee09
---
{{< toc >}}

Abre un terminal en un dispositivo desde cualquier navegador, también en un teléfono. No necesitas ningún cliente SSH,
extensión ni aplicación, ni ningún puerto abierto: la conexión usa la que el cliente de Procy ya mantiene abierta.

## Abrir un terminal {#open-a-terminal}

Abre el dispositivo y haz clic en **Terminal**. La sesión se abre en una nueva pestaña del navegador, o a pantalla
completa en la misma pestaña en un teléfono. Si funciona una de [tus claves SSH](#your-own-ssh-keys) o una credencial
guardada, se inicia sesión de inmediato. Si no, Procy pide un nombre de usuario y una contraseña, y ofrece **Guardar en
este dispositivo** si tienes el permiso `vault`.

Si el servidor SSH pide algo más, como un código de un solo uso o una contraseña nueva en lugar de una caducada, Procy
muestra su pregunta. Una contraseña guardada solo se da como respuesta a una pregunta por la contraseña.

El menú junto al botón tiene **Otra conexión…** para otro puerto, otro nombre de usuario, una de tus claves SSH u otra máquina de la red del dispositivo.

Los dispositivos Windows tienen [**Escritorio remoto**](/docs/remote-access/remote-desktop/) como botón principal. La
mayoría no tiene servidor SSH, así que **Terminal** solo aparece en el menú contiguo cuando hay una credencial SSH
guardada para el dispositivo.

**Necesitas:** el permiso `tunnels` y acceso al dispositivo (consulta los [permisos](/docs/hosted/permissions-model/)).
**El dispositivo necesita** un servidor SSH en ejecución. En Windows es la característica opcional «Servidor OpenSSH».
El cliente de Procy debe permitir la conexión: su ajuste `tunnel_allowed` se aplica a los terminales igual que a los
túneles.

Un dispositivo cuyo `rport.conf` tiene `accept_from_server = false` no deja entrar al sitio web (consulta [qué acepta el
dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Su página muestra entonces **Terminal**
y **Archivos** desactivados, y la forma de entrar desde tu equipo, lista para copiar: `procy ssh NAME`, o
`procy rdp NAME` para un dispositivo Windows. Un terminal rechazado de todos modos indica "NAME doesn't accept
connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your computer:
…" y no se vuelve a intentar. Consulta [conectarse con procy](/docs/remote-access/connecting-with-procy/).

Se rechazan los servidores SSH muy antiguos, como los que solo conocen `diffie-hellman-group1-sha1` o cifrados CBC,
porque su cifrado puede romperse. Actualízalos, o accede a ellos desde otra máquina.

### Usar tu propio cliente SSH {#use-your-own-ssh-client-instead}

Elige **Abrir en mi aplicación SSH** en el mismo menú. Procy abre un túnel para tu dirección IP e inicia tu cliente SSH
con el nombre de usuario guardado; consulta [abrir un dispositivo en tu propia
aplicación](/docs/remote-access/managing-tunnels/#open-a-device-in-your-own-app). Para que eso sea lo que hace
**Terminal**, configura **Abrir sesiones en** en **Ajustes → Perfil → Preferencias**.

## Credenciales {#credentials}

Los datos de inicio de sesión de un dispositivo están en su pestaña **Ajustes → Credenciales y metadatos**, en la tarjeta **Credenciales**: un
nombre de usuario con una contraseña o una clave privada, o solo un nombre de usuario.

| Si quieres | Necesitas |
| --- | --- |
| abrir un terminal con una credencial guardada | `tunnels`, acceso al dispositivo y pertenecer al grupo de usuarios de la credencial, si tiene uno |
| ver una contraseña guardada, o añadir, cambiar o eliminar credenciales | `vault`, y el grupo de usuarios de la credencial, si tiene uno |

* **Usar no es ver.** Alguien con `tunnels` puede iniciar sesión con una contraseña guardada sin que se le muestre.
* **Cada vez que se muestra una contraseña**, queda anotado en el registro de auditoría. Las claves privadas se pueden reemplazar, pero nunca se muestran.
* **Una contraseña guardada solo se envía a su propia dirección:** el propio dispositivo, o el host y el puerto
  guardados con la credencial. La contraseña para otra dirección siempre se pide.
* **Primero se prueba la credencial predeterminada**, después las demás, con tres intentos como máximo. Tus propias
  claves SSH van antes y no cuentan como intentos. Si eliges tú una credencial o una clave, solo se prueba esa.
* **Un primer comando** guardado con una credencial (en la API: `first_command`) solo se escribe en el shell si el
  dispositivo no pidió nada más que la contraseña o la clave privada de la propia credencial. No se ejecuta cuando
  iniciaste sesión con tu propia clave, escribiste una contraseña o un código de un solo uso, o se te preguntó cualquier
  otra cosa. Procy no puede saber si el dispositivo comprobó la contraseña y además esperó a que lo aprobaras en un
  teléfono sin decirlo: en ese caso el comando sí se ejecuta.
* Las credenciales se eliminan con el dispositivo, y cuando el dispositivo pasa a otra organización.

{{< hint type=tip >}}
Quien controle el dispositivo puede capturar una contraseña enviada a él. Una clave privada no tiene este problema, así que es preferible usar claves.
{{< /hint >}}

### Pasar las entradas `ssh-user` y `ssh-pass` {#move-ssh-user-and-ssh-pass-entries}

Las versiones anteriores guardaban el nombre de usuario SSH en una entrada del [almacén seguro](/docs/automation/vault/)
llamada `ssh-user`. Sigue funcionando: la usa un dispositivo sin credencial SSH. Si también hay una entrada `ssh-pass`,
solo se usa para las personas con el permiso `vault`.

Para convertirlas en una credencial, elige **Pasar a credenciales** en la pestaña **Ajustes → Credenciales y metadatos** del dispositivo. Para toda
la organización, usa la API. Revisa primero el resultado de una prueba sin cambios:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/credentials/convert-legacy" \
  -H 'Content-Type: application/json' --data-raw '{"dry_run": true}' | jq
```

Después ejecútalo con `"dry_run": false`. Se omiten los dispositivos que ya tienen una credencial SSH, así que puedes
volver a ejecutarlo. Las entradas antiguas se mantienen hasta que las eliminas.

{{< hint type=important >}}
Pasar una contraseña permite que más personas la usen: de las que tienen el permiso `vault` a todas las que pueden abrir
túneles al dispositivo. Asigna un grupo de usuarios a la credencial para limitarlo.
{{< /hint >}}

## Archivos {#files}

En un terminal abierto, haz clic en **Archivos** para ver los archivos del dispositivo a su lado. Puedes abrir carpetas,
subir y descargar archivos, crear carpetas, y cambiar nombres y eliminar. Para subir, elige los archivos o suéltalos en
el panel. También puedes escribir una ruta, como `/var/log` o `~/backup`.

Usa la propia conexión SSH del terminal (SFTP), así que eres el mismo usuario que en el terminal, con los mismos
derechos: `sudo` en el terminal no cambia lo que puede hacer el panel de archivos. El servidor SSH del dispositivo debe
ofrecer SFTP, como suele hacer OpenSSH.

* **Los archivos pueden tener cualquier tamaño.** Se ejecutan hasta 4 transferencias a la vez, y mientras tanto el terminal sigue utilizable.
* **Mantén el terminal abierto.** Una transferencia se detiene cuando termina su terminal, también en el caso de una
  descarga que tu navegador muestra en su propia lista. Una transferencia detenida no se puede continuar, solo volver a
  empezar.
* **Una subida está completa o no está.** Hasta que termina, es un archivo oculto que acaba en `.part`, junto a su
  ubicación final. Si el terminal termina o el dispositivo se desconecta a mitad, ese archivo se queda; elimínalo tú. La
  excepción: donde puedes escribir un archivo pero no su carpeta, se escribe directamente en el archivo, que queda
  incompleto si la subida se detiene.
* **Antes de reemplazar un archivo se pregunta.** El archivo nuevo conserva los permisos del antiguo. Cambiar un nombre nunca reemplaza nada.
* **Solo se pueden eliminar carpetas vacías.** Para una carpeta entera, usa `rm -r` en el terminal.

Las transferencias cuentan para el límite de transferencia de tu plan, igual que los datos del propio terminal.

## Tus propias claves SSH {#your-own-ssh-keys}

Con una clave propia inicias sesión como tú mismo y no se comparte ninguna contraseña. La guardas en **Ajustes → Perfil
→ Claves SSH**, y funciona en el terminal de cada dispositivo que conozca su parte pública.

1. Elige **Generar una clave**, o **Importar una clave** que ya tengas, en formato OpenSSH o PEM. Una clave de PuTTY
   (`.ppk`) debe convertirse primero: en PuTTYgen, elige **Conversions → Export OpenSSH key**. Una clave RSA necesita al
   menos 2048 bits.
2. Ponle un nombre. Solo necesitas un **nombre de usuario** si inicias sesión con el mismo en todas partes. Sin él,
   Procy toma el último que usaste en el dispositivo y, si no, el de la credencial predeterminada del dispositivo.
3. Pon la clave pública en tus dispositivos. Abre un terminal con una credencial guardada y elige **Añadir mi clave a
   este dispositivo** en su menú: eso añade la clave a `~/.ssh/authorized_keys` de la cuenta con la que has iniciado
   sesión. O copia la clave pública y añádela tú, por ejemplo en Windows, o donde `sshd_config` indique otro archivo.

Primero se prueba una clave tuya que haya funcionado en el dispositivo hace poco; si no, tu clave predeterminada, luego
otra de las tuyas y después la credencial del dispositivo. Si tu clave no fue aceptada, el terminal lo indica, junto con
el inicio de sesión que funcionó. Durante los cinco minutos siguientes, Procy puede omitir esa clave con ese nombre de
usuario en este dispositivo: un dispositivo puede bloquear a quien es rechazado demasiadas veces. Por el mismo motivo,
omite tus claves durante unos segundos cuando acaban de fallar varios inicios de sesión en un dispositivo. Elige la
clave en el formulario de inicio de sesión para probarla de todos modos. En ese caso, como una contraseña que escribes,
puede esperar hasta 15 segundos antes de enviarse.

### Uso con procy ssh {#use-with-procy-ssh}

Una clave con la opción **procy ssh puede iniciar sesión con esta clave** activada también inicia sesión para
`procy ssh` en tu equipo. La clave privada se queda en el servidor: cuando tu cliente SSH inicia sesión, Procy firma por
él esa única solicitud. Una clave generada la tiene activada; una importada, que quizá también uses en otros sitios, la
tiene desactivada hasta que la actives. Procy solo firma una solicitud para iniciar sesión en un dispositivo al que
puedes conectarte en ese momento, como máximo 20 por minuto y clave, y anota cada una en el registro de auditoría. Para
una clave con frase de contraseña, `procy ssh` te la pide.

### Quién puede usar una clave {#who-can-use-a-key}

Solo tú, cuando has iniciado sesión en Procy. La clave privada se guarda cifrada en el servidor y nunca se muestra ni se
envía a nadie, ni a ti ni tampoco a los dispositivos. Los tokens de API no pueden usar tus claves.

* **Los administradores** pueden ver el nombre, la huella digital y cuándo se usó una clave por última vez, y pueden
  quitarla (**Ajustes → Usuarios → Claves SSH**). No pueden usarla.
* **Si otra persona pudiera iniciar sesión como tú, tus claves sin frase de contraseña desaparecen.** Procy las elimina cuando:
  * un administrador restablece tu contraseña, cambia tu configuración de dos factores o desvincula tu cuenta de Google o Microsoft;
  * un administrador te permite conservar una contraseña que tenías que cambiar;
  * cambia tu nombre de inicio de sesión, también si lo cambias tú;
  * cambias tu contraseña o tu configuración de dos factores con un token de API o con autenticación básica, sin haber iniciado sesión;
  * cambias una contraseña que te dio otra persona, o que elegiste antes de que tu servidor tuviera esta función, en una
    sesión distinta de la que añadió las claves. El formulario de contraseña de tu perfil indica las claves que esto
    elimina, y cuántas elimina en tus otras organizaciones.
* **Revisa las claves que quedan** después de cambiar una contraseña que te dio otra persona. Quien haya iniciado sesión
  con ella puede haber añadido una clave con una frase de contraseña suya. Elimina lo que no reconozcas, y nunca lo
  añadas a un dispositivo.
* **Puede que necesites una frase de contraseña.** Otra persona puede conocer tu contraseña si te la dio un
  administrador, o si la elegiste antes de que tu servidor tuviera esta función: en ese caso Procy rechaza una clave sin
  frase de contraseña. Ponle una a la clave, lo que además conserva las claves que tienes. O cambia primero la
  contraseña y añade la clave antes de cerrar sesión; eso elimina tus claves anteriores sin frase de contraseña, en
  todas tus organizaciones. Después de volver a iniciar sesión, lo mismo se aplica a la siguiente clave: Procy no puede
  saber si elegiste tú la contraseña o te la dio otra persona.
* **Tu primera clave sin frase de contraseña cierra tus otras sesiones.** Si Procy indica que iniciaste sesión antes de
  que cambiara tu forma de iniciar sesión, cierra sesión y vuelve a iniciarla. Ese es también el mensaje si el servidor
  no pudo registrar cómo iniciaste sesión, lo que indica su registro.
* **Una frase de contraseña** protege la clave incluso en ese caso, y en una copia robada de los datos del servidor.
  Procy no la almacena: el terminal la pide y puede recordarla hasta que cierres o recargues la pestaña. No se puede
  recuperar ni cambiar. Si la olvidas, elimina la clave y añade una nueva.
* **Cada organización tiene su propia copia.** Con **Añadir también a mis otras organizaciones** la añades a todas a la
  vez. Tus claves de una organización se eliminan cuando la abandonas.

Elimina los usuarios en la interfaz web o con la API. En un servidor independiente, `rportd user delete`, o eliminar un
usuario directamente en la base de datos de usuarios, no llega a sus sesiones ni a sus claves, que encontraría quien
recibiera más adelante el mismo nombre de usuario.

Eliminar una clave no cierra los terminales abiertos ni sus paneles de archivos, y los dispositivos conservan la clave
pública hasta que la quitas de `authorized_keys` en ellos.

## Ajustes {#settings}

El tamaño de letra, los colores, el cursor, el historial de desplazamiento, la copia al seleccionar y la compatibilidad
con lectores de pantalla están en los ajustes propios del terminal y, como valor predeterminado para todos los
terminales, en **Ajustes → Perfil → Preferencias**.

## Cuando se cae la conexión {#when-the-connection-drops}

Una sesión continúa durante 5 minutos sin tu navegador, por ejemplo cuando un teléfono se bloquea o cambia de red. La
pestaña se vuelve a conectar por sí sola y continúa donde estaba, y lo mismo ocurre al recargarla.

Una sesión termina cuando:

* haces clic en **Desconectar** o sales del shell;
* cierras sesión, pierdes el permiso o el acceso al dispositivo, o tu organización queda suspendida (en menos de un minuto);
* no se ha enviado nada en ningún sentido durante 30 minutos, o no has escrito nada durante 12 horas;
* el servidor se reinicia o el dispositivo se desconecta.

Cada usuario puede tener 10 sesiones abiertas, terminales y escritorios remotos juntos. Usa `screen` o `tmux` en el
dispositivo para el trabajo que tenga que sobrevivir a una sesión.

## Cuando cambió la identidad del dispositivo {#when-the-devices-identity-changed}

Procy recuerda la clave de host SSH de cada dispositivo la primera vez que se conecta. Si más adelante la clave es
distinta, Procy se detiene antes de enviar una contraseña y muestra ambas huellas digitales. Es lo esperado después de
reinstalar el dispositivo. Si no se reinstaló, averigua primero el motivo. Aceptar la nueva clave requiere el permiso
`vault`.

## Grabación {#recording}

Una organización puede grabar sus terminales en el navegador: lo que muestra la pantalla, incluido el texto escrito que
el shell repite, y los tamaños del terminal. El terminal lo indica antes de conectarse, y su barra muestra **Grabada**.
No se graban los comandos, los scripts, el panel de archivos, las unidades, los escritorios remotos ni las conexiones a
través de `procy connect`, `ssh` o un túnel. Consulta [grabar sesiones de
terminal](/docs/remote-access/session-recording/).

## Registro de auditoría {#audit-log}

El registro de auditoría recoge el inicio y el final de cada sesión, con el usuario, el dispositivo y la credencial o la
huella digital de la clave SSH. También se registran el alta, el uso y la eliminación de una clave SSH. No se registra
lo que se escribió o se mostró. Cada archivo subido, descargado, renombrado o eliminado en el panel de archivos aparece
con su ruta y su tamaño, también si la transferencia falló; su contenido no se registra. La conexión también aparece en
la [actividad de túneles](/docs/remote-access/tunnel-activity/) con tu dirección IP.

## Ajustes en servidores autoalojados {#self-hosted-settings}

El terminal no necesita configuración. Para cambiar cuánto tiempo pueden quedar las sesiones sin usar, define en la sección `[server]` de `rportd.conf`:

```toml
[server]
  ## termina una sesión tras este tiempo sin tráfico en ningún sentido
  remote_session_idle_timeout = "30m"
  ## termina una sesión tras este tiempo sin entrada
  remote_session_input_timeout = "12h"
```

Detrás de un proxy inverso, deja que los websockets bajo `/api/v1/ws/` permanezcan abiertos mucho tiempo, por ejemplo
con `proxy_read_timeout 24h;` en nginx. Un proxy que los corte antes solo provoca una breve reconexión.

Para el panel de archivos, el proxy debe pasar los archivos tal como llegan, sin límite de tamaño ni copia propia. En nginx:

```nginx
location /api/v1/remote-sessions/ {
  proxy_pass http://127.0.0.1:3000;
  client_max_body_size 0;
  proxy_request_buffering off;
  proxy_buffering off;
}
```

Antes de actualizar un servidor que guarda sus datos en SQLite, copia `clients.db` y `api_sessions.db` de su directorio
de datos: una versión anterior no arranca con los archivos actualizados.

En un servidor independiente, el [almacén seguro](/docs/automation/vault/#self-hosted-initialize-unlock-and-lock) debe
estar desbloqueado para usar o guardar contraseñas y claves, también tus propias claves SSH. Mientras está bloqueado,
Procy pide la contraseña.

Si cambias la contraseña o la dirección de dos factores de un usuario con el comando `rportd user` o en la base de datos
de usuarios, las claves SSH del usuario sin frase de contraseña dejan de servir a partir de ese momento, en todas las
organizaciones, y se eliminan la próxima vez que se consultan. Activar o desactivar el inicio de sesión de dos factores
en la configuración tiene el mismo efecto para los usuarios que tienen guardada una dirección o una aplicación de
autenticación.

En un [clúster](/docs/self-hosting/postgres/), actualiza los procesos de dispositivos antes que los procesos de la API.
Hasta entonces, el terminal indica que el servidor se está actualizando. Actualiza todos los procesos de la API antes de
que la gente añada claves SSH: uno más antiguo no las elimina cuando restablece una contraseña. Con varios procesos de
la API, el balanceador de carga debe enviar un navegador siempre al mismo (afinidad por cookie); si no, una sesión
interrumpida no puede continuar y el panel de archivos no encuentra su terminal.
