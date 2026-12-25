---
title: "Solicitudes de acceso"
weight: 13
slug: access-requests
source_hash: a92503241853b4ccdab5af53b17a5666f65b6048c8002ba5260f56ec17419a4c
---
{{< toc >}}

Las solicitudes de acceso permiten que una sede decida cuándo puede alguien llegar a sus dispositivos. Actívalas para un [grupo de dispositivos](/docs/devices/client-groups/) (un client group en la API), indica el grupo de usuarios cuyos miembros aprueban y, a partir de ese momento, las personas que no son administradores solo llegan a esos dispositivos mientras alguien de ese grupo ha aprobado una solicitud: durante un tiempo determinado, por un motivo que dieron y con cada paso en el registro de auditoría.

Esto encaja con dispositivos que mantiene un proveedor o un equipo de soporte pero que son propiedad de la sede, por ejemplo máquinas de una fábrica o de una sucursal bancaria: el proveedor conserva su cuenta y sus derechos habituales, y la sede conserva la decisión sobre cuándo los usa.

## Activarlas para un grupo de dispositivos {#turn-it-on-for-a-client-group}

Los administradores abren **Ajustes → Grupos de dispositivos**, editan un grupo y activan **Requiere aprobación** con:

- **Quién aprueba**: el grupo de usuarios cuyos miembros deciden las solicitudes. Los administradores también pueden decidirlas siempre. Si lo dejas vacío, solo deciden los administradores.
- **Aprobación más larga**: el tiempo máximo que puede conceder una aprobación, de 5 minutos a 7 días (4 horas salvo que lo cambies).
- **Solo sesiones grabadas** (opcional): las aprobaciones de los dispositivos del grupo permiten un terminal grabado en el navegador, un escritorio remoto grabado en el sitio web, o ambos, y nada más. Consulta [Solo terminal grabado](#recorded-terminal-only) y [Solo escritorio remoto grabado](#recorded-remote-desktop-only).

Los grupos sin este ajuste se comportan exactamente igual que antes. Un dispositivo que está en varios grupos con el ajuste necesita aprobación una sola vez; se aplica la aprobación más larga más corta de esos grupos, y solo puede decidir alguien que esté en el grupo de personas que aprueban de todos ellos (o un administrador). Solo esas personas reciben el correo.

Solo los administradores ven quiénes aprueban en un grupo y quién estableció el ajuste; los demás ven qué grupos requieren aprobación y durante cuánto tiempo como máximo.

### Hacer que el grupo coincida en algo que el dispositivo no puede cambiar {#match-the-group-on-something-the-device-cant-change}

Los grupos de dispositivos seleccionan los dispositivos según lo que estos informan de sí mismos (nombre, nombre de host, sistema operativo, direcciones, versión del cliente) o según lo que guarda Procy (ID de cliente, credencial de dispositivo, etiquetas y rótulos). El acceso a todo el dispositivo (un shell, comandos, una aprobación para SSH o escritorio remoto) permite a alguien cambiar lo que informa un dispositivo, por ejemplo su nombre de host. Las etiquetas y los rótulos los [guarda Procy](/docs/devices/attributes/): el archivo de atributos del dispositivo solo los establece en su primera conexión, y editarlo después no cambia nada. Para un grupo que requiere aprobación, **haz que coincida en ID de cliente, credenciales de dispositivo, etiquetas o rótulos**, no en nombre, nombre de host, sistema operativo, direcciones o versión. El editor de grupos de dispositivos avisa cuando un grupo que requiere aprobación solo coincide en lo que informan los dispositivos.

Procy no permite que un cambio así saque un dispositivo del grupo. Una vez que un dispositivo ha coincidido con un grupo que requiere aprobación, sigue necesitando aprobación según el ajuste de ese grupo, también cuando lo que informa ya no coincide, hasta que un administrador lo libera. Esto se mantiene a través de reconexiones, reinicios del servidor y nodos, para un dispositivo que estaba desconectado cuando cambió, y para un dispositivo que se elimina y vuelve con el mismo ID de cliente. El servidor registra con qué coincide un dispositivo cuando se conecta, antes de abrir un puerto público y cada minuto, de modo que también queda retenido un dispositivo que entra en un grupo y vuelve a salir entre dos de esas comprobaciones.

La credencial del dispositivo (su ID de autenticación de cliente) también retiene. Alguien con root en un dispositivo retenido podría iniciar el cliente con un nuevo ID de cliente y las mismas credenciales, como un dispositivo que no coincide con nada, y un dispositivo reinstalado con un nuevo ID de cliente inicia sesión de la misma forma. Un dispositivo añadido más tarde con la credencial de un dispositivo de este grupo queda retenido hasta que un administrador lo libera: cada ID de cliente que inicia sesión por primera vez con esa credencial después de que el dispositivo se convirtiera en miembro, desde su primera comprobación. Una credencial que ya usaban otros dispositivos cuando el dispositivo se unió no retiene a nadie: Procy no puede distinguir esos dispositivos entre sí. Da a cada dispositivo de un grupo que requiere aprobación su propia credencial. **Añadir dispositivo** en el sitio web lo hace: crea una credencial nueva para cada dispositivo. Una credencial se comparte cuando instalas con una existente (**Instalar** en una credencial de Credenciales de dispositivo), usas el único `auth =` de la configuración del servidor (consulta [autenticación de clientes](/docs/self-hosting/client-authentication/)) o instalas muchos dispositivos desde un script con una sola credencial. El editor de grupos de dispositivos te lo recuerda cuando activas la aprobación. Varios dispositivos retenidos a través de una misma credencial se pueden liberar juntos en el editor de grupos de dispositivos.

Cada minuto, el servidor busca dispositivos que ya no coinciden con un grupo en el que están retenidos, o que están retenidos por una credencial. Registra cada uno en el registro de auditoría (`client.access_request` `hold`, como máximo 10 entradas al día por dispositivo y grupo, para un dispositivo que cambia una y otra vez) y envía un correo a los administradores: un correo por comprobación con la lista de dispositivos, y cada dispositivo y grupo como máximo una vez al día. Los administradores ven esos dispositivos en el editor de grupos de dispositivos y en la tarjeta **Acceso** del dispositivo («Ya no coincide con el grupo y sigue necesitando aprobación»), con **Liberar**: a partir de ahí, el dispositivo solo necesita aprobación según el grupo mientras coincida con él. La liberación se registra como `release`. Un dispositivo que vuelve a coincidir con el grupo no necesita liberación.

Lo que cambian los propios administradores surte efecto al instante, sin liberación, siempre que Procy pueda distinguirlo de un cambio hecho por el dispositivo:

- **editar las reglas del grupo**: un dispositivo que coincidía con las reglas antiguas y no coincide con las nuevas sale del grupo. Un dispositivo que ya había dejado de coincidir por sí mismo con las reglas antiguas sigue retenido;
- **las etiquetas y los rótulos que un administrador cambia en el sitio web o a través de la API**: el dispositivo sale de los grupos con los que coincidía antes del cambio y con los que no coincide después;
- **desactivar el ajuste o eliminar el grupo**: todos los dispositivos salen de él. Al volver a activarlo, se empieza con los dispositivos que coinciden en ese momento.

Ambas ediciones registran en el registro de auditoría como `release` los dispositivos que liberan. Cualquier otra cosa que haga que un dispositivo deje de coincidir, como un nombre, un nombre de host o una dirección nuevos, cuenta como un cambio hecho por el dispositivo.

A través del propio Procy, alguien que no es administrador no puede cambiar las etiquetas o los rótulos de un dispositivo para que salga de un grupo que requiere aprobación: el servidor rechaza el cambio. La lista propia de grupos de usuarios del dispositivo, su credencial de dispositivo, los grupos de dispositivos y mover un dispositivo a otra organización son solo para administradores.

Un grupo que coincide en el estado de conexión sigue requiriendo aprobación para sus dispositivos mientras están desconectados. Las solicitudes de acceso no se rigen por el estado de conexión, así que un grupo cuya única regla es el estado de conexión abarca todos los dispositivos de la organización: el editor de grupos de dispositivos avisa de ello.

En un servidor con varios nodos, actualiza todos los nodos y concede al rol de dispositivos su nuevo permiso con `rportd migrate --grant-device-to` (consulta [Postgres](/docs/self-hosting/postgres/#upgrades)) antes de activar el ajuste: hasta entonces el servidor se niega a guardarlo, porque un nodo que no puede leerlo no lo comprobaría. El servidor sabe en aproximadamente un minuto que se ha actualizado el último nodo; los nodos de una versión anterior ni comprueban las aprobaciones ni registran con qué coinciden los dispositivos.

Los procesos de dispositivos atienden a los dispositivos de todas las organizaciones, así que el permiso del rol de dispositivos recibe la organización como argumento: lee qué grupos de dispositivos de una organización requieren aprobación y si un dispositivo está retenido, y registra que un dispositivo coincide con un grupo así. Nunca lee solicitudes ni aprobaciones, no termina una pertenencia ni libera un dispositivo. Un proceso de dispositivos comprometido podría, como mucho, hacer que dispositivos de otra organización necesiten aprobación, hasta que un administrador los libere.

## Qué requiere una aprobación {#what-needs-an-approval}

Para una persona que no es administradora, en un dispositivo que requiere aprobación, el servidor comprueba que haya una aprobación en curso antes de cada una de estas acciones:

- sesiones remotas en el navegador (terminal, escritorio remoto, VNC), unidades y el panel de archivos;
- `procy connect` y todo lo que se basa en él (`procy ssh`, `procy scp`, `procy rdp`, `procy forward`, `procy mount`);
- comandos, scripts y entradas de la biblioteca ejecutados en el dispositivo, y subidas de archivos a él;
- la configuración de túneles del dispositivo y otras acciones sobre el dispositivo;
- los valores guardados en el almacén seguro para el dispositivo (sus contraseñas): una persona que no es administradora solo los ve, los cambia o los añade con una aprobación de todo el dispositivo. Los valores que no son de ningún dispositivo, y los de otros dispositivos, funcionan como antes. Mientras cualquier grupo de dispositivos de la organización requiera aprobación, los valores guardados para un dispositivo que ya no existe son solo para administradores, si el dispositivo estaba retenido en un grupo o tenía una solicitud; los de otros dispositivos funcionan como antes.

Las personas siguen viendo el dispositivo en su lista y sus detalles, para poder solicitar acceso. Nada más cambia para ellas: una aprobación solo abre lo que ya permiten sus derechos habituales y su acceso a dispositivos; nunca añade derechos.

Una aprobación de un servicio permite a quien la tiene iniciar sesión en ese servicio, también con una contraseña guardada para el dispositivo, pero no guardar una contraseña ni aceptar una clave de host para el dispositivo: eso requiere una aprobación de todo el dispositivo. Eso incluye la primera clave de host (o certificado de escritorio remoto) que Procy ve para un servicio: una aprobación de un servicio no puede darle confianza, así que la sesión se detiene y lo indica. Pide a un administrador que se conecte primero una vez al dispositivo, para que Procy conozca la clave, o solicita todo el dispositivo. Una aprobación para SSH o escritorio remoto equivale en la práctica a acceso a todo el dispositivo, ya que da un shell o un escritorio en él.

Algunas cosas no pueden comprobar una aprobación, así que se rechazan en los dispositivos que la requieren:

- **Los túneles públicos** (un puerto del servidor abierto a cualquiera que esté en su ACL, haya iniciado sesión o no) están desactivados para esos dispositivos, para todo el mundo, administradores incluidos, y también los túneles que pide la propia configuración de un dispositivo. Al activar el ajuste se cierran los que ya estén abiertos (la respuesta los enumera), y el servidor cierra los que se abran después, en menos de un minuto, por ejemplo cuando un dispositivo se une al grupo. Cada uno queda en el registro de auditoría como `client.tunnel` `delete` con el motivo `access_requests`. Usa en su lugar `procy forward` o `procy connect`, que comprueban la aprobación en cada conexión.
- **Las programaciones** creadas por personas que no son administradoras no pueden tener como destino esos dispositivos, y una programación que llega a uno se rechaza en el momento en que se ejecutaría y registra el motivo.

Los [túneles entre dispositivos](/docs/remote-access/tunnels-between-devices/) que configuran los administradores siguen funcionando: son una conexión permanente entre dos dispositivos, no el uso de una persona. Pero quien llega a la entrada de un túnel llega al servicio situado detrás de un dispositivo que requiere aprobación sin pedirla. Al activar el ajuste se enumeran esos túneles (`doors_into_devices`), y Procy avisa sobre ellos y cuando creas uno nuevo. Revísalos. Un túnel con [conmutación por error](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices) aparece cuando cualquiera de sus dispositivos de salida requiere aprobación, también uno adicional (`exit_client_ids`).

Los administradores conservan el acceso sin solicitud, salvo los túneles públicos.

## Solo terminal grabado {#recorded-terminal-only}

Una aprobación puede ser **solo de terminal grabado**. Con ella, la persona puede abrir el terminal del dispositivo en el navegador, y nada más en el dispositivo: ni panel de archivos, comandos, scripts, entradas de la biblioteca, programaciones, subidas, unidades, escritorio remoto o VNC, `procy connect` (ni `procy ssh`, `procy scp`, `procy forward`, `procy mount`), túneles, valores del almacén seguro del dispositivo, ver o guardar una contraseña, confiar en una nueva clave de host, ni el script que añade una clave SSH. El terminal puede iniciar sesión con una contraseña guardada para el dispositivo, sin mostrarla, o con la propia clave SSH de la persona, como cualquier terminal. Una aprobación de todo el dispositivo permite al terminal grabado llegar a cualquier servidor SSH al que el dispositivo pueda llegar y cuya clave de host un administrador ya haya aceptado para ese dispositivo; una para un servidor SSH, solo a ese servidor.

El terminal siempre se [graba](/docs/remote-access/session-recording/), sea cual sea el ajuste de grabación de la organización, también cuando está en **Desactivado**. Si la grabación no puede empezar (el almacén seguro está bloqueado, las grabaciones están llenas, su almacenamiento no responde), el terminal no se inicia; si la grabación se detiene, el terminal termina. Una grabación conserva el ID de la aprobación, y la página de la solicitud enlaza a sus grabaciones para quienes pueden reproducirlas.

Pídela en la página del dispositivo (**Solicitar acceso** y luego **Solo terminal grabado**), para todo el dispositivo o para un servidor SSH. Una persona que aprueba y recibe una solicitud para todo el dispositivo puede aprobarla como solo terminal grabado; nunca al revés. Un grupo de dispositivos puede exigirlo (**Solo terminal grabado** en su ajuste): en ese caso, toda solicitud para sus dispositivos es de terminal grabado. Las solicitudes de todo el dispositivo que esperan o están en curso en sus dispositivos se convierten en terminales grabados al guardar el ajuste, y en menos de un minuto para un dispositivo que se une al grupo más tarde; cada una queda en el registro de auditoría como `narrow`, por `(procy-server)`, y la persona lo ve en la página del dispositivo. Desactivar de nuevo el ajuste no las amplía: las personas vuelven a pedirlo. Un dispositivo que está en varios grupos lo requiere si uno de ellos lo exige.

Quien tiene una aprobación del dispositivo y otra de terminal grabado obtiene la más amplia, salvo que un grupo exija terminales grabados. Cuando la aprobación más amplia termina y solo queda la grabada, un terminal abierto con la más amplia termina (no se estaba grabando); abre uno nuevo.

Ten claro lo que hace y lo que no. Limita las vías de entrada a través de Procy a un terminal grabado. Una grabación muestra la pantalla, no todo lo que se hace: alguien con un shell en el dispositivo puede iniciar otros programas, mantener cosas fuera de la pantalla o abrir su propia vía de entrada desde el dispositivo, que Procy no ve. El terminal en el navegador pasa por el servidor de Procy, que ve lo que muestra: así es como se graba. Los administradores conservan su acceso sin solicitud, como en todo lo demás de esta página.

En un servidor con varios nodos, las aprobaciones de terminal grabado, y los grupos que las exigen, solo se pueden usar cuando todos los nodos ejecutan esta versión: hasta entonces el servidor responde `409` (`ERR_CODE_NODES_UPDATING`), como para el propio ajuste. Un nodo de una versión anterior interpreta una aprobación de terminal grabado como ninguna aprobación, también una que se convirtió porque un grupo lo exige, así que volver atrás nunca amplía una aprobación. Una versión anterior no conoce el propio ajuste: en ella, las nuevas solicitudes vuelven a ser de todo el dispositivo. Las aprobaciones de terminal grabado se quedan en una base de datos Postgres, donde una versión anterior las interpreta como nada; la vuelta atrás con SQLite las elimina.

## Solo escritorio remoto grabado {#recorded-remote-desktop-only}

Una aprobación puede ser **solo de escritorio remoto grabado**: la persona puede abrir el [escritorio remoto](/docs/remote-access/remote-desktop/) del dispositivo en el sitio web, grabado, y nada más en el dispositivo. Eso excluye, como para un terminal grabado, el terminal, los archivos, los comandos, los scripts, las programaciones, las subidas, las unidades, los valores del almacén seguro, los túneles, `procy connect`, `procy rdp` y `procy forward`: esas conexiones van cifradas hasta el dispositivo, así que Procy no puede grabarlas. VNC tampoco se graba: se rechaza con un mensaje que lo indica. El portapapeles está desactivado en ambos sentidos, ya que no se graba: no se copia ni se pega nada desde o hacia el escritorio. El sonido funciona y no se graba; las unidades y la impresión están desactivadas. El escritorio puede iniciar sesión con una contraseña guardada para el dispositivo sin mostrarla, o con una que escriba la persona; confiar en un nuevo certificado queda en manos de un administrador.

El escritorio siempre se [graba](/docs/remote-access/session-recording/#remote-desktops), sea cual sea el ajuste de la organización, también cuando está en **Desactivado**. Si la grabación no puede empezar (el servidor no tiene dónde guardar grabaciones de escritorio, el almacén seguro está bloqueado, las grabaciones están llenas), el escritorio no se abre y se indica el motivo a la persona antes de iniciar sesión; si la grabación se detiene, el escritorio termina. También termina cuando termina la aprobación.

Una aprobación de **sesiones grabadas** permite ambas cosas: un terminal grabado y un escritorio remoto grabado. Pídela como **Solo terminal y escritorio grabados**. Dos aprobaciones de tipos distintos para el mismo dispositivo no suman más que cada una: un terminal grabado y un escritorio grabado permiten solo esas dos cosas, y nunca un túnel.

Un grupo de dispositivos permite **terminales grabados**, **escritorios remotos grabados** o **ambos** (su ajuste **Solo sesiones grabadas**). En ese caso, una solicitud para sus dispositivos es de ese tipo, o de una parte de él. Una aprobación del dispositivo cuenta como una de ese tipo, y las solicitudes de todo el dispositivo que esperan o están en curso se convierten a él, como en el caso de los terminales grabados. Un dispositivo que está en varios grupos recibe lo que permiten todos ellos: un grupo de terminales grabados y uno de escritorios grabados no permiten nada juntos, y la página del dispositivo lo indica. Cuando los grupos de un dispositivo no permiten ningún terminal grabado, las aprobaciones de terminal grabado para él terminan y sus solicitudes se cancelan. Los grupos que exigían terminales grabados antes de esta versión siguen exigiendo terminales grabados.

Los escritorios y las sesiones grabados solo se pueden elegir donde pueden funcionar en ese momento: el servidor abre escritorios remotos, los graba (la grabación de escritorios no está desactivada en su configuración), tiene un lugar operativo para guardarlos que comparten todos los nodos, y todos los nodos ejecutan esta versión. Si no, la opción aparece atenuada con el motivo, y la API responde `409` (`desktop_recording_unavailable`). Los agentes de IA no obtienen nada de ninguna aprobación grabada.

Un nodo de la versión 0.37 o anterior interpreta las aprobaciones de escritorio grabado o de sesiones grabadas como ninguna aprobación, y un grupo de escritorios grabados, o de ambos, como uno solo de terminales grabados. Para volver atrás, consulta [Postgres](/docs/self-hosting/postgres/#going-back-from-038-to-037) y [SQLite](/docs/self-hosting/quick-start/#going-back-from-038-to-037).

## Solicitar acceso {#ask-for-access}

En la página del dispositivo, **Solicitar acceso** pide todo el dispositivo o un servicio en él (un host y un puerto, como el puerto del escritorio remoto), o un terminal grabado, un escritorio remoto grabado o ambos, durante un tiempo de hasta la aprobación más larga, con un motivo. Las personas que aprueban reciben un correo, si el servidor puede enviar correo (la sección `[smtp]` de la configuración del servidor; consulta [Correo y mensajes de 2FA](/docs/self-hosting/2fa-messaging/)), y la solicitud aparece en su página **Solicitudes de acceso**.

Una solicitud abierta por dispositivo y servicio a la vez, como máximo 10 esperando una decisión y 30 al día por persona. Una solicitud que nadie decide en 24 horas caduca. El host del servicio debe ser un nombre de host o una dirección IP. Escribe un nombre de host con caracteres fuera de ASCII en su forma punycode (`xn--…`), como lo tiene el DNS. El correo no contiene el motivo: las personas que aprueban lo leen en Procy.

## Aprobar o denegar {#approve-or-deny}

Las personas que aprueban abren la solicitud en Procy en el navegador, con la sesión iniciada, y la aprueban o la deniegan. El correo solo enlaza a la solicitud; por sí mismo no puede aprobar nada, ni tampoco un token de API, una contraseña enviada con la solicitud o una sesión de `procy login`: decidir siempre requiere a alguien con la sesión iniciada en el sitio web. (Las sesiones anteriores a esta versión pueden tener que iniciar sesión de nuevo). Una persona que aprueba puede conceder menos tiempo del solicitado, puede aprobar una solicitud del dispositivo solo como terminal o escritorio grabado (y una de sesiones grabadas como cualquiera de los dos), y puede añadir un comentario que ve quien hizo la solicitud. Nadie puede aprobar su propia solicitud.

La aprobación cuenta desde el momento en que se concede. Si para entonces quien hizo la solicitud ya no es usuario, o ya no tiene acceso al dispositivo a través de sus grupos, no se puede aprobar. Quitar a alguien más adelante termina su acceso al instante, haya aprobación o no.

## Cuándo termina {#when-it-ends}

Una aprobación termina:

- **a su hora de fin**: las sesiones y las conexiones de `procy connect` que abrió se cierran en ese momento, en el nodo en que se ejecuten. La hora la lleva la base de datos, así que se mantiene aunque un nodo se reinicie o su reloj vaya algo desfasado;
- **cuando una persona que aprueba la revoca, o quien la pidió la termina antes**: las sesiones abiertas se cierran en menos de medio minuto;
- **cuando la persona pierde el acceso** de otras formas, como antes;
- **cuando el usuario se elimina o se renombra, o el dispositivo se elimina o se mueve a otra organización**: sus solicitudes se cancelan y sus aprobaciones terminan, para que un usuario nuevo con el mismo nombre, o un dispositivo con el mismo ID, empiece sin ninguna. El servidor también comprueba cada minuto si hay solicitudes y aprobaciones de dispositivos que ya no existen, por ejemplo eliminados mientras un nodo estaba caído, y las termina: solo cuando la base de datos indica que el dispositivo no existe, en dos comprobaciones separadas por al menos un minuto. Una comprobación que falla no termina nada.

Si el servidor no puede comprobar una aprobación a su hora de fin (la base de datos no responde), la sesión o la conexión termina: no se mantiene abierta con una comprobación que no puede responder.

Un comando o un script iniciado mientras la aprobación estaba en curso no se interrumpe; se ejecuta hasta su propio tiempo de espera.

## Cuando no se puede leer el ajuste {#when-the-setting-cant-be-read}

Cada comprobación lee los ajustes de grupo de la organización. Si la base de datos no responde:

- si ha leído ajustes desde que se inició el nodo, decide según los últimos que leyó (y lo registra);
- si todavía no ha leído ninguno, un dispositivo que no está en ningún grupo de dispositivos no puede requerir aprobación y se permite; para un dispositivo que está en un grupo, la comprobación falla como cualquier comprobación fallida: las sesiones la reintentan, una solicitud se responde con `503` (`access_request_unknown`), y un túnel público que pide la propia configuración del dispositivo se omite y se reintenta cada 30 segundos.

Un nodo que todavía no ha leído nada tampoco conoce los dispositivos retenidos en un grupo con el que ya no coinciden: mientras su base de datos no responde, un dispositivo así, que ahora no está en ningún grupo de dispositivos, se permite en él. Un nodo lee los ajustes en su primera comprobación, así que esto solo afecta a un nodo que arrancó mientras su base de datos no estaba disponible, y entonces solo a una persona que aún pudiera iniciar sesión en él.

Cada minuto, el servidor también vuelve a comprobar lo que comprobó al activarse el ajuste (todos los nodos con esta versión, el permiso concedido al rol de dispositivos) y registra un error visible para cada organización que tenga el ajuste activado mientras no sea así.

## Registro de auditoría {#audit-log}

Cada paso queda en el registro de auditoría bajo `client.access_request`: `create`, `approve`, `deny`, `cancel`, `use` (la primera vez que se usa una aprobación), `end` (terminada antes, por tiempo, o con el usuario o el dispositivo) y `expire` (una solicitud que nadie decidió). Lo que el servidor hace por sí mismo se registra con el nombre `(procy-server)`. Los cambios en el ajuste del grupo se registran como `update` y `delete`. Un dispositivo que ya no coincide con un grupo en el que está retenido se registra como `hold`, y su liberación como `release`, ambos con el ID `member:{group_id}/{client_id}`.

## API {#api}

| Método y ruta                                                      | Qué hace                                                                                |
|--------------------------------------------------------------------|-----------------------------------------------------------------------------------------|
| `GET /api/v1/access-requests/policies`                             | los grupos de dispositivos que requieren aprobación (quién aprueba y quién lo estableció: solo administradores) |
| `PUT /api/v1/access-requests/policies/{group_id}`                  | activarlo o cambiarlo (administradores): `closed_public_tunnels`, `doors_into_devices` |
| `GET /api/v1/access-requests/doors`                                | túneles entre dispositivos hacia dispositivos que requieren aprobación (administradores) |
| `DELETE /api/v1/access-requests/policies/{group_id}`               | desactivarlo (administradores)                                                          |
| `GET /api/v1/access-requests/held`                                 | dispositivos que ya no coinciden con un grupo en el que están retenidos (administradores) |
| `POST /api/v1/access-requests/held/{group_id}/{client_id}/release` | liberar un dispositivo retenido (administradores); `409` mientras siga coincidiendo con el grupo |
| `GET /api/v1/access-requests/devices`                              | los dispositivos que puedes ver que requieren aprobación, y tu aprobación               |
| `GET /api/v1/access-requests/kinds`                                | los tipos de aprobación que se pueden elegir ahora, y por qué no                        |
| `GET /api/v1/access-requests?state=pending`                        | tus solicitudes y las que puedes decidir (`pending`, `active`, `all`)                   |
| `POST /api/v1/access-requests`                                     | solicitar: `client_id`, opcionalmente `service` (`host`, `port`) y `kind`, `reason`, `minutes` |
| `GET /api/v1/access-requests/{id}`                                 | una solicitud                                                                           |
| `POST /api/v1/access-requests/{id}/approve`                        | aprobar, con la sesión iniciada: opcionalmente `minutes`, `comment`, `kind` (solo más restrictivo) |
| `POST /api/v1/access-requests/{id}/deny`                           | denegar, con la sesión iniciada: opcionalmente `comment`                                |
| `POST /api/v1/access-requests/{id}/end`                            | cancelar una solicitud pendiente, o terminar antes una aprobación en curso              |

Una acción rechazada responde `403` con el código de error `access_request_required`; demasiadas solicitudes responden `429`. `kind` es `device` (el predeterminado), `recorded_terminal`, `recorded_desktop` o `recorded_session` (ambos). El `recorded_terminal_only` de una política exige sesiones grabadas, y su `recorded_kind` indica cuáles (`recorded_terminal` si está vacío); un cliente que solo envía `recorded_terminal_only` conserva el tipo. Las grabaciones de una aprobación se enumeran con `GET /api/v1/recordings?access_request_id={id}`.
