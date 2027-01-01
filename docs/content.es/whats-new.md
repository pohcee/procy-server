---
title: "Novedades"
weight: 5
slug: whats-new
source_hash: 82585d8ed390b2e087ca8227098ca4934004b81926919f8e529c7662d18c1cd9
---
{{< toc >}}

Los cambios más importantes de Procy, empezando por los más recientes. Cada uno enlaza con la página que da los
detalles. Los clientes y dispositivos más antiguos siguen
funcionando con todos los cambios de esta lista: cuando una función necesita un cliente más reciente, se indica.

## Enero de 2027 {#january-2027}

### Conexiones directas: más rápidas, y Procy muestra dónde funcionan (beta) {#direct-connections-faster-and-procy-shows-where-they-work-beta}

Las [conexiones directas](/docs/devices/direct-connections/) son varias veces más rápidas a grandes distancias y cuando se pierden
paquetes, y alrededor del doble de rápidas en una red local rápida. En la lista de dispositivos y en el mapa, un icono dice qué
dispositivos pueden conectarse directamente. Procy usa lo que ha aprendido para perder menos tiempo cuando no hay vía directa. Una
**prueba de velocidad** compara los dos caminos desde tu navegador.

Los túneles desde páginas web ahora pueden pasar por Procy cuando no hay vía directa, cifrados de extremo a extremo, si tanto tú como
la aplicación lo permitís. Y una aplicación así puede configurar ella misma sus túneles: la apruebas una vez, y no introduces ninguna
clave.

Necesita el cliente de Procy 0.53.0 en los dispositivos, `procy` 1.18.0 en tu ordenador, y el servidor 0.53.0 si lo alojas tú.

## Diciembre de 2026 {#december-2026}

### Conexiones directas: túneles sin un servidor en medio (beta) {#direct-connections-tunnels-without-a-server-in-between-beta}

Los datos de un túnel ya pueden ir directamente entre sus dos extremos, cifrados de uno a otro, sin pasar por el servidor de
Procy. Procy solo pone en contacto a los dos. Funciona con los túneles entre dispositivos, con `procy ssh`, `scp`, `rsync`,
`sshfs`, `rdp` y `forward`, y con un nuevo tipo de túnel: desde las páginas de tu propia aplicación web hasta un programa de un
dispositivo.

Lo eliges para cada túnel, y para `procy` en la organización o en un comando: a través del servidor como siempre, directamente si
es posible o solo directamente. Todo se configura en Procy, y nada en los dispositivos. El mapa muestra las conexiones directas
como una línea recta entre los dos extremos, y cada dispositivo se puede comprobar y probar desde tu navegador. La mayoría de las
redes no necesitan cambios; en las demás se puede reenviar un puerto UDP al dispositivo. Nada cambia hasta que lo eliges.

Necesita el cliente de Procy 0.52.0 en los dispositivos, `procy` 1.17.0 en tu ordenador, y el servidor 0.52.0 si lo alojas tú.
Consulta [conexiones directas](/docs/devices/direct-connections/).

### Menos elementos de menú y pestañas de dispositivo {#fewer-menu-items-and-device-tabs}

Lo que usas junto está ahora en un mismo lugar. En el menú, **Comandos** reúne Ejecutar, Programaciones y la Biblioteca
de scripts; **Túneles**, los túneles y su actividad; **Auditoría**, el registro de auditoría y las Grabaciones; y **Uso y
facturación** es un solo elemento. La página de un dispositivo tiene 7 pestañas en lugar de 12: **Archivos** reúne la subida
de archivos, Unidades y Almacenamiento en la nube; **Comandos** incluye también las Programaciones; **Ajustes** contiene las
credenciales y los metadatos del dispositivo; y **Resumen** muestra lo que mostraba la pestaña Inventario. La consola de
operador y la página Ajustes están organizadas del mismo modo. Los enlaces y marcadores antiguos siguen funcionando.

