---
title: "Escritorio remoto en el navegador"
weight: 6
slug: remote-desktop
source_hash: 6875b6253802b0891ca54e3142373c059d7af3533a0ea56d6c16639a671609df
---
{{< toc >}}

Usa el escritorio de un dispositivo Windows, o de un dispositivo Linux con `xrdp`, desde cualquier navegador, también en
un teléfono. No necesitas ninguna aplicación, extensión ni túnel, y el dispositivo no necesita ningún puerto abierto.

Procy alojado lo muestra allí donde está disponible. Un servidor autoalojado necesita `guacd` una vez; consulta
[escritorios remotos en tu propio servidor](/docs/self-hosting/remote-desktop/).

## Abrir un escritorio remoto {#open-a-remote-desktop}

Abre el dispositivo y haz clic en **Escritorio remoto**. **Otra conexión…**, en el menú contiguo, sirve para otro
puerto, otro nombre de usuario u otra máquina de la red del dispositivo.

En Linux y macOS el botón abre un terminal. Allí el menú tiene **Escritorio remoto** si el dispositivo tiene una
credencial RDP, y **Otra conexión…** siempre lo ofrece como tipo.

Si el dispositivo tiene una [credencial](/docs/remote-access/terminal/#credentials) guardada de tipo RDP, se inicia
sesión de inmediato. Si no, Procy pide un nombre de usuario y una contraseña, y ofrece **Guardar en este dispositivo**
si tienes el permiso `vault`. Escribe una cuenta de dominio como `DOMAIN\name` o `name@domain`. Las [claves
SSH](/docs/remote-access/terminal/#your-own-ssh-keys) son solo para terminales: no sirven para iniciar sesión en un
escritorio remoto.

**Necesitas:** el permiso `tunnels` y acceso al dispositivo (consulta los [permisos](/docs/hosted/permissions-model/)).

**El dispositivo necesita:**

* **Windows:** Escritorio remoto activado (**Configuración → Sistema → Escritorio remoto**). Windows Home no lo incluye.
  La cuenta debe tener permiso para iniciar sesión de forma remota y tener una contraseña.
* **Linux:** `xrdp`.
* El cliente de Procy debe permitir la conexión: su ajuste `tunnel_allowed` se aplica igual que a los túneles.

Un dispositivo cuyo `rport.conf` tiene `accept_from_server = false` no deja entrar al sitio web (consulta [qué acepta el
dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Su página muestra entonces **Escritorio
remoto** desactivado, con el comando que puedes usar desde tu equipo en su lugar: `procy rdp NAME`. Abre tu propia
aplicación de escritorio remoto y no necesita SSH, ni en tu equipo ni en el dispositivo. Un escritorio rechazado de
todos modos indica "NAME doesn't accept connections made by the Procy server, so the website can't open a terminal,
desktop or files there. From your computer: procy rdp NAME." Consulta [conectarse con
procy](/docs/remote-access/connecting-with-procy/).

Windows tiene un escritorio por usuario: si inicias sesión como alguien que ya tiene la sesión iniciada en otro sitio,
también en la propia máquina, tomas el control de ese escritorio.

## Teclado, ratón y portapapeles {#keyboard-mouse-and-clipboard}

* **Tamaño.** El escritorio se adapta al tamaño de tu ventana. En los ajustes puedes fijar un tamaño; **Tamaño real**, en el menú, lo muestra sin escalar.
* **Teclas.** Las teclas van al escritorio. Las que tu navegador o tu sistema se reservan, como Ctrl+Alt+Supr, Alt+Tab y
  la tecla Windows, están en el menú del botón del teclado. En un Mac, Comando con C, V, X, A o Z funciona como Ctrl.
* **Distribución del teclado.** La distribución de los ajustes debe ser la del escritorio remoto. La primera opción se
  elige según el idioma de tu navegador. Una distribución indicada en la credencial tiene prioridad.
* **Salir del escritorio** solo con el teclado: pulsa Ctrl, Alt y Mayús a la vez y suéltalas. El foco pasa a la barra superior.
* **Portapapeles.** Pega con Ctrl+V: el texto de tu portapapeles solo llega al escritorio en ese momento. Cuando se
  copia texto en el escritorio, Procy pregunta antes de reemplazar tu portapapeles. **Siempre** deja de preguntar hasta
  que se cierra la pestaña. Solo texto, hasta 256 KB; no se copian archivos ni imágenes.
* **El sonido** está desactivado hasta que lo activas en los ajustes.

### En un teléfono o una tableta {#on-a-phone-or-tablet}

| Gesto | Mueve el puntero (predeterminado) | Toque directo |
| --- | --- | --- |
| mover un dedo | mueve el puntero, como en un panel táctil | mueve la imagen, o desplaza si la ves entera |
| tocar | hace clic donde está el puntero | hace clic ahí |
| mantener pulsado, o tocar con dos dedos | clic derecho | clic derecho |
| mantener pulsado y luego mover | arrastra | arrastra |
| dos dedos | desplaza, o amplía al pellizcar | desplaza, o amplía al pellizcar |

La barra inferior tiene el teclado, la forma de señalar y las teclas que un teléfono no tiene.

## Ajustes {#settings}

El botón de ajustes cambia la ventana abierta. **Guardar como mi predeterminado** lo conserva para todas; los valores
predeterminados también están en **Ajustes → Perfil → Preferencias**.

## Cuando se cae la conexión {#when-the-connection-drops}

La pestaña se vuelve a conectar por sí sola, y también al recargarla. Para ello Procy vuelve a iniciar sesión, durante
un máximo de 5 minutos, con la contraseña que usaste. Solo se guarda en la memoria del servidor. Si era una credencial
guardada que mientras tanto se ha cambiado o eliminado, o que ya no puedes usar, la sesión termina.

Los programas del escritorio suelen seguir ejecutándose después de que termine una sesión, porque la máquina conserva el
escritorio. Para cerrarlos, cierra la sesión en el propio escritorio.

Una sesión termina cuando:

* haces clic en **Desconectar** o cierras la sesión en el escritorio;
* otra persona inicia sesión en el mismo escritorio;
* cierras sesión en Procy, pierdes el permiso o el acceso al dispositivo, o tu organización queda suspendida (en menos de un minuto);
* no ha cambiado nada en la pantalla ni nadie ha hecho nada durante 30 minutos, o tú no has hecho nada durante 12 horas;
* el servidor se reinicia o el dispositivo se desconecta.

Los terminales y los escritorios remotos cuentan juntos: cada usuario puede tener 10 abiertos. El servidor también tiene
un límite de escritorios remotos, y un usuario u organización solo recibe una parte. Cuando se alcanza, Procy lo indica.
En ese caso, un escritorio cuya pestaña se cerró deja sitio para uno nuevo al cabo de 30 segundos.

## ¿Es realmente esa máquina? {#is-it-really-that-machine}

Las máquinas con Escritorio remoto tienen un certificado. Procy lo recuerda la primera vez, igual que las claves de host
SSH, y lo comprueba **antes** de enviar una contraseña. Si es distinto, Procy se detiene y muestra ambas huellas
digitales.

Windows renueva su certificado por sí solo, de forma predeterminada cada 6 meses, así que esto ocurrirá sin que haya
ningún ataque. Compara la nueva huella digital con la de la máquina: ejecuta esto allí en PowerShell como administrador.

```powershell
$t = (Get-CimInstance -Namespace root/cimv2/TerminalServices Win32_TSGeneralSetting).SSLCertificateSHA1Hash
$c = Get-ChildItem Cert:\LocalMachine -Recurse | Where-Object Thumbprint -eq $t | Select-Object -First 1
[BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($c.RawData)).Replace('-', ':').ToLower()
```

Aceptar el nuevo certificado requiere el permiso `vault`. Un certificado de tu propia autoridad de certificación que renueves tú mismo evita sorpresas.

### Autenticación a nivel de red (NLA) {#network-level-authentication-nla}

Con NLA, la contraseña se demuestra a la máquina y se comprueba antes de iniciar un escritorio. Windows la usa salvo que
alguien la haya desactivado. Procy la exige para Windows y para las máquinas detrás de un dispositivo, y sin ella no
envía la contraseña.

`xrdp` no tiene NLA. En ese caso la contraseña va por la conexión cifrada hacia la máquina cuyo certificado se comprobó.
Procy lo acepta para un dispositivo Linux. Para otra máquina, o un Windows sin NLA, permítelo en la credencial
(**Permitir un equipo sin NLA**) o en **Otra conexión…**. Es mejor activar NLA.

Sin NLA, Procy no puede saber si una contraseña que escribiste era correcta. Si la guardas y era incorrecta, el
escritorio vuelve a pedirla: cámbiala en la pestaña **Ajustes → Credenciales y metadatos** del dispositivo. Por el mismo motivo, una contraseña
así nunca reemplaza a una ya guardada.

Se rechazan las máquinas que solo ofrecen el antiguo cifrado RDP, sin TLS.

{{< hint type=tip >}}
Quien controle el dispositivo puede capturar una contraseña escrita en su escritorio y, sin NLA, también una enviada a
él. Usa una cuenta que tenga solo los derechos necesarios.
{{< /hint >}}

## Con una aprobación de escritorio grabado {#with-an-approval-of-a-recorded-desktop}

En un dispositivo que requiere [una solicitud de acceso aprobada](/docs/remote-access/access-requests/), la aprobación
de un [escritorio remoto grabado](/docs/remote-access/access-requests/#recorded-remote-desktop-only) abre el escritorio
aquí, y solo aquí: siempre se graba, también donde la organización no graba los escritorios, y se te avisa antes de que
se muestre nada. Si el servidor no puede grabarlo en ese momento, el escritorio no se abre y ves el motivo. Termina
cuando se detiene la grabación o cuando acaba la aprobación. El portapapeles está desactivado en ambos sentidos, ya que
no se graba. VNC, `procy rdp` y los túneles siguen cerrados con una aprobación así.

## Registro de auditoría {#audit-log}

El registro de auditoría recoge el inicio y el final de cada sesión, con el usuario, el dispositivo y la credencial. Lo
que se escribió nunca se registra; lo que se mostró solo se graba cuando la organización [graba los escritorios
remotos](/docs/remote-access/session-recording/#remote-desktops). La conexión también aparece en la [actividad de
túneles](/docs/remote-access/tunnel-activity/) con tu dirección IP.

## Si no funciona {#if-it-doesnt-work}

* **No respondió ningún escritorio remoto:** comprueba que Escritorio remoto está activado, que el puerto es el correcto
  (3389) y que el cortafuegos del dispositivo y el `tunnel_allowed` del cliente lo dejan pasar.
* **No se aceptó el inicio de sesión:** comprueba el nombre de usuario, el dominio y la contraseña. La cuenta debe
  pertenecer al grupo «Usuarios de escritorio remoto» (Remote Desktop Users) o ser administrador, y no tener una
  contraseña vacía ni caducada. `xrdp` muestra su propia ventana de inicio de sesión en lugar de este mensaje.
* **Sin autenticación a nivel de red:** activa NLA en la máquina, o consulta más arriba.
* **Aparecen caracteres equivocados:** el teclado de los ajustes debe tener la distribución del escritorio remoto.
* **El servidor está ocupado:** se ha alcanzado el límite de escritorios remotos del servidor. Vuelve a intentarlo más tarde, o pregunta a quien lo administra.

### Qué no es compatible {#what-isnt-supported}

Las máquinas que pasan la conexión a otra máquina o piden una segunda: granjas con un agente de conexión (connection
broker) y el inicio de sesión remoto de GNOME (`gnome-remote-desktop`). Abre directamente la máquina final, o usa una
aplicación propia.

Para usar en su lugar una aplicación propia, elige **Abrir en mi aplicación de escritorio remoto** en el menú del dispositivo.
