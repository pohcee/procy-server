---
title: "Organizaciones y miembros"
weight: 20
slug: organizations
source_hash: 0c818200273ff2d80a2348410ed3c6b4db64dbf5cac0cba668235725ffd0ec98
---
{{< toc >}}

En Procy alojado, todo lo que gestionas pertenece a una organización: sus dispositivos, usuarios, grupos, túneles, programaciones,
scripts y almacén seguro. Esta página explica los miembros, los roles, las invitaciones, cómo inician sesión los miembros y si la
organización tiene puertos públicos. Está dirigida a los administradores de organizaciones en procy.sh. Un servidor autoalojado con
[varios inquilinos](/docs/self-hosting/multi-tenancy/) funciona igual.

## Organizaciones {#organizations}

Una organización tiene un nombre y un ID. El nombre lo eliges al registrarte. El ID se genera a partir de él, por ejemplo
`acme-k3x9`, y aparece en el selector de organización. Las organizaciones están completamente separadas: un miembro de una no ve
nada de otra.

Una cuenta (un nombre de inicio de sesión, normalmente tu dirección de correo) puede pertenecer a varias organizaciones. Si es tu caso, eliges la
organización al iniciar sesión y puedes cambiar de una a otra con el selector de organización, en la parte superior de la navegación.

## Miembros y roles {#members-and-roles}

Los miembros de una organización aparecen en **Ajustes → Usuarios**. Lo que puede hacer cada miembro depende de sus
**grupos de usuarios**:

- Los **Administradores** pueden hacerlo todo en la organización, en todos los dispositivos. También gestionan los miembros, la facturación,
  el uso y los ajustes de la organización.
- Cualquier otro grupo concede solo los permisos que le asignes en **Ajustes → Grupos de usuarios**, en los dispositivos a los que
  le permitas acceder.

El [modelo de permisos](/docs/hosted/permissions-model/) explica cómo encajan los grupos, los permisos y el acceso a dispositivos.
Los grupos de un miembro solo se aplican a esta organización. En otra organización, la misma cuenta puede tener
grupos distintos.

Para cambiar los grupos de un miembro, elige **Editar** en su menú de acciones. Para sacar a alguien de la organización,
elige **Quitar de la organización**. Ya no podrá iniciar sesión en ella, y sus sesiones y tokens de API en ella dejarán de
funcionar. Si su cuenta pertenece a otras organizaciones, sigue siendo miembro de ellas.

Un miembro que también pertenece a otra organización es dueño de su propia contraseña, sus ajustes de doble factor y su nombre de inicio de sesión. Aquí
solo puedes cambiar sus grupos. La lista marca a estos miembros con **También en otras organizaciones**.

## Invitar a un miembro {#invite-a-member}

1. Abre **Ajustes → Usuarios** y elige **Invitar a un miembro**.
2. Escribe su **Correo o nombre de inicio de sesión**. Usa la dirección de correo con la que inicia sesión.
3. Elige sus grupos de usuarios.
4. Elige **Invitar**.

Lo que ocurre después depende de si la dirección ya tiene una cuenta de Procy:

