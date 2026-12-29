---
title: "Grabar terminales y escritorios remotos"
weight: 7
slug: session-recording
source_hash: 0324b151d3d0a12799e6aecde7b8ff4dd20d3be88b44da4dc77071c90bfeef4f
---
{{< toc >}}

Una organización puede grabar los [terminales en el navegador](/docs/remote-access/terminal/) y los [escritorios remotos
en el navegador](/docs/remote-access/remote-desktop/) que abren sus miembros, y reproducirlos más tarde: lo que se
mostró en la pantalla, a la velocidad a la que se mostró. Cada uno está desactivado hasta que un administrador lo
activa, y cada uno tiene su propio ajuste. Se aplica a Procy alojado y a los servidores autoalojados. Los escritorios
remotos se graban a partir del servidor 0.38.0 (todavía no publicado); consulta [escritorios remotos](#remote-desktops)
más abajo.

Una grabación muestra la pantalla, no los comandos. Es una prueba de lo que mostró un terminal o un escritorio, no de todo lo que se hizo en un dispositivo.

## Qué se graba y qué no {#what-is-recorded-and-what-is-not}

| Sesión | Se graba |
| --- | --- |
| Terminal en el navegador | Sí, cuando la organización activa la grabación |
| Terminal en el navegador con una aprobación de [terminal grabado](/docs/remote-access/access-requests/#recorded-terminal-only) | Siempre, también con la grabación en **Desactivado**: sin grabación, no hay sesión |
| Comandos y scripts ejecutados en dispositivos, la biblioteca, las programaciones | No |
| El panel de archivos del terminal (subidas, descargas) | No: el registro de auditoría enumera cada archivo |
| [Unidades](/docs/remote-access/drives/) | No |
| [Escritorio remoto en el navegador](/docs/remote-access/remote-desktop/) (RDP) | Imágenes de la pantalla, cuando la organización activa la grabación de escritorios. Nunca teclas, portapapeles, sonido ni archivos |
| Escritorio remoto en el navegador con una aprobación de [escritorio remoto grabado](/docs/remote-access/access-requests/#recorded-remote-desktop-only) | Siempre, también con la grabación de escritorios en **Desactivado**: sin grabación, no hay sesión |
| VNC, el [proxy RDP](/docs/remote-access/rdp-proxy/), un programa RDP a través de un túnel | No |
| [`procy connect`](/docs/remote-access/connecting-with-procy/), `procy rdp`, `procy ssh`, `ssh` a través de un túnel | No, ni puede grabarse |
| [Túneles entre dispositivos](/docs/remote-access/tunnels-between-devices/) | No, ni puede grabarse |
| El script que añade tu clave SSH a un dispositivo | No |

Esto también se cumple cuando la grabación está en **Obligatorio**: Obligatorio se aplica solo a los terminales en el
navegador y, en el caso de los escritorios, solo a los escritorios remotos en el navegador. Las demás vías de entrada de
la tabla siguen abiertas para quien tenga el permiso correspondiente; la grabación no las cierra.

El servidor de Procy ejecuta la conexión SSH de un terminal en el navegador, así que ve lo que muestra el terminal y lo
graba allí. La persona que usa el terminal no puede desactivar la grabación.

Las conexiones a través de `procy connect`, `ssh` y los túneles van cifradas de extremo a extremo: los servidores de
Procy retransmiten este tráfico cifrado y no ven su contenido, así que no pueden grabarlo.

**La grabación es de la pantalla: la salida y los tamaños del terminal.** Las pulsaciones de teclas no se graban como
tales, pero sí todo lo que aparece en la pantalla, incluido lo que escribes cuando el shell lo repite. Una contraseña
escrita en una solicitud que no la repite no aparece en la pantalla, así que no se graba. A la inversa, una persona
puede mantener cosas fuera de la pantalla: desactivar el eco, enviar la salida a otro sitio o ejecutar comandos cuya
salida oculta. Así que una grabación contiene todo lo que se mostró, secretos incluidos: trata las grabaciones como
información confidencial. Y no demuestra que no se hiciera nada más.

## Activarla {#turning-it-on}

**Ajustes → Organización → Grabaciones** (administradores), para los terminales:

* **Desactivado**: no se graba nada. Es el valor predeterminado.
* **Grabar cuando sea posible**: los terminales se graban. Si una grabación no puede empezar o falla, la sesión continúa sin grabar y se avisa a la persona.
* **Obligatorio**: sin grabación, no hay sesión. Un terminal que no se puede grabar no se inicia, y uno cuya grabación
  falla o llena su límite de tamaño termina, con el mensaje «La sesión terminó porque no se pudo grabar».
* **Conservar grabaciones**: desde el mínimo del servidor (1 día, salvo que el servidor fije otro) hasta su máximo (de
  forma predeterminada 90 días). Las grabaciones se eliminan ese tiempo después de terminar.

Desactivar la grabación, o acortar el tiempo de conservación de las grabaciones, pide una confirmación y queda anotado
como tal en el registro de auditoría. Una conservación acortada no elimina nada durante 7 días: hasta entonces, las
grabaciones se conservan tanto tiempo como antes, de modo que un error, o un cambio hecho para deshacerse de una
grabación, se pueda detectar y deshacer.

Las personas lo ven antes y durante una sesión: el terminal indica «Esta sesión se grabará» mientras se conecta, y su
barra muestra **Grabada** mientras dura la grabación. En un servidor que no graba, o que no puede hacerlo en ese
momento, el terminal no indica que se vaya a grabar.

Cada cambio del ajuste queda en el registro de auditoría, igual que un modo que el servidor restaura a partir de su
copia (más abajo), por `_system`, siempre que el registro de auditoría del servidor esté activado (en un servidor
autoalojado, `enable_audit_log` en `[api]`).

Cuando una organización pasa a **Obligatorio**, los terminales que ya están abiertos siguen sin grabarse. Los ajustes
muestran cuántos hay abiertos, y un administrador puede finalizarlos. En un clúster, el recuento abarca el nodo que
responde; finalizarlos los termina en todos los nodos en unos 10 segundos, o en un minuto si la grabación se acaba de
hacer obligatoria.

## Escritorios remotos {#remote-desktops}

El servidor de Procy ejecuta la conexión de un escritorio remoto en el navegador (a través de guacd), así que ve las
imágenes que el escritorio envía al navegador y las graba allí. Sigue el dibujo en una pantalla propia y guarda una
imagen de lo que ha cambiado, como máximo una vez por segundo de forma predeterminada.

* **Desactivado**: el valor predeterminado. **Grabar cuando sea posible** y **Obligatorio** funcionan como en los
  terminales, con su propio ajuste: los escritorios pueden ser obligatorios mientras los terminales están desactivados,
  o al revés. Las grabaciones de ambos se conservan el mismo tiempo.
* Se avisa a la persona antes de mostrar nada del escritorio («Este escritorio remoto se graba»), y la barra del
  escritorio muestra **Grabada** mientras dura la grabación.
* **Obligatorio**: un escritorio que no se puede grabar no se abre. Uno cuya grabación falla, o alcanza su límite de
  tamaño, termina al instante, y no se muestra nada más de él. Lo que mostró justo antes, que todavía no se había
  guardado, puede faltar: normalmente unos segundos, y más de medio minuto si el almacenamiento es lento.
* **Cuando la grabación no puede seguir el ritmo** del escritorio (el almacenamiento es lento, o el escritorio dibuja
  más de lo que el servidor puede seguir): un escritorio que debe grabarse se ralentiza hasta lo que la grabación puede
  seguir, y solo termina como se ha descrito cuando la grabación no avanza durante 5 segundos. Cualquier otro nunca
  espera: su grabación termina, se avisa a la persona de que el resto no se graba, y la grabación se conserva como
  **fallida** con el motivo de fin `recording_behind`. Un almacenamiento que no acepta una parte en 30 segundos termina
  la grabación de la misma forma. Ambos casos quedan en el registro de auditoría (una entrada `failed` de la grabación).
* **Memoria:** un servidor solo graba a la vez tantos escritorios como permite `desktop_memory_mb` (más abajo). Un
  escritorio que no cabe no se graba, o no se abre si debe grabarse; se pide a la persona que lo intente más tarde.
* Un escritorio cuya conexión se cae y vuelve, también en otra pestaña, continúa en la misma grabación.
* Cuando una organización pasa los escritorios a **Obligatorio**, los escritorios que ya están abiertos siguen sin
  grabarse. Los ajustes los enumeran junto con los terminales, y **Finalizarlas** termina ambos, en todos los nodos,
  como en el caso de los terminales.

**Qué se graba:** imágenes de la pantalla y la posición del puntero. **Qué no:** las teclas pulsadas, el portapapeles
(en ambos sentidos), el sonido, los archivos y las unidades, la impresión. Lo que se escribió solo aparece cuando el
escritorio lo muestra, como en un terminal.

**Qué puede faltar:** algo que se muestra durante menos de un segundo (o menos del tiempo entre dos imágenes) puede no
estar en la grabación. Las imágenes se guardan en partes, cada 10 segundos. Un servidor que se detiene sin cerrar una
grabación, como en un fallo, pierde lo que no había guardado: con un almacenamiento que responde al instante, como
máximo los últimos 10 segundos y lo que aún se estaba dibujando: 8 segundos como máximo y, para un escritorio que debe
grabarse, que en su lugar se ralentiza, aproximadamente lo que el servidor dibuja en un segundo y medio (unos 2 segundos
medidos con carga alta). Con un almacenamiento lento, las partes esperan a la anterior, y se puede perder hasta un
minuto y medio aproximadamente.

Activar la grabación de escritorios requiere un servidor que pueda grabar escritorios: escritorios remotos activados,
grabación no deshabilitada, un [almacenamiento para grabaciones de escritorio](#where-desktop-recordings-are-kept) que
haya superado su comprobación y, en un clúster, todos los nodos en la versión 0.38 o posterior compartiendo ese
almacenamiento. Hasta entonces, el ajuste indica por qué no se puede activar. Cambiarlo queda en el registro de
auditoría, igual que el ajuste de los terminales.

**Lo activan los operadores de Procy.** Las grabaciones de escritorio se guardan en el almacenamiento de los operadores,
por eso en procy.sh, y en otros servidores con [operadores de la
plataforma](/docs/self-hosting/multi-tenancy/#operator-enabled-features), los operadores las activan para cada
organización. Hasta que lo hagan, el ajuste de los escritorios se queda en **Desactivado** y muestra **Lo activan los
operadores de Procy** con **Solicitarlo**: un administrador envía una solicitud, con un mensaje opcional, y los
administradores reciben la respuesta de los operadores por correo. Las organizaciones que ya grababan escritorios antes
de este cambio (servidor 0.45.0) los mantienen activados. Las grabaciones de terminal no necesitan a los operadores. Si
los operadores desactivan las grabaciones de escritorio, los escritorios que se graban ahora siguen grabándose, pero su
grabación solo se puede desactivar, y los escritorios grabados no se pueden elegir para nuevas
[aprobaciones](/docs/remote-access/access-requests/). Un servidor independiente, o uno sin operadores, las tiene
activadas para todas las organizaciones.

## Reproducir {#replaying}

**Auditoría → Grabaciones**, en el menú, las enumera de la más reciente a la más antigua, con el dispositivo, quién lo usó y con qué
cuenta, cuándo, cuánto duró y cuánto ocupa. Abre una para reproducirla: reproducir, pausar, de 1× a 8×, saltar pausas
largas e ir a cualquier punto. La reproducción de un escritorio empieza por la imagen completa anterior al punto al que
vas.

* **Quién puede reproducir:** los administradores, todas las grabaciones. Los miembros de un grupo con el permiso
  `recordings`, las grabaciones de los dispositivos a los que tienen acceso en ese momento; las grabaciones de
  dispositivos eliminados, solo los administradores. Es independiente de cualquier otro permiso: poder abrir terminales
  no permite a nadie verlos.
* **Grabaciones de una aprobación:** un terminal o un escritorio abierto con una aprobación de terminal o escritorio
  grabado conserva el ID de la aprobación. La página de la solicitud enlaza a sus grabaciones, para quienes pueden
  reproducirlas (quien hizo la solicitud, solo con el permiso `recordings`).
* **Quién puede eliminar:** los administradores. Una grabación en curso no se puede eliminar. De una grabación de
  escritorio se eliminan primero los archivos y después su fila; si el almacenamiento no responde, desaparece de la
  lista al instante y sus archivos se eliminan más tarde.
* **Registro de auditoría:** cada reproducción desde el principio, y una entrada por persona y grabación cada 30 minutos
  para otras partes, cada eliminación, las eliminaciones por conservación, el inicio de cada grabación y la grabación de
  un escritorio que falló antes de que terminara su sesión. Solo se escriben mientras el registro de auditoría del
  servidor está activado; en un servidor autoalojado, comprueba `enable_audit_log` en `[api]` antes de confiar en ellas.
* **Tokens de API:** un token actúa como su usuario, con los permisos y dispositivos actuales del usuario. Un token de
  solo lectura puede reproducir; eliminar requiere un token de lectura y escritura.

### Sello {#seal}

Cuando termina una grabación, el servidor la sella: quién, qué dispositivo y cuenta, cuándo, cómo terminó, cuántos
fragmentos y bytes, y un hash encadenado sobre sus fragmentos, cifrado con la clave propia de la grabación. La
reproducción muestra **Sellada** cuando la grabación sigue coincidiendo con su sello, e **Incompleta o modificada**
cuando no, por ejemplo cuando se cambió o se quitó una fila o un fragmento en la base de datos. Una grabación cuyo
servidor se detuvo antes de su final no tiene sello, y muestra **Sin sellar**. Lo mismo ocurre con una cuyo sello se
quitó en la base de datos: una sesión que terminó con normalidad, con una grabación sin sellar, merece una revisión.

El sello de una grabación de escritorio cubre su lista de partes, con la etiqueta de autenticación de cada una. Al
reproducirla, cada parte se lee del almacenamiento, se comprueba con su etiqueta y se abre con la clave de la grabación;
una parte que falta, se ha modificado, está cortada o procede de otra grabación u organización no se muestra, y la
reproducción lo indica, junto con lo que la sigue hasta la siguiente imagen completa.

El sello muestra los cambios hechos a través de la base de datos. No detiene a quien controla el servidor: con la clave
del almacén seguro, puede cambiar una grabación y volver a sellarla. Copia las grabaciones que deban servir como prueba
a un almacenamiento que los administradores del servidor no puedan modificar.

### Quién puede leer las grabaciones en Procy alojado {#who-can-read-recordings-on-hosted-procy}

Los administradores de la organización, y sus miembros con el permiso `recordings`, como se ha descrito. Los operadores
de Procy no tienen forma de listar ni reproducir las grabaciones de una organización con sus herramientas. Un operador
puede hacerse administrador de una organización: eso aparece en los miembros y el registro de auditoría de la
organización, y cada reproducción queda en el registro de auditoría como la de cualquier otra persona. Cuando las claves
del almacén seguro proceden de un servicio de gestión de claves, como en un clúster configurado así, la base de datos
por sí sola, o una copia de ella, no revela las grabaciones.

La reproducción trata la grabación como no fiable: los enlaces que contiene no se abren, no puede escribir en tu
portapapeles ni cambiar el título de la ventana, y nada de lo que escribes va a ninguna parte.

## Estados {#states}

| Estado | Significado |
| --- | --- |
| Grabando | La sesión está en curso. |
| Completa | Grabada hasta el final. |
| Truncada | Alcanzó su límite de tamaño; falta el resto. |
| Error | No se pudo guardar; falta el resto. |
| Interrumpida | Su servidor se detuvo sin cerrarla, por ejemplo por un fallo. Faltan como máximo los últimos 5 segundos (10 para un escritorio). |

Un servidor que se detiene o se actualiza con normalidad cierra antes sus grabaciones. Los terminales abiertos terminan entonces, como siempre.

## Almacenamiento, límites y eliminación {#storage-limits-and-deletion}

Las grabaciones se guardan en la propia base de datos del servidor: `recordings.db` en el directorio de datos de un
servidor independiente, la base de datos Postgres de un clúster. Cualquier nodo de un clúster puede reproducir cualquier
grabación. La salida se comprime y se guarda en fragmentos de hasta 64 KiB, al menos cada 5 segundos; un fragmento
contiene como máximo 4 MiB de salida, así que una salida que se comprime muy bien genera pocos fragmentos. La salida de
un terminal se comprime bien: una hora de trabajo habitual ocupa de 50 a 500 KB, y mostrar un registro de 100 MB, unos
15 MB; 64 MB de `yes` ocupan 17 fragmentos y unos 350 KB.

* **Por sesión:** 50 MB guardados de forma predeterminada, y 1 GB de salida antes de la compresión. Superado cualquiera
  de los dos, la grabación se trunca: con **Obligatorio**, la sesión termina.
* **Por organización:** 1 GB guardado de forma predeterminada. Cada fragmento cuenta medio kilobyte más de lo que
  guarda, por el coste de una fila. Cuando está lleno, las sesiones obligatorias no pueden iniciarse y las demás no se
  graban hasta que se eliminen grabaciones o se acorte la conservación.

En procy.sh los límites son 25 MB por sesión y 250 MB por organización.

Las grabaciones de escritorio cuentan aparte de las de terminal, con sus propios límites: 1 GB por sesión y 10 GB por
organización de forma predeterminada. Cada parte cuenta 256 bytes más de lo que guarda. Pasada la mitad de su límite,
una grabación de escritorio toma como máximo una imagen cada 2 segundos, y pasado el 80 %, cada 5 segundos, para que una
pantalla que cambia todo el tiempo llegue más tarde al límite. Una hora de escritorio ocupa desde unos pocos MB (trabajo
de oficina) hasta unos cientos de MB (vídeo o desplazamiento constante).

Cada grabación se cifra con una clave propia (AES-256-GCM), y esa clave con la clave del almacén seguro de la
organización. En un servidor autoalojado con un almacén seguro protegido por frase de contraseña, no se pueden hacer ni
reproducir grabaciones mientras el almacén seguro está bloqueado: con **Obligatorio**, los terminales no se inician en
ese caso.

Eliminar una grabación, a mano o por conservación, elimina sus fragmentos y su clave (y también los archivos de una
grabación de escritorio). Un servidor independiente sobrescribe al instante el espacio que ocupaban en `recordings.db`.
Postgres lo libera en su siguiente vacuum, que se ejecuta por sí solo. Las copias de seguridad de la base de datos
conservan una grabación hasta que esas copias caducan.

El servidor cuenta lo que guarda cada organización a medida que se escriben y eliminan grabaciones, y comprueba cada
hora el recuento con las propias grabaciones; una diferencia se corrige y se registra.

### Un recordings.db dañado {#a-damaged-recordingsdb}

Un servidor independiente cuyo `recordings.db` no se puede abrir arranca igualmente, porque también da acceso remoto. En
ese caso funciona sin grabaciones: no se graba ni se reproduce nada, los ajustes no se pueden cambiar, su registro
indica `RECORDINGS ARE UNAVAILABLE` con el motivo, y los ajustes de grabación de la organización muestran el problema.

Los terminales solo se rechazan donde la grabación no puede omitirse. El servidor guarda una copia del modo de cada
organización, con cuándo se eligió, junto a la base de datos: `recording-modes.json`, que se escribe cada vez que cambia
un ajuste y cada hora, y cada minuto mientras falla su escritura (los ajustes también lo muestran). Con la base de datos
ilegible:

| La copia indica | Terminales |
| --- | --- |
| Obligatorio | rechazados |
| Activado | abiertos, sin grabar, con un aviso |
| Desactivado, o la organización no figura en ella | abiertos, como antes |
| nada: la copia falta o está dañada | rechazados, ya que no se puede saber el modo |

Que falte la copia solo significa «desactivado» cuando `recordings.db` nunca se usó: no existía, está vacío o nunca
llegó a tener sus tablas (su creación falló, por ejemplo con el disco lleno). Un servidor escribe una copia vacía antes
de crear `recordings.db` por primera vez.

Para recuperarlo, restaura `recordings.db` desde una copia de seguridad, o apártalo para empezar sin grabaciones, y
reinicia el servidor. Antes de aceptar un terminal, el servidor compara la base de datos con la copia: para cada
organización prevalece el modo elegido en último lugar, de modo que ni una base de datos nueva ni una copia de seguridad
más antigua desactivan **Obligatorio**, y no se deshace un cambio hecho después de la copia de seguridad. Cuando no se
pueden distinguir por la hora, prevalece el modo más estricto. Un modo restaurado así queda en el registro
(`RECORDING MODE RESTORED`) y en el registro de auditoría.

Contra lo que la copia no puede proteger: **eliminar ambos**, `recordings.db` y `recording-modes.json`, o volver a una
versión del servidor anterior a la existencia de la grabación, hace que todas las organizaciones empiecen en
**Desactivado**. Incluye ambos archivos en tus copias de seguridad, y comprueba el ajuste después de un cambio así.

## Ajustes del servidor {#server-settings}

Los servidores autoalojados pueden cambiar los límites en `rportd.conf`:

```toml
[recordings]
  ## Este servidor no graba nada. Las organizaciones que exigen grabación no obtienen terminales aquí; las grabaciones
  ## hechas antes se pueden seguir reproduciendo y eliminando.
  #disabled = false
  ## Lo máximo que guarda una grabación, en MiB.
  #max_session_mb = 50
  ## Lo máximo de la salida de una sesión que se graba, en MiB, antes de la compresión.
  #max_session_output_mb = 1024
  ## Lo máximo que guardan todas las grabaciones de una organización, en MiB.
  #max_organization_mb = 1024
  ## El tiempo máximo que una organización puede conservar las grabaciones, en días.
  #max_retention_days = 3650
  ## La conservación de una organización que no ha elegido ninguna, en días.
  #default_retention_days = 90
  ## La conservación más corta que puede elegir una organización, en días: lo que tus normas exigen conservar.
  #min_retention_days = 1
  ## Imágenes de un escritorio por segundo como máximo: de 0.1 a 2.
  #desktop_rate = 1
  ## Lo máximo que guarda una grabación de escritorio, en MiB.
  #max_desktop_session_mb = 1024
  ## Lo máximo que guardan todas las grabaciones de escritorio de una organización, en MiB.
  #max_desktop_organization_mb = 10240
  ## La memoria que pueden ocupar todas las grabaciones de escritorio de este servidor, en MiB. Predeterminado: una cuarta
  ## parte de la memoria de la máquina, como mínimo 256.
  #desktop_memory_mb = 0
```

### Dónde se guardan las grabaciones de escritorio {#where-desktop-recordings-are-kept}

Servidor 0.38.0 y posteriores. Las grabaciones de escritorios remotos no se guardan en la base de datos: una hora puede
ocupar cientos de MB. Cada parte se cifra con la clave propia de la grabación antes de escribirse, así que quien pueda
leer el almacenamiento solo ve archivos cifrados.

```toml
[recordings]
  ## "directory", "gcs" o "none".
  #desktop_store = "directory"
  ## Para "directory": una ruta absoluta.
  #desktop_directory = "/var/lib/rport/desktop-recordings"
  ## Para "gcs": el bucket.
  #desktop_bucket = "<bucket>"
```

* **Un directorio** es el valor predeterminado en un servidor independiente: `desktop-recordings` en el directorio de
  datos. Los archivos y directorios se crean legibles solo para el usuario del servidor.
* **Un clúster** (`[storage] backend = "postgres"`) no guarda grabaciones de escritorio salvo que se configure un
  almacenamiento. Con `"directory"`, define `desktop_directory` y da a todos los nodos el mismo directorio compartido en
  esa ruta, por ejemplo un montaje NFS. El almacenamiento contiene un ID aleatorio (el archivo `store-id`), creado por
  el primer nodo que lo busca, para poder detectar un nodo que no comparte el directorio.
* **Un bucket de Google Cloud Storage** (`"gcs"`): el servidor usa la propia cuenta de servicio de la máquina y no
  guarda ninguna clave. La cuenta necesita `storage.objects.create`, `get`, `list` y `delete` en el bucket, por ejemplo
  con el rol Storage Object User. Mantén el bucket privado.

El servidor escribe una parte como máximo cada 10 segundos mientras cambia la pantalla, y con más frecuencia solo
mientras cambian más de 2 MiB en 10 segundos: unas 360 escrituras por hora grabada, unas 600 al desplazarse sin pausa,
ninguna mientras no cambia nada. En un bucket, eso supone como mucho unas décimas de céntimo por hora grabada en
operaciones de escritura. Cada 6 horas, un nodo lista el almacenamiento para eliminar los archivos que ninguna grabación
cuenta (al cabo de un día) y terminar las eliminaciones que se quedaron a medias.

Cuando se elimina una organización, los archivos de sus grabaciones de escritorio se eliminan antes que sus filas.

Al arrancar, el servidor escribe, lee y elimina un archivo de prueba en el almacenamiento. Si falla, registra un error
que indica qué falló, y no se pueden grabar escritorios en ese servidor hasta que se corrija y se reinicie el servidor.

Grabar un escritorio ocupa memoria mientras está en marcha: hasta unos 100 MiB para 1920x1080 y 315 MiB para 3840x2160,
la mayor parte solo mientras llega una imagen tan grande como la pantalla. Según las mediciones, un escritorio de
1920x1080 ocupaba unos 40 MiB, tres unos 105 MiB, y uno de 4096x2160 unos 140 MiB. El servidor reserva el máximo para
cada escritorio que graba, lo libera cuando termina la grabación (también una que falla mientras su escritorio sigue
abierto) y no graba más de los que caben en `desktop_memory_mb`: un servidor con 2 GB de memoria graba de forma
predeterminada cinco escritorios de 1920x1080 a la vez. Una pantalla mayor que 4096x2160 (más de lo que pide el sitio
web) no se graba.

Cada minuto, cada nodo de un clúster escribe el ID de su almacenamiento en la base de datos y lo compara con los ID que
escribieron los demás nodos activos. Un nodo que no escribe ninguno (recién arrancado, su almacenamiento no superó la
comprobación, sin almacenamiento, o en la versión 0.37) no cuenta. Cuando los ID difieren, como con un nodo añadido más
tarde con un directorio propio, siguen grabando los nodos que ven el almacenamiento que ve la mayoría de los nodos; en
caso de empate, la elección recae en un mismo almacenamiento de la misma forma en todos los nodos. Los demás registran
de qué nodos difieren, no graban escritorios y no abren ninguno que deba grabarse, hasta que se corrija. Si la base de
datos no responde, un nodo mantiene su última respuesta.

En un clúster, actualiza todos los nodos antes de activar la grabación: los nodos de una versión anterior no graban, ni
rechazan terminales o escritorios que deben grabarse. El ajuste de escritorios no se puede activar mientras un nodo
ejecute una versión anterior, o mientras un nodo vea otro almacenamiento. Un nodo que solo ejecuta el proceso de la API
no figura entre los nodos activos, así que no se puede comparar: dale el mismo almacenamiento. Un terminal se queda en
el nodo que lo abrió; con la afinidad de sesión del balanceador de carga, una conexión interrumpida vuelve a él
(consulta [el terminal](/docs/remote-access/terminal/)).