### Copias de seguridad: copiar las de los dispositivos, una por semana (beta) {#backups-copy-the-backups-that-devices-make-and-keep-one-per-week-beta}

La nueva sección **Copias de seguridad** copia la copia de seguridad más reciente que un dispositivo ya hace en una
carpeta, como una copia nocturna, a tu propio bucket de Google Cloud Storage según una programación. Procy espera a que
la copia esté terminada, comprueba en el bucket que llegaron todos los archivos, conserva por defecto una copia por
semana durante 4 semanas (o las más recientes) y solo borra las copias que copió él mismo. No se borra nada mientras la
copia más reciente sea más pequeña de lo habitual, hasta que un administrador la acepte. Los administradores reciben un
correo cuando las copias dejan de llegar. Las copias de seguridad van a una ubicación de almacenamiento **de solo
añadir**: allí los dispositivos pueden añadir archivos, pero nunca cambiarlos ni borrarlos. Una ubicación ahora también
puede usar **La cuenta de Google de Procy** en lugar de una clave: das acceso a esa cuenta a tu bucket y etiquetas el
bucket con el id de tu organización. Las programaciones ahora pueden ejecutarse en su propia zona horaria, con
`CRON_TZ=`. Procy copia las copias de seguridad; no las hace. Requiere el cliente de Procy 0.50.0 en los dispositivos, y
el servidor 0.50.0 si lo alojas tú. Consulta [copias de seguridad](/docs/devices/backups/) y
[programaciones](/docs/automation/schedules/#time-zones).

### Perfiles de dispositivos: copias y unidades en la nube por dispositivo {#device-profiles-copies-and-cloud-drives-for-each-device}

Un [perfil de dispositivos](/docs/devices/device-profiles/#cloud-storage) ahora puede dar a cada uno de sus dispositivos copias al
almacenamiento en la nube y unidades en la nube: se configuran una vez, para todos los dispositivos de un grupo y los que se
añaden más tarde. Cada dispositivo que escribe recibe su propia carpeta en la ubicación de almacenamiento. Requiere el servidor
0.49.0 si lo alojas tú, y el cliente de Procy 0.44.0 en los dispositivos.

### Perfiles de dispositivos: un túnel para cada dispositivo {#device-profiles-a-tunnel-for-each-device}

Un [perfil de dispositivos](/docs/devices/device-profiles/#tunnels) ahora puede dar a cada uno de sus dispositivos un túnel
entre dispositivos: desde cada dispositivo hasta un servicio situado en otro lugar, o desde un lugar hasta un servicio en cada
dispositivo o detrás de él. Procy crea los túneles, da a cada uno su dirección y su puerto, sigue los cambios, y hace lo mismo
con los dispositivos que se añaden más tarde a un grupo. Requiere el servidor 0.48.0 si lo alojas tú, y el cliente de Procy
0.46.0 en los dispositivos (0.47.0 para escuchar en la dirección de red propia de cada dispositivo).

### Perfiles de dispositivos: ajustes para muchos dispositivos a la vez {#device-profiles-settings-for-many-devices-at-once}

La forma de monitorizar los dispositivos ahora se puede definir en Procy y no en el `rport.conf` de cada dispositivo. Un
**perfil de dispositivos** contiene los ajustes e indica para qué grupos y dispositivos es; Procy se lo envía en pocos
segundos, sin reiniciar nada, y también a los dispositivos que se añaden más tarde a un grupo. La nueva pestaña **Ajustes** de
un dispositivo muestra cada valor y de dónde viene, y los administradores pueden definir otra cosa solo para ese dispositivo.
Los perfiles también pueden medir la tarjeta de red con la ruta predeterminada, se llame como se llame en cada dispositivo.
Requiere el cliente de Procy 0.47.0 en los dispositivos, y el servidor 0.47.0 si lo alojas tú; los dispositivos con clientes
más antiguos siguen usando su archivo. `settings_from_server = false` en `[client]` rechaza los ajustes del servidor. Consulta
[perfiles de dispositivos](/docs/devices/device-profiles/).

### Los túneles entre dispositivos se configuran solo en Procy {#tunnels-between-devices-are-set-up-in-procy-alone}

Crear o cambiar un túnel entre dispositivos ya no requiere líneas en `rport.conf` ni reiniciar ninguno de los dos
dispositivos: lo introduces una vez y Procy lo configura en ambos dispositivos en pocos segundos. Requiere el cliente de
Procy 0.46.0 en los dispositivos, y el servidor 0.46.0 si lo alojas tú. Los dispositivos con clientes más antiguos
siguen funcionando con sus líneas, y las siguen necesitando para los túneles nuevos. Un dispositivo que no acepta
comandos ni conexiones de Procy tampoco recibe de él túneles entre dispositivos, y `from_server = false` en `[doors]`
fija los túneles de un dispositivo en su propio archivo. Consulta [túneles entre
dispositivos](/docs/remote-access/tunnels-between-devices/).

### Almacenamiento compartido para toda la organización (beta) {#shared-storage-for-the-whole-organization-beta}

Un único lugar de almacenamiento para todos los sitios y todas las personas de una organización. Los dispositivos copian
carpetas en él, cada uno en su propia carpeta, y las personas lo abren como unidad en su propio ordenador Windows o
Linux con `procy mount shared`, en lugar de conectar una unidad en cada dispositivo. Los administradores dan a los
grupos de usuarios acceso de solo lectura o de lectura y escritura a carpetas, ven quién lo tiene abierto y pueden
desconectarlo, y restauran archivos eliminados o sobrescritos. Se guarda en tu propio bucket de Google Cloud Storage o
en el **almacenamiento de Procy**, una carpeta en un bucket que gestiona Procy, con un límite de tamaño, para
organizaciones sin cuenta de Google Cloud; los operadores de Procy lo activan, y los administradores pueden solicitarlo.
Como en el almacenamiento en la nube, los archivos van directamente entre los dispositivos o los ordenadores de las
personas y Google, nunca a través de Procy. Necesita el servidor 0.45.0 si lo alojas tú mismo, y `procy` 1.16.0.
Consulta el [almacenamiento compartido](/docs/remote-access/shared-storage/).

### Funciones que activan los operadores {#features-that-the-operators-turn-on}

Las funciones que les cuestan a los operadores por organización, el almacenamiento de Procy y las grabaciones de
escritorios remotos, ahora las activan ellos para cada organización. Las organizaciones que ya graban escritorios
remotos siguen haciéndolo. Donde una de estas funciones está desactivada, los administradores ven **Lo activan los
operadores de Procy** y pueden solicitarla. Los operadores responden en la consola o con `procy operator`. Los
servidores autoalojados sin operadores tienen todas las funciones activadas. Consulta las [funciones que activan los
operadores](/docs/self-hosting/multi-tenancy/#operator-enabled-features).

### Copiar carpetas a Google Cloud Storage y usar un bucket como unidad (beta) {#copy-folders-to-google-cloud-storage-and-use-a-bucket-as-a-drive-beta}

Los dispositivos ahora pueden copiar una carpeta, o una unidad compartida de su red, a un bucket de tu propio Google Cloud Storage: en un
sentido, o en ambos sentidos con eliminaciones, de forma programada y, si quieres, dentro de una franja diaria. Una primera copia grande no es problema:
los archivos sin cambios nunca se vuelven a enviar, las subidas interrumpidas continúan donde se detuvieron, y una ejecución que eliminaría muchos
archivos, o todo porque una carpeta se ha quedado vacía de repente, se detiene y pregunta primero. Las copias solo eliminan archivos que han copiado
ellas mismas, y dos copias o unidades que escriben no pueden compartir una carpeta de un bucket. Un dispositivo también puede tener una **unidad
en la nube**, una letra de unidad o carpeta cuyo contenido es un bucket, con una caché local como gcsfuse, para que sus programas guarden en la nube
sin tener que cambiarlos. El contenido de los archivos va directamente entre tu dispositivo y tu bucket de Google Cloud Storage; los servidores de Procy
nunca lo reciben. Configúralo en **Ajustes → Almacenamiento en la nube** y en la pestaña **Almacenamiento en la nube** del dispositivo. La página Túneles
ahora muestra las unidades conectadas, las unidades en la nube y las copias en el mapa, y en una lista **Unidades**.
Necesita el cliente de Procy 0.44.0 en el dispositivo (y el servidor 0.44.0 si lo alojas tú mismo); `procy` 1.15.0 añade `procy
storage`. Los clientes más antiguos siguen funcionando y no lo reciben. Consulta [almacenamiento en la nube](/docs/remote-access/cloud-storage/) y [el
lado del dispositivo](/docs/devices/cloud-storage/).

### Conexiones que sobreviven a un reinicio {#connections-that-survive-a-restart}

`procy ssh`, `scp`, `rsync`, `rdp`, `forward` y `connect` ahora continúan tras una breve interrupción: el servidor se reinicia por una
actualización, el dispositivo se reconecta o tu equipo cambia de red. El shell sigue siendo el mismo y una copia continúa donde
estaba. El dispositivo mantiene la conexión abierta durante 90 segundos, algo que sus ajustes pueden cambiar o desactivar. Cada vez,
tu acceso se comprueba de nuevo como si fuera una conexión nueva. Requiere `procy` 1.13.0 y el cliente de Procy 0.42.0 en el dispositivo, o
versiones posteriores; con versiones anteriores, las conexiones funcionan como antes. Las unidades, los terminales y
escritorios del sitio web y los túneles entre
dispositivos todavía no continúan. Consulta [conexiones que continúan tras una
interrupción](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break).

### procy vuelve a intentarlo por sí solo {#procy-tries-again-by-itself}

Cuando el servidor o el dispositivo desaparecen un momento, `procy` 1.13.0 espera hasta un minuto en lugar de fallar, y
`procy forward` sigue escuchando. Un shell perdido se vuelve a abrir como uno nuevo y una copia empieza de nuevo. Un comando nunca
se ejecuta dos veces. Funciona con cualquier servidor y dispositivo. Consulta [cuando el servidor o el dispositivo desaparecen un
momento](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment).

### Los túneles vuelven en un clúster {#tunnels-come-back-on-a-cluster}

En un clúster, un túnel abierto en el sitio web o a través de la API ahora vuelve cuando su dispositivo se reconecta después de que
se reiniciara un proceso de dispositivos, por ejemplo durante una actualización, o cuando el dispositivo pasa a otro nodo. Antes había que
volver a abrirlo. Conserva su puerto siempre que puede y se comprueba de nuevo como si se abriera en ese momento: uno que se había cerrado,
que había caducado o que los puertos públicos de la organización ya no permiten sigue cerrado. Consulta [cuando el dispositivo
se reconecta](/docs/remote-access/managing-tunnels/#when-the-device-reconnects).

### Procy en tu idioma {#procy-in-your-language}

El sitio web, el inicio de sesión, el portal y los controles de los visores ahora también están disponibles en alemán, francés, español, portugués
de Brasil, japonés e italiano. Procy arranca en el idioma de tu navegador; elige otro en la página de inicio de sesión
o en **Perfil**, y te acompaña en tus otros navegadores. Esta documentación está en los mismos
idiomas, salvo la referencia de la API. La línea de comandos y los programas de tus dispositivos siguen en inglés.

Los correos de Procy también: registro, códigos de inicio de sesión y de doble factor, invitaciones, solicitudes de acceso, avisos de facturación y de
eliminación. Cada miembro recibe el idioma de su perfil; los administradores definen el idioma de la organización para todos
los demás, y un registro hecho en otro idioma empieza con ese idioma. Consulta [idiomas de los
correos](/docs/self-hosting/multi-tenancy/#languages-of-the-emails).

### Ve quién puede acceder a un dispositivo y da acceso en dos clics {#see-who-can-reach-a-device-and-give-access-in-two-clicks}

La pestaña Resumen de cada dispositivo tiene una tarjeta **Acceso**: quién puede acceder al dispositivo y por qué (administradores, grupos de usuarios
a través de un grupo de dispositivos o la lista propia del dispositivo), con **Dar acceso** para añadir un grupo de usuarios a la lista propia del dispositivo.
La tarjeta **Grupos de dispositivos** indica por qué el dispositivo está en cada grupo y permite a los administradores añadirlo a grupos
de dispositivos elegidos o quitarlo de ellos. Quienes no son administradores ven cómo acceden a él. Consulta
[Quién puede acceder a un dispositivo](/docs/devices/who-can-reach-a-device/).

### Grupos de dispositivos y grupos de usuarios, editados donde los buscarías {#device-groups-and-user-groups-edited-where-youd-look-for-them}

Los grupos de clientes ahora se llaman **Grupos de dispositivos** en el sitio web (la API mantiene «client groups»). El editor de un grupo
elige los dispositivos uno a uno, por etiqueta o mediante reglas, incluida la nueva regla de rótulos, y muestra una
vista previa de los dispositivos que coinciden
antes de guardar. La página de un grupo de usuarios muestra y cambia sus miembros, sus permisos y los grupos de dispositivos a los que puede acceder.
Eliminar un grupo de usuarios lo quita de todos los grupos de dispositivos y dispositivos. **Acceso de clientes** ahora
se llama **Credenciales de dispositivo**.
Consulta [Grupos de dispositivos](/docs/devices/client-groups/).

### Procy conserva las etiquetas y los rótulos {#tags-and-labels-are-kept-by-procy}

Puedes cambiar las etiquetas y los rótulos de un dispositivo mientras está sin conexión. El archivo de atributos de un
dispositivo ahora solo aporta sus etiquetas y
rótulos la primera vez que se conecta; a partir de ahí, Procy los conserva, y cambiar el archivo en el dispositivo ya no los
modifica. Tus dispositivos no necesitan ninguna actualización. Consulta [Etiquetas y rótulos](/docs/devices/attributes/).

### procy ssh inicia sesión con tus claves SSH de Procy {#procy-ssh-signs-in-with-your-ssh-keys-in-procy}

`procy ssh`, `procy scp` y `procy rsync` pueden iniciar sesión con una clave SSH que guardas en Procy, de modo que un equipo no necesita una copia de
la clave privada. Activa **procy ssh puede iniciar sesión con esta clave** para la clave: las claves generadas lo tienen
activado y las importadas, desactivado. La
clave se queda en el servidor, que solo firma un inicio de sesión en un dispositivo al que puedes conectarte en ese momento, y registra cada
firma en el registro de auditoría. Requiere `procy` 1.12.0 o posterior, con la sesión iniciada mediante `procy login`; los tokens de API no pueden usar tus
claves. Tus dispositivos no necesitan ninguna actualización. Consulta [Usar con procy ssh](/docs/remote-access/terminal/#use-with-procy-ssh).

### Grabaciones de escritorios remotos {#recordings-of-remote-desktops}

Una organización puede grabar los escritorios remotos abiertos en el sitio web y reproducirlos allí, igual que los terminales: desactivado,
cuando sea posible u obligatorio. Una grabación contiene imágenes de la pantalla, aproximadamente una por segundo, y el puntero; no se graban las teclas
pulsadas, el portapapeles ni el sonido. La persona ve que el escritorio se está grabando. Las grabaciones se cifran
con la clave propia de la organización y se eliminan pasado el tiempo que definas. Está desactivado hasta que un administrador lo activa, y
tus dispositivos no necesitan ninguna actualización. Las conexiones con `procy rdp`, los túneles y VNC no se graban. Consulta
[Grabar escritorios remotos](/docs/remote-access/session-recording/#remote-desktops).

### Aprobaciones para un escritorio remoto grabado {#approvals-for-a-recorded-remote-desktop}

Una aprobación ahora puede ser para un escritorio remoto grabado en el sitio web, o para un terminal grabado y un escritorio
grabado a la vez. El escritorio siempre se graba, también donde la organización no graba escritorios, y termina cuando se detiene la
grabación o cuando termina la aprobación. Su portapapeles está desactivado en ambos sentidos, ya que no se graba. No se abre nada más con
él: ni túnel, ni VNC, ni `procy rdp`. Un grupo de clientes puede permitir
terminales grabados, escritorios grabados o ambos. Consulta [Solo escritorio remoto
grabado](/docs/remote-access/access-requests/#recorded-remote-desktop-only).

### Se avisa a los operadores de los nuevos operadores {#operators-are-told-of-new-operators}

Cuando se añade, invita, renombra o quita a un operador de la plataforma, en el sitio web, a través de la API o en la línea de
comandos del servidor, todos los demás operadores reciben un correo: quién lo hizo, a quién, cuándo y cómo deshacerlo. También se avisa
al operador quitado, y a uno renombrado en ambas direcciones. No se puede desactivar. Un registro nunca se apropia de la cuenta del último
operador. Consulta [se avisa a los operadores de los nuevos
operadores](/docs/self-hosting/multi-tenancy/#the-operators-are-told-of-new-operators).

El dato **Out** del resumen de operadores y el tráfico de cada servidor ahora cuentan una sola vez, y no dos, los terminales, escritorios y unidades del
sitio web. Las cifras anteriores a la actualización se quedan como estaban.

### Los operadores ven lo que cuesta cada organización {#operators-see-what-each-organization-costs}

El resumen de operadores estima el coste mensual de cada organización a partir de su tráfico y su almacenamiento, grabaciones incluidas,
con los precios que definas, y lo exporta como archivo CSV. Consulta [Estimaciones de costes para
operadores](/docs/self-hosting/payment-provider/#cost-estimates-for-operators).

### Google y Microsoft, en igualdad {#google-and-microsoft-side-by-side}

Todo lo que puedes hacer con una cuenta de Google lo puedes hacer con una cuenta profesional o educativa de Microsoft: registrarte, iniciar sesión, aceptar
una invitación y gestionar un servidor como operador de la plataforma. Tu perfil muestra tus **Formas de iniciar sesión**, donde puedes añadir una
segunda cuenta que abre el mismo usuario de Procy. No se aceptan cuentas personales de Microsoft. Los operadores ahora añaden y quitan
a otros operadores en el sitio web. Consulta [Iniciar sesión con Google o Microsoft](/docs/self-hosting/oidc/).

### Agentes de IA, dentro de los límites que definas {#ai-agents-within-limits-you-set}

Un agente de IA, como Claude o un asistente de tu editor, puede hacer unas pocas cosas elegidas en tus dispositivos y nada más.
Un administrador le publica scripts y peticiones web, en dispositivos elegidos uno a uno. Las llamadas arriesgadas esperan la aprobación de
una persona, cada llamada queda en el registro de auditoría y un solo interruptor detiene a todos los agentes. Está
desactivado hasta que un administrador lo activa.
Consulta [Agentes de IA](/docs/automation/agent-access/).

### Los túneles entre dispositivos admiten conmutación por error {#tunnels-between-devices-can-fail-over}

Un túnel puede tener varios dispositivos de entrada y de salida. Cuando uno falla, las conexiones nuevas pasan por otro; las conexiones que
estaban abiertas a través de él terminan, y la aplicación tiene que volver a conectarse. Requiere el cliente 0.36.0 o posterior en los
dispositivos del túnel. Consulta [Conmutación por error](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices).

### Aprobaciones solo para un terminal grabado {#approvals-for-a-recorded-terminal-only}

Para un grupo de clientes que requiere aprobación, los administradores pueden permitir únicamente un terminal grabado en el navegador: sin
grabación, no hay sesión. Consulta [Solo terminal grabado](/docs/remote-access/access-requests/#recorded-terminal-only).

### Solicitudes de acceso: acceso aprobado y limitado en el tiempo {#access-requests-time-limited-approved-access}

Los administradores pueden exigir aprobación para los dispositivos de un grupo de clientes. Entonces, quienes no son administradores solicitan
acceso con un motivo, alguien del grupo de aprobadores lo permite durante un tiempo determinado y el acceso termina solo cuando se acaba
ese tiempo. Esto abarca el sitio web y los comandos `procy`. Los puertos públicos están cerrados en esos dispositivos, y cada solicitud y
decisión queda en el registro de auditoría. Los túneles entre dispositivos que configuran los administradores siguen funcionando.

Los grupos sin este ajuste funcionan como antes. Consulta [Solicitudes de acceso](/docs/remote-access/access-requests/).

### Grabaciones de terminales del navegador {#recordings-of-browser-terminals}

Una organización puede grabar los terminales que sus miembros abren en el sitio web y reproducirlos más tarde. Está desactivado hasta que un
administrador lo activa: **Grabar cuando sea posible** u **Obligatorio** (sin grabación, no hay terminal). La persona ve que la
sesión se está grabando.

Las grabaciones muestran lo que había en la pantalla. Las conexiones a través de `procy` y los túneles están cifrados hasta el dispositivo y no se pueden
grabar. Consulta [Grabar terminales y escritorios remotos](/docs/remote-access/session-recording/).

### Se te avisa cuando un operador obtiene acceso {#you-are-told-when-an-operator-gets-access}

Cuando un operador de la plataforma (en procy.sh, las personas que lo gestionan) se une a tu organización, añade o quita a un administrador,
mueve un dispositivo hacia dentro o hacia fuera, o descarga su exportación, tus administradores reciben un correo. Los
operadores no pueden desactivarlo. Consulta
[Organizaciones](/docs/hosted/organizations/).

### Varios proveedores de inicio de sesión en un servidor {#several-sign-in-providers-on-one-server}

Un servidor autoalojado puede ofrecer más de un proveedor de inicio de sesión, por ejemplo Google, Microsoft y el tuyo propio, y una
organización puede tener miembros de cada uno. Consulta [Iniciar sesión con OpenID Connect](/docs/self-hosting/oidc/).

### Conexiones con tu inicio de sesión, de forma predeterminada {#connections-through-your-sign-in-by-default}

Acceder a un dispositivo ya no requiere un puerto en internet. `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp`,
[`procy forward`](/docs/remote-access/connecting-with-procy/#forward-a-port) y `procy connect` pasan por tu inicio de sesión
en Procy, solo por el puerto 443 saliente, también a través de un proxy. Procy comprueba quién eres, tu organización y tu
acceso al dispositivo en cada conexión.

- Con un dispositivo que tiene el cliente 0.31.0 o posterior, la conexión está cifrada desde `procy` en tu equipo hasta el
  dispositivo: los servidores de Procy retransmiten este tráfico cifrado y no ven su contenido. Esto no se aplica al terminal y al escritorio
  remoto del sitio web, a las unidades ni a los túneles de puerto. `--end-to-end` rechaza cualquier otro tipo de conexión.
- La [actividad de túneles](/docs/remote-access/tunnel-activity/#person-and-encryption) muestra quién se conectó y si la
  conexión estaba cifrada hasta el dispositivo.

Consulta [Conectarse con procy](/docs/remote-access/connecting-with-procy/).

### Puertos públicos: tú decides por organización {#public-ports-your-choice-per-organization}

Un túnel de puerto es un puerto público: cualquiera puede intentar conectarse a él, y solo su lista de IP le impide el paso. Los administradores
ahora eligen en **Ajustes → Organización → Puertos públicos** si su organización los tiene o no: **Desactivado**,
**Con una lista de IP** o **Abiertos a todos**.

- En procy.sh, **las organizaciones nuevas empiezan con Desactivado**: las personas se conectan con su inicio de sesión. Las organizaciones que ya existían
  mantienen su ajuste hasta que un administrador lo cambie.
- Con los puertos desactivados, el sitio web muestra el comando `procy` que funciona en lugar del formulario de túnel.

Consulta [Puertos públicos](/docs/hosted/organizations/#public-ports).

### Los dispositivos deciden qué aceptan {#devices-decide-what-they-accept}

La configuración propia de un dispositivo puede rechazar las conexiones que el servidor establece en su nombre o las conexiones de personas. Procy lo respeta
e indica el motivo, y los comandos `procy` se detienen sin intentar entrar por otra vía. `procy status --switches` muestra lo que permite
un equipo: conectarse hacia fuera, aceptar conexiones, ser gestionado. Consulta
[Qué acepta el dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts).

### Túneles entre dispositivos {#tunnels-between-devices}

La página Túneles ahora tiene dos tipos de túnel: **A un dispositivo**, como antes, y **Entre dispositivos**. Un túnel entre
dispositivos permite que los programas de una sede accedan a un servicio de otra, por ejemplo los terminales de un
almacén que acceden a su servidor ERP, a través de
los clientes de Procy de ambos lados. Los servidores de Procy retransmiten este tráfico cifrado y no ven su contenido. No se abre nada
en internet, y las configuraciones de ambos dispositivos deben coincidir.

Los túneles entre dispositivos están activados de forma predeterminada con el cliente 0.34.0 o posterior, en cuanto la configuración de un dispositivo tiene las
líneas de un túnel. Consulta [Túneles entre dispositivos](/docs/remote-access/tunnels-between-devices/) y el
[ejemplo completo](/docs/remote-access/tcp-tunnel/).

### Un único programa `procy` {#one-procy-program}

Todos los comandos `procy` son ahora un solo programa, en Linux, macOS, FreeBSD y Windows, con los mismos nombres, opciones y códigos
de salida que antes.

- Ya no necesita `jq` ni `curl`, y el instalador solo instala otros paquetes cuando se lo pides.
- Funciona a través de proxies, también SOCKS5 y proxies que inspeccionan HTTPS.
- En Windows, `procy.exe` tiene todos los comandos excepto `rsync` y `sshfs`. El escritorio remoto, el reenvío de puertos y las unidades no necesitan
  SSH, ni en tu equipo ni en el dispositivo.
- `procy service` gestiona el cliente de Procy del equipo en el que se ejecuta: estado, inicio y parada, registros, actualización y
  desinstalación.

Consulta [procy-cli](/docs/api-and-cli/cli/) y [procy en un dispositivo](/docs/devices/procy-on-a-device/).

### Unidades (beta) {#drives-beta}

`procy mount` conecta una carpeta de un dispositivo, o un recurso compartido de Windows al que llega un dispositivo, como una unidad en tu propio equipo,
en Linux y Windows. No hay que compartir nada en internet. Consulta [Unidades](/docs/remote-access/drives/).

### Más fiable {#more-reliable}

- Un dispositivo conectado ya no aparece sin conexión después de que se reanude su conexión (servidor 0.33.1).
- El enlace entre el servidor y los dispositivos es más rápido (servidor 0.30.4).
- Las credenciales de los dispositivos ya no se muestran en la API ni en los registros (servidor 0.30.4).