- **Dirección nueva.** Se crea una cuenta que es miembro de inmediato. Si la organización
  [exige SSO](#require-single-sign-on), la cuenta no tiene contraseña: la persona inicia sesión con la
  cuenta de Google o Microsoft de esa dirección. En caso contrario, el diálogo muestra una contraseña de un solo uso.
  Transmítela de forma segura. Solo se muestra
  una vez, y la persona debe cambiarla en su primer inicio de sesión. Si se pierde, quita al miembro y vuelve a
  invitarlo.
- **Cuenta existente.** La persona recibe una invitación. Se convierte en miembro cuando la acepta. Hasta entonces, aparece
  en **Invitaciones pendientes** en la página Usuarios, donde puedes retirarla.

Procy envía un correo a la persona cuando el nombre de inicio de sesión es una dirección de correo: un miembro nuevo recibe un correo de que se le ha añadido
a la organización, que explica cómo iniciar sesión (nunca incluye una contraseña), y una cuenta existente recibe un correo de invitación con un
enlace a su página Invitaciones. El diálogo indica si el correo se envió; si no, avísale tú.

### Aceptar una invitación {#accept-an-invitation}

Si otra organización te invita, aparece un enlace **Invitaciones** en tu menú de usuario. En la página Invitaciones,
elige **Aceptar** o **Rechazar**. Al aceptar te conviertes en miembro con los grupos de la invitación. Tu contraseña y
tus ajustes de doble factor no cambian. Después cambias a la nueva organización con el selector de organización.

Para aceptar una invitación, la dirección de correo de tu cuenta debe estar confirmada. Si no lo está, la página Invitaciones y tu
**Perfil** muestran cómo confirmarla. Iniciar sesión con Google o Microsoft también la confirma.

## Cómo inician sesión los miembros {#how-members-sign-in}

Las organizaciones creadas al registrarse en procy.sh exigen SSO desde el principio (ver
[más abajo](#require-single-sign-on)), así que sus miembros siempre inician sesión con Google o Microsoft. En otras
organizaciones, los miembros pueden iniciar sesión con contraseña, con Google o Microsoft, o de ambas formas. Una cuenta de Google o Microsoft
se vincula a un nombre de inicio de sesión la primera vez que alguien inicia sesión con ella usando la dirección de
correo de ese nombre. La lista Usuarios muestra
cuáles están vinculadas, por ejemplo **Google vinculado** o **Vinculado: Google y Microsoft**.

Un nombre de inicio de sesión puede tener una cuenta de Google y una de Microsoft: ambas son formas de iniciar sesión
como el mismo usuario, y cualquiera de las dos
funciona. Un miembro añade la otra en **Ajustes → Perfil → Formas de iniciar sesión**. Procy muestra qué cuenta
añadiría y a qué nombre de inicio de sesión antes de vincular nada, y pide confirmación cuando la dirección de la cuenta no coincide con el
nombre de inicio de sesión. No se puede añadir una cuenta que ya inicia sesión como otro usuario.

Cada miembro elige cómo inicia sesión en **Ajustes → Perfil → Cómo inicias sesión**: **Contraseña y SSO**,
**Solo contraseña** o **Solo SSO**. «Solo SSO» está disponible en cuanto hay una cuenta de Google o
Microsoft vinculada. Los administradores también pueden fijar el método de inicio de sesión de un miembro al editarlo.

Si alguien vincula la cuenta equivocada, elige **Formas de iniciar sesión** en el menú de acciones del miembro y desvincúlala. Su
siguiente inicio de sesión con ese proveedor volverá a vincular una. Eso también elimina las
[claves SSH](/docs/remote-access/terminal/#who-can-use-a-key) del miembro que no tienen frase de contraseña, igual que al restablecer la contraseña.

Procy no pide su propio código de doble factor después de iniciar sesión con Google o Microsoft. Esos inicios de sesión los protege
el segundo factor del propio proveedor: la verificación en dos pasos de Google o la autenticación multifactor de
Microsoft. Los administradores de Google Workspace
y Microsoft 365 pueden imponerlo en su organización.

### Exigir SSO {#require-single-sign-on}

Los administradores pueden hacer que iniciar sesión con Google o Microsoft sea la única forma de entrar en la organización. Es el ajuste
recomendado: nadie tiene una contraseña que perder o reutilizar.

1. Abre **Ajustes → Organización**.
2. En **Inicio de sesión**, activa **Exigir inicio de sesión con Google o Microsoft** y confirma.

A partir de entonces:

- Los miembros inician sesión con la cuenta de Google o Microsoft de su dirección de correo. Las contraseñas no funcionan en esta
  organización.
- Las sesiones iniciadas con contraseña terminan de inmediato, y los miembros que solo tienen contraseña no pueden iniciar sesión hasta que usen Google o
  Microsoft.
- Los miembros nuevos que invites no reciben contraseña.
- Los [tokens de API](/docs/api-and-cli/api-authentication/) siguen funcionando.

El ajuste pertenece a la organización. Si un miembro también pertenece a otra organización que admite contraseñas, puede
seguir usando su contraseña allí.

## Puertos públicos {#public-ports}

Un [túnel de puerto](/docs/remote-access/managing-tunnels/) es un puerto público: cualquiera en internet puede intentar conectarse a
él, y solo su lista de IP le impide el paso. Nadie en tu organización necesita uno para usar `procy` o el sitio web:
[`procy forward`](/docs/remote-access/connecting-with-procy/), `procy ssh`, `procy rdp`, el terminal del navegador y el
escritorio remoto pasan todos por un inicio de sesión. En **Ajustes → Organización → Puertos públicos** eliges si tu
organización tiene puertos públicos o no:

| Puertos públicos | Qué significa |
| --- | --- |
| **Desactivado** | Ningún puerto público. Las personas se conectan con procy o con el sitio web. |
| **Con una lista de IP** | Cada túnel necesita una lista de direcciones, ninguna más amplia que /8 (en IPv6, /32). |
| **Abiertos a todos** | Como antes: un túnel puede estar abierto a cualquier dirección. |

Todos los miembros ven el ajuste. Solo los administradores pueden cambiarlo.

**Las organizaciones que ya existían antes de este ajuste mantienen Abiertos a todos** hasta que un administrador lo cambie. Las organizaciones
nuevas empiezan con **Desactivado**: las personas se conectan mediante un inicio de sesión. La página web de un dispositivo, como la página de
administración de un router, se abre con `procy forward` en tu equipo, y un puerto UDP sigue necesitando un puerto público, así que para esos casos un
administrador activa los puertos. Mientras los puertos están activados, la página sugiere desactivarlos, y lo indica cuando nadie ha
abierto un puerto público en los últimos 30 días.

El ajuste abarca todas las formas en que se abre un puerto: el formulario de túnel, la API, `procy tunnel`, los túneles guardados, un cambio en la lista de IP,
los túneles que abre el propio dispositivo (sus `remotes`) y los túneles que recupera al reconectarse. Se comprueba en
el servidor que tiene el dispositivo, justo antes de abrir el puerto. Un dispositivo siempre se conecta, sea cual sea el ajuste:
solo se omiten los túneles rechazados.

Una lista de IP permite el acceso por dirección. Entra cualquiera cuya conexión venga de una dirección permitida. Si la dirección NAT de tu oficina
está en una lista, también lo está cada equipo que hay detrás.

**Con los puertos desactivados**, el sitio web muestra el comando `procy` que funciona en lugar del formulario de túnel: `procy ssh NAME` para un
terminal en un dispositivo que no es Windows, `procy rdp NAME` para un escritorio remoto y para cualquier dispositivo Windows, y
`procy forward NAME PORT` para todo lo demás. UDP no es posible sin un puerto público.

### Restringir los puertos públicos {#turning-public-ports-down}

Pasar de Abiertos a todos a Con una lista de IP, o a Desactivado, muestra primero lo que cambia:

- **túneles abiertos que se cerrarán**, con el dispositivo, el puerto, quién lo abrió y sus conexiones abiertas;
- **túneles guardados que no se iniciarán**;
- **dispositivos cuyos propios túneles** (`remotes`) ya no se abrirán;
- **personas y scripts que abrieron puertos públicos** en los últimos 30 días, para que sepas a quién avisar.

Los grupos vacíos no se muestran. Al confirmar, los túneles que ya no están permitidos se cierran de inmediato, junto con
sus conexiones abiertas; la [actividad de túneles](/docs/remote-access/tunnel-activity/#why-a-connection-ended) los muestra como
«Cerrada: se restringieron los puertos públicos». Los túneles guardados se conservan, marcados como imposibles de iniciar. Si algo cambió mientras la
lista estaba abierta, como un túnel nuevo, Procy indica «Algo cambió desde que abriste esto.» y muestra la nueva lista para
confirmar. Ampliar el ajuste no necesita confirmación y no abre nada por sí mismo.

El registro de auditoría recoge cada cambio: aplicación `organization.public_ports`, acción `update`, con el ajuste anterior y
el nuevo y el número de túneles cerrados. Cada túnel cerrado tiene su propia entrada, `client.tunnel` `delete`, con el motivo
`public_ports`.

En un servidor autoalojado, su administrador puede permitir menos que Abiertos a todos; las opciones por encima de eso se muestran, pero
no se pueden elegir, con «Tu servidor permite como máximo …». Consulta
[puertos públicos en tu propio servidor](/docs/self-hosting/fine-tuning-the-server/#public-ports).

A través de la API, cualquier miembro lee el ajuste con `GET /api/v1/organization/public-ports`. Los administradores ven lo que cerraría
un cambio con `GET /api/v1/organization/public-ports/impact?mode=off`, y lo cambian con
`PUT /api/v1/organization/public-ports` y `{"mode": "off", "confirm": "<etag>"}`, donde `etag` procede del impacto.
Sin él, un cambio que cierra algo recibe como respuesta `409` y `ERR_CODE_PUBLIC_PORTS_CONFIRM`, junto con el impacto.

## Mover un dispositivo a otra organización {#move-a-device-to-another-organization}

Si perteneces a varias organizaciones, puedes mover un dispositivo de una a otra, por ejemplo de una organización de
pruebas a la de producción. Debes ser **Administrador** de ambas. Abre el dispositivo y elige **Mover a otra
organización…**, o usa la acción de la lista de dispositivos, y luego elige la organización de destino.

El dispositivo sigue funcionando sin cambios en el propio dispositivo: su credencial se mueve con él y se reconecta solo
a la organización de destino. Un dispositivo conectado pierde la conexión un momento. Se reconecta en aproximadamente
medio minuto.

Lo que se mueve:

- el dispositivo, con su nombre, sus etiquetas y los detalles que ha informado
- su inicio de sesión de cliente (ID de cliente y contraseña)
- sus túneles guardados

Lo que se queda en la organización anterior como historial:

- los resultados de comandos y scripts, las programaciones y el historial de trabajos
- los datos de monitorización, la actividad de túneles y el historial de conexiones
- el uso hasta el traslado y el registro de auditoría

Las reglas de acceso del dispositivo (los grupos de usuarios que pueden acceder a él) se borran, porque nombran grupos de la organización
anterior. Vuelve a definirlas en la de destino. Los grupos de dispositivos de la organización anterior dejan de incluirlo.
Sus [credenciales](/docs/remote-access/terminal/#credentials) guardadas y las claves de host SSH recordadas se eliminan. Vuelve a añadir las
credenciales en la de destino.
Los registros de auditoría de ambas organizaciones registran el traslado. Cuando es un operador de la plataforma quien mueve el dispositivo, la entrada en la
organización de destino no indica de qué organización procede.

El traslado se rechaza cuando:

- la organización de destino está suspendida o ha alcanzado su límite de dispositivos
- la de destino ya tiene un dispositivo con el mismo ID
- otros dispositivos inician sesión con la misma credencial. Una credencial solo se mueve con un dispositivo, así que primero da al dispositivo una
  credencial propia.

Los operadores de la plataforma pueden mover un dispositivo entre dos organizaciones cualesquiera con la API de operador.

La llamada a la API es `POST /api/v1/clients/{client_id}/move` con `{"organization": "<target id>"}`. Necesita una sesión
iniciada: los tokens de API pertenecen a una sola organización y no pueden mover dispositivos.

## Operadores de la plataforma {#platform-operators}

Los operadores de la plataforma gestionan el servicio: en procy.sh, el equipo de Procy; en un servidor autoalojado, sus operadores. Sin ser
miembros de tu organización, ven **solo metadatos** en su consola: su nombre, estado, número de dispositivos y límite,
uso, miembros con sus grupos y métodos de inicio de sesión, nombres de dispositivos, versiones, sistemas operativos y estado de conexión,
invitaciones pendientes y quién hizo qué en el registro de auditoría, sin el contenido. Así nunca ven el contenido de los dispositivos, la salida
de los comandos, los archivos, los valores del almacén seguro, las direcciones de los dispositivos ni las etiquetas. La única excepción es el
[almacenamiento de Procy](/docs/remote-access/shared-storage/#security-and-privacy): sus archivos se guardan en un bucket que gestionan los
operadores, y ellos pueden leerlos. Pueden suspender o reactivar la organización, fijar
su límite de dispositivos, exigir SSO, añadir o quitar administradores, mover un dispositivo a otra organización y
descargar la exportación de la organización (la configuración sin contraseñas de cuentas ni credenciales guardadas; los scripts y
ajustes pueden seguir conteniendo secretos que alguien haya escrito en ellos).

Para ayudarte con algo dentro de la organización, un operador tiene que hacerse miembro de ella, normalmente como
administrador. Entonces ve y puede hacer todo lo que puede un administrador, incluidas las grabaciones de terminal donde estén
activadas. **Siempre que un operador obtiene acceso a los datos o dispositivos de tu organización, se te avisa:**

- cuando un operador se une, acepta una invitación (también una tuya), recibe más grupos, o uno de tus miembros se convierte
  en operador;
- cuando un operador añade a cualquier persona a tu organización, sea operador o no, o la invita: al invitarla, y de nuevo cuando
  acepta. Solo el primer administrador de una organización nueva se añade sin avisar a nadie, ya que aún no hay
  nadie;
- cuando un operador mueve uno de tus dispositivos a otra organización, mueve un dispositivo a tu organización (el
  correo nombra el dispositivo, no su procedencia) o descarga la exportación de tu organización;
- cuando un operador quita a uno de tus administradores o le retira **Administradores**, también en el sitio web
  como miembro de tu organización: ese administrador también recibe el correo;
- cuando un operador que es miembro añade, invita o modifica miembros en el sitio web o con los tokens de API de tu organización,
  igual que con las herramientas de operador. No se envía correo cuando un operador abandona tu organización;
- cuando un operador que es miembro cambia cómo inicia sesión uno de tus miembros: renombra su nombre de inicio de sesión, fija una nueva
  contraseña, segundo factor o método de inicio de sesión, quita su segundo factor, desvincula su inicio de sesión de Google o Microsoft,
  crea o revoca el token de API de una cuenta de servicio, o elimina su clave SSH. Ese miembro también recibe el correo (uno renombrado,
  en su primera dirección y en la nueva), que indica qué cambió pero nunca la contraseña, el token ni la clave.

**Si un operador desplaza a tus administradores.** Los administradores que un operador quitó, degradó o renombró en los últimos
30 días (uno renombrado, en la dirección que tenía primero) siguen recibiendo estos correos mientras no te quede ningún **administrador
independiente**: un administrador actual con un nombre de inicio de sesión de correo que no es operador, al que ningún operador añadió ni
renombró nunca, y que ya era administrador cuando se desplazó al primero de ellos. Mientras tengas
uno, los administradores desplazados solo reciben el correo sobre su propia retirada, degradación o cambio de nombre, no lo que
viene después, para que puedas pedir a un operador que quite a un antiguo empleado.

Lo que alguien hace con la sesión iniciada como otra cuenta que añadió un operador (una que controla el propio operador, por ejemplo) no se trata como
un cambio del operador. Añadir esa cuenta sí se notifica por correo, y **Ajustes → Usuarios** la marca como **Añadido por un operador**.

Un cambio en lo que puede hacer un grupo no se notifica por correo, tampoco cuando lo hace un operador; queda en el registro de auditoría.

Todos los administradores que tenía antes la organización, salvo la persona añadida, reciben un correo (uno para todos los
avisos de un mismo cambio): quién, cuándo, con qué
grupos (o qué dispositivo fue adónde), el motivo que indicó el operador, qué le permite ver eso y dónde revisar y
quitar miembros. El registro de auditoría de la organización lo recoge (`organization.operator_access`, o `client.move` para un traslado),
y **Ajustes → Usuarios** marca a los miembros como **Operador de la plataforma** o **Añadido por un operador** (indica que
se avisó a los administradores por correo solo cuando se envió un aviso a alguno).

Ocurre igualmente aunque el operador se vaya de nuevo enseguida, y los operadores no pueden desactivarlo. Si no lo esperabas,
quítalos con **Quitar de la organización** y responde al correo. El correo se envía al menos una vez; no lo recibes
si el servidor no puede enviar correo, si la entrega falla definitivamente o si tu organización no tiene ningún administrador con un
nombre de inicio de sesión de correo. El registro de auditoría tiene la entrada en cualquier caso (un traslado, en sus
propias entradas). Mientras se actualiza el servicio
hay unos minutos en los que es posible que no se avise de un traslado, una exportación o un administrador añadido; se pide a los operadores que no
hagan estas cosas en ese momento. Como cualquiera que gestione los servidores y la base de datos, los operadores podrían eludir esto fuera del
producto; el correo te informa de lo que ocurre a través de él.

## Exportar tu organización {#export-your-organization}

En **Ajustes → Organización**, **Descargar exportación** te da la configuración de la organización en JSON: usuarios y
sus grupos, grupos de usuarios, dispositivos, grupos de dispositivos, perfiles de dispositivos, túneles guardados, programaciones y la biblioteca de scripts.

La exportación omite las contraseñas de las cuentas y las credenciales guardadas: contraseñas, secretos de doble factor, tokens de API, credenciales
de dispositivos, claves SSH y valores del almacén seguro. Los scripts y ajustes pueden seguir conteniendo secretos que alguien haya escrito en ellos.
Cada exportación queda registrada en el registro de auditoría de la plataforma.

## Eliminar tu organización {#delete-your-organization}

En **Ajustes → Organización**, **Eliminar esta organización** pide el ID de la organización para confirmar. Después:

- La organización se suspende de inmediato. Nadie puede iniciar sesión y sus dispositivos dejan de conectarse.
- La facturación se detiene y cualquier suscripción se cancela.
- Todos los administradores con dirección de correo reciben un enlace para cancelar la eliminación en un plazo de 30 días.
- Pasados 30 días, todo se elimina definitivamente y se destruye la clave del almacén seguro de la organización. El ID no se vuelve a
  asignar nunca.
- Los archivos del [almacenamiento de Procy](/docs/remote-access/shared-storage/#when-the-organization-is-deleted) se eliminan 30 días
  después. Procy nunca elimina los archivos de tus propios buckets de Google Cloud Storage.

Descarga antes una exportación si quieres conservar la configuración. Para cancelar, usa el enlace del correo antes de la
fecha de eliminación.
