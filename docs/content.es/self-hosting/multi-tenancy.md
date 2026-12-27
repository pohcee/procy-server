---
title: "Organizaciones (multiinquilino)"
weight: 70
slug: multi-tenancy
source_hash: 9fa2627356a39c75def357ac2b9c26cdcd92dbe91041f7eff08c0301ebce8861
---
{{< toc >}}

Atiende a varios clientes o equipos separados (organizaciones) desde una sola instalación autoalojada de Procy. En
[procy.sh](https://procy.sh), cada cuenta ya pertenece a una organización, y [organizaciones y
miembros](/docs/hosted/organizations/) explica cómo gestionar la tuya; esta página es para administrar un servidor así
por tu cuenta.

Hay dos formas:

* **Organizaciones sobre Postgres.** Un servidor (o un [clúster](/docs/self-hosting/postgres/#run-several-nodes)) sobre
  Postgres atiende a muchas organizaciones detrás de una URL para la interfaz y otra para los dispositivos. Los
  operadores de la plataforma crean y suspenden organizaciones; los administradores de cada organización gestionan sus
  propios usuarios y dispositivos. Es lo que ejecuta procy.sh.
* **Instancias separadas.** Varios procesos `rportd` aislados en un mismo host, cada uno con su propia configuración, su
  directorio de datos y sus puertos. Es sencillo y funciona con SQLite, pero no se comparte nada: cada instancia tiene
  su propia URL, sus usuarios y su huella digital.

## Instancias separadas {#separate-instances}

Guarda esta plantilla de systemd como `/etc/systemd/system/rportd@.service` (la `@` es importante):

```text
[Unit]
Description=Procy server instance %i
ConditionFileIsExecutable=/usr/local/bin/rportd

[Service]
ExecStart=/usr/local/bin/rportd -c /etc/rport/instances/rportd.%i.conf
LimitNOFILE=1048576
User=rport
Restart=always
RestartSec=120

[Install]
WantedBy=multi-user.target
```

Pon un archivo de configuración por instancia en `/etc/rport/instances/`, cada uno con su propio `data_dir`, su archivo
de registro, su listener de clientes y sus puertos de la API. Inicia una instancia con
`systemctl enable --now rportd@<name>`.

## Organizaciones sobre Postgres {#organizations-on-postgres}

Configura primero el [almacenamiento en Postgres](/docs/self-hosting/postgres/). En SQLite nada de esto existe.

Cada organización es un inquilino: sus usuarios, dispositivos, trabajos, almacén seguro y registro de auditoría se
mantienen separados por el servidor y por la seguridad a nivel de fila de Postgres. Los dispositivos de todas las
organizaciones se conectan al mismo listener de clientes. Los id de autenticación de cliente son únicos en todo el
servidor, así que el id con el que inicia sesión un dispositivo le indica al servidor su organización; crear una
credencial cuyo id ya usa otra organización falla (HTTP 409).

### Operadores de la plataforma {#platform-operators}

Los operadores de la plataforma gestionan las organizaciones. Son los administradores de la organización reservada
`_system`, que crea `rportd migrate`. En `_system` solo ven su propia cuenta, los operadores, el registro de auditoría
de `_system` y la consola del operador; no pueden ver dispositivos ni datos de otras organizaciones salvo que se unan a
una, de lo que se informa a sus administradores (consulta [Operadores que se unen a una
organización](#operators-joining-an-organization)). Ningún dispositivo puede pertenecer a `_system`.

Los operadores solo inician sesión mediante inicio de sesión único, así que activa primero [Iniciar sesión con Google o
Microsoft](/docs/self-hosting/oidc/). Después añade el primer operador por la dirección de correo de su cuenta en un
proveedor que admita operadores (`operators = true`). Un operador que inicia sesión a través de un proveedor con
`operators = false` se rechaza con `operator_provider`: define `operators = true` en ese proveedor y reinicia el
servidor.

```shell
rportd org add-admin _system ops@example.com -c /etc/rport/rportd.conf
```

Con `[oidc]` activado, el operador no recibe ninguna contraseña. Abre la interfaz, elige el botón de ese proveedor (como
**Iniciar sesión con Google** o **Iniciar sesión con Microsoft**) y encuentra la **Consola del operador**: una vista
general, las organizaciones con sus miembros, dispositivos, uso y actividad, los registros e invitaciones pendientes,
las eliminaciones, el uso y la facturación de la plataforma, los servidores de un clúster y el registro de auditoría de
los operadores.

**Servers** (servidores) enumera los nodos de un [clúster](/docs/self-hosting/postgres/#run-several-nodes) que mantienen
conexiones de dispositivos: el estado de cada nodo según su latido (*live* hasta un minuto, *stale* hasta un día, *gone*
a partir de entonces, que sigue apareciendo al final de la lista), su versión, su rol, los dispositivos conectados y sus
organizaciones, las conexiones y desconexiones de las últimas 24 horas, y su tráfico de hoy y del periodo. La página de
un nodo añade un gráfico diario, las organizaciones que hay en él, sus dispositivos y sus conexiones recientes. El
tráfico se cuenta por nodo con la [medición del uso](/docs/self-hosting/payment-provider/) activada, a partir de la
versión que añadió esta vista; el tráfico anterior no se atribuye a ningún nodo. Un nodo con una versión anterior no
muestra versión ni rol hasta que se actualiza.

El tráfico saliente, aquí y en **Out** (salida) de la vista general, son los bytes de túneles hacia los usuarios más los
bytes de la API, sin los bytes que terminaron en el servidor y continuaron como bytes de la API (terminales, escritorios
y unidades en el sitio web, `procy connect`): esos cuentan una vez. Los servidores 0.37 y anteriores no miden esa parte,
así que los días anteriores a la actualización, y el tráfico de los nodos 0.37 en un clúster mixto, la siguen contando
dos veces; las cifras ya mostradas para esos días no cambian.

**Platform usage** (uso de la plataforma) enumera el uso de cada organización en un mes: transferencia, tráfico del
sitio web y de la API, grabaciones guardadas y un coste estimado según las tarifas de `[metering]`, con tus costes fijos
mensuales aparte. La página puede probar otras tarifas y exportar las cifras en CSV. Consulta [estimaciones de coste
para operadores](/docs/self-hosting/payment-provider/#cost-estimates-for-operators): son solo para los operadores.

### Gestionar organizaciones {#manage-organizations}

Desde la CLI (`--dsn` es el propietario del esquema o el rol de la aplicación; predeterminado: `[storage] dsn`):

```shell
rportd org add acme "Acme Corp" --device-limit 50 -c /etc/rport/rportd.conf
rportd org add-admin acme alice@example.com -c /etc/rport/rportd.conf
rportd org list -c /etc/rport/rportd.conf                     # --json para JSON
rportd org set-limit acme 100 -c /etc/rport/rportd.conf       # o "unlimited"
rportd org suspend acme -c /etc/rport/rportd.conf
rportd org activate acme -c /etc/rport/rportd.conf
rportd org remove-admin acme alice@example.com -c /etc/rport/rportd.conf
```

* `add-admin` añade un inicio de sesión al grupo Administrators de la organización. Un inicio de sesión nuevo recibe una
  contraseña generada, que se muestra una vez y debe cambiarse en el primer inicio de sesión, salvo que tenga que usar
  el inicio de sesión único (operadores, y organizaciones que exigen inicio de sesión único): en ese caso no recibe
  ninguna. Un inicio de sesión que ya tiene cuenta recibe una invitación y se convierte en administrador cuando la
  acepta.
* `add-admin --reason "…"` da un motivo (una línea, como máximo 500 caracteres) que ven los administradores de la
  organización en el correo correspondiente (consulta [Operadores que se unen a una
  organización](#operators-joining-an-organization)).
* `remove-admin` quita la pertenencia, con sus sesiones y tokens de API en ella, y también la cuenta si era su última
  organización. El último administrador se mantiene salvo que añadas `--force`. El administrador quitado y los que
  quedan reciben un correo (consulta [Operadores que se unen a una organización](#operators-joining-an-organization)).
* Con la organización `_system`, `add-admin` y `remove-admin` añaden y quitan operadores: todos los operadores reciben
  un correo (consulta [Los operadores reciben aviso de los nuevos
  operadores](#the-operators-are-told-of-new-operators)).
* `suspend` se aplica en la siguiente solicitud: los usuarios de la organización no pueden iniciar sesión, sus sesiones
  y tokens de API dejan de funcionar, y sus dispositivos se rechazan cuando se conectan (los conectados siguen así hasta
  que se vuelven a conectar). `activate` lo deshace.

Las mismas acciones están en la consola del operador y en la API del operador bajo `/api/v1/operator` (etiqueta
*Operator* en la [referencia de la API](/docs/api/)). Solo los operadores pueden usarla: otras organizaciones reciben
404, y los demás usuarios de `_system`, 403. Cada cambio, desde la API o desde la CLI, se escribe en el registro de
auditoría de `_system`.

Las vistas de la consola son **solo metadatos**: recuentos, uso, nombres, versiones y sistemas operativos de los
dispositivos, y aplicaciones, acciones, usuarios y direcciones del registro de auditoría. Nunca el contenido de los
dispositivos, la salida de los comandos, archivos, valores del almacén seguro, direcciones o etiquetas de los
dispositivos, ni los cuerpos de solicitud y respuesta de la auditoría.

### Operadores que se unen a una organización {#operators-joining-an-organization}

Un operador que necesita ver algo más que metadatos se hace miembro de la organización (o hace miembro a otro operador),
normalmente administrador: en la consola, con `POST /api/v1/operator/organizations/{id}/admins` o con
`rportd org add-admin`. Un operador que se añade a sí mismo se une al instante; cualquier otra cuenta existente recibe
una invitación y se une cuando la acepta. Como administrador, ve entonces todo lo de la organización.

Los administradores de la organización se enteran de cada forma en que un operador obtiene acceso a los datos o los dispositivos de la organización:

* **Cuándo:**
  * un operador se une (al instante, o al aceptar una invitación, también una que envió un administrador de la
    organización), un operador que ya es miembro recibe más grupos, o un miembro de la organización se convierte en
    operador (se une a `_system`). Aquí, cada miembro de `_system` cuenta como operador;
  * la API del operador o `rportd org add-admin` añade **cualquier** inicio de sesión, sea operador o no (una cuenta
    nueva o una existente), o invita a uno: cuando se hace la invitación, y otra vez cuando se acepta. Crear una
    organización nueva y su primer administrador no avisa a nadie (antes de ellos no hay nadie), pero cualquier adición
    posterior se comunica a los administradores que hubiera;
  * un operador saca un dispositivo de la organización
    (`POST /api/v1/operator/organizations/{id}/clients/{client_id}/move`, con un `reason` opcional): el correo indica el
    dispositivo y la organización a la que fue. La organización a la que fue también recibe un correo, que indica el
    dispositivo pero no de dónde vino («otra organización»);
  * un operador descarga la exportación de la organización (`GET /api/v1/operator/organizations/{id}/export`, con un
    `?reason=` opcional): el aviso se escribe antes de entregar la exportación, y sin él no hay exportación (ni una
    entrada de auditoría de ella). Las contraseñas de las cuentas y las credenciales guardadas quedan fuera de una
    exportación, pero los scripts y los ajustes pueden contener secretos que alguien escribió en ellos;
  * `rportd org remove-admin` quita a un miembro: el miembro quitado y los administradores que quedan reciben un correo
    (consulta [Administradores que un operador ha apartado](#administrators-an-operator-pushed-out));
  * un operador que es miembro cambia los miembros en el sitio web o con la API de la organización (una sesión que ha
    cambiado a ella, o uno de sus tokens de API): añadir, invitar, cambiar grupos y quitar miembros cuentan como los de
    la API del operador. Quitarle a alguien **Administrators** también le envía un correo. Que un operador abandone la
    organización no avisa a nadie (renuncia al acceso), y el operador que hace un cambio no recibe correo sobre él. Un
    operador que además es administrador normal de su propia organización puede hacer todo esto como antes: se comunica,
    no se rechaza. Mientras el servidor no puede comprobar si el usuario con la sesión iniciada es un operador (la base
    de datos no responde), rechaza estos cambios de miembros (`POST /users`, `PUT` y `DELETE /users/{id}`,
    `POST /organization/members`, `PUT` y `DELETE /user-groups/{name}`, y los cambios de inicio de sesión siguientes) en
    lugar de hacerlos sin avisar;
  * un operador que es miembro cambia cómo inicia sesión **otro** miembro: cambia el nombre de su inicio de sesión
    (`PUT /users/{id}`), establece una contraseña nueva, un segundo factor o adónde van sus códigos (`PUT /users/{id}`),
    cambia su método de inicio de sesión, quita su segundo factor (`DELETE /users/{id}/totp-secret`), desvincula su
    inicio de sesión de Google, Microsoft u otro (`DELETE /users/{id}/oidc-identity`), crea, prolonga o revoca el token
    de API de una cuenta de servicio (`/users/{id}/tokens`), o elimina su clave SSH
    (`DELETE /users/{id}/ssh-keys/{key_id}`). El miembro recibe el correo junto con los administradores; un miembro
    renombrado, en la dirección antigua y en la nueva. El correo y la entrada de auditoría indican qué cambió (`login`,
    `password`, `second_factor`, `second_factor_address`, `sign_in_method`, `identity`, `token`, `ssh_key`), nunca la
    contraseña, el token, la clave o el código en sí. Tras varios cambios de nombre, el correo va a la primera
    dirección, no a las intermedias (que podrían ser del operador, o de un desconocido por un error de escritura). Los
    cambios en la propia cuenta del operador no avisan a nadie. Marcar una contraseña como caducada y cerrar las
    sesiones de alguien (`DELETE /users/{id}/sessions`) no se comunican: no dan a nadie una vía de entrada.
* **Correo:** a cada administrador que tenía la organización antes del cambio, salvo el propio inicio de sesión afectado
  (en una eliminación o un cambio de inicio de sesión: también al miembro), cuyo inicio de sesión sea una dirección de
  correo: quién, cuándo, con qué grupos (o qué dispositivo y adónde), quién lo añadió, el motivo si se dio, qué le
  permite ver eso, y enlaces a la lista de miembros y al registro de auditoría. Los enlaces usan `[signup] public_url`
  o, si no, `[api] base_url`; sin ninguno de los dos, el correo nombra las páginas. Se envía a través de `[smtp]` y
  aparece en el registro de notificaciones de la organización. Los avisos de un mismo cambio (eliminar un grupo con
  muchos miembros, por ejemplo) se envían como un solo correo a cada destinatario, con todos ellos en una lista.
* **Registro de auditoría:** una entrada `organization.operator_access` (`join`, `add`, `invite`, `update`, `operator`,
  `export`, `remove` o `sign_in`) en el propio registro de auditoría de la organización, a nombre de quien hizo el
  cambio (el operador, o el inicio de sesión que aceptó una invitación), con los grupos, el motivo, quién lo invitó y
  para quién es el correo. Se escribe antes de enviar el correo y no indica si llegó; eso lo indica el registro de
  notificaciones. Un traslado tiene sus propias entradas (`client.move`) en ambas organizaciones.
* **Lista de miembros:** `GET /api/v1/users` marca a un miembro que es operador con `"operator": true` y a un miembro
  que añadió la API del operador con `"added_by_operator": true`; la interfaz muestra **Operador de la plataforma** o
  **Añadido por un operador**. `"operator_notice": true` indica que se envió un aviso sobre el miembro a otros
  administradores con dirección de correo; la interfaz indica que solo entonces se envía correo a los administradores
  (no para el primer administrador de una organización nueva, ni para los miembros de antes de que el servidor tuviera
  estos avisos). Solo se marcan los miembros propios de la organización; no se muestra ninguna lista de operadores. Si
  las marcas no se pueden leer, la lista se muestra sin ellas.

El aviso lo escribe la base de datos en la misma transacción que el cambio, así que cada vía de entrada (API, consola,
CLI, invitaciones, cambios de grupo, traslados, eliminaciones) genera uno (una exportación lo escribe antes de
entregarse), y un operador que vuelve a salir no lo retira. Que un cambio lo hizo la API del operador solo se sabe por
su transacción, nunca por lo que indica un inicio de sesión o una invitación (las invitaciones anteriores a la
actualización cuyo remitente figure como `operator:…` cuentan como de la API del operador). Cada nodo de la API envía
los avisos pendientes cada pocos segundos; un aviso generado mientras no hay ningún nodo en marcha, o perdido por un
reinicio, se envía cuando hay uno en marcha. El correo se envía **al menos una vez**: un nodo que se detiene entre
entregarlo a `[smtp]` y registrarlo puede hacer que se envíe otra vez. Un fallo que el servidor de correo rechazó con
seguridad (sin conexión, un rechazo temporal) se vuelve a intentar, hasta 6 envíos a lo largo de unas 9 horas, contando
los envíos que se perdieron; cualquier otro fallo se registra como fallido al instante, ya que volver a enviarlo podría
entregarlo dos veces. Cuando no se puede escribir la entrada del registro de auditoría o no se puede leer el registro de
notificaciones, eso también cuenta como un intento, con un error en el registro del servidor, de modo que todo aviso
llega a su fin. El cambio nunca espera al correo, y nada desactiva el correo.

Sin un `[smtp]` utilizable no se envía correo a nadie: el servidor lo registra al arrancar y para cada aviso, y la
respuesta al operador lo indica (`access_notice.email` = `no_mail`). Una organización sin otro administrador con un
inicio de sesión de correo solo recibe la entrada del registro de auditoría (`no_recipients`). Los servidores
independientes no tienen operadores ni nada de esto.

#### Administradores que un operador ha apartado {#administrators-an-operator-pushed-out}

Un operador podría quitar, degradar o renombrar a los administradores antes de hacer otra cosa, para que no se entere
nadie que pudiera oponerse. Por eso, los administradores a los que un operador quitó, retiró **Administrators** o
renombró en los últimos 30 días (uno renombrado, en la dirección que tenía antes del primer cambio de nombre; uno
degradado y después renombrado también cuenta) siguen recibiendo los avisos de la organización mientras no quede ningún
**administrador independiente**. Un administrador independiente es un administrador actual con un inicio de sesión de
correo que no es operador, que ningún operador añadió ni renombró nunca, y que ya era administrador cuando se apartó al
primero de esos administradores.

Mientras quede un administrador independiente, los apartados no se enteran de lo que sigue: una organización puede pedir
a un operador que quite a un antiguo empleado, que no debería seguir recibiendo sus correos. El correo sobre su propia
eliminación, degradación o cambio de nombre sí les llega.

Lo que alguien hace con la sesión iniciada en otra cuenta que añadió un operador (por ejemplo, una cuenta de
administrador que tiene el operador) no se trata como un cambio del operador: solo lo es la propia cuenta del operador.
Añadir esa cuenta sí se comunica, y la lista de miembros la marca como **Añadido por un operador**.

**Durante una actualización.** Hasta que todos los nodos ejecuten esta versión, los operadores no deberían mover
dispositivos, descargar exportaciones ni añadir o quitar administradores: un nodo con una versión anterior que reciba
una solicitud así no escribe ningún aviso de un traslado o una exportación y no marca el cambio como de la API del
operador, así que no se comunica. Las incorporaciones de operadores se comunican las reciba el nodo que las reciba (esos
avisos los escribe la base de datos).

**Avisos retenidos durante mucho tiempo.** Los nodos con una versión sin esta función no envían avisos (la base de datos
los sigue escribiendo). Tras una vuelta atrás y una nueva actualización, o con nodos que estuvieron todos caídos mucho
tiempo, los avisos con más de 7 días cuando un nodo los trata por primera vez reciben cada uno su entrada en el registro
de auditoría, pero se envían como un único correo de resumen por organización en lugar de uno por aviso, a quien sea
administrador en ese momento (y a los miembros que esos avisos indican que se quitaron).

**Qué no cubre.** Un cambio en lo que puede hacer un grupo existente (`PUT /user-groups/{name}`: sus permisos y sus
restricciones de túneles o comandos) no se comunica, tampoco cuando un operador lo amplía; queda en el registro de
auditoría como `auth.user.group` `update`. Tampoco se comunican los ajustes de inicio de sesión de toda la organización
(`PUT /organization/sign-in`), las credenciales de dispositivo (`/clients-auth`) ni las invitaciones retiradas. Un
cambio de inicio de sesión hecho en varias transacciones (como quitar las claves SSH sin frase de contraseña antes de
desvincular una identidad) puede llegar en más de un correo.

Quien administra los servidores o la base de datos puede saltárselo: puede cambiar la base de datos directamente,
ejecutar comandos de `rportd` que escriben en ella (`rportd user`, `rportd tenant`) o cambiar el código. Los avisos
informan a una organización de lo que ocurre a través del producto, no de lo que hace alguien con ese acceso.

### Los operadores reciben aviso de los nuevos operadores {#the-operators-are-told-of-new-operators}

Todos los operadores de la plataforma reciben un correo cuando se añade, se invita, se renombra o se quita a un
operador, sea cual sea la forma: **Add operator** y **Remove operator** en la consola, la API del operador
(`POST /api/v1/operator/organizations/_system/admins`,
`DELETE /api/v1/operator/organizations/_system/admins/{username}`), la API de usuarios dentro de `_system`, la
aceptación de una invitación y la línea de comandos (`rportd org add-admin` / `remove-admin _system`,
`rportd user --tenant _system`). Dar el grupo **Administrators** a un miembro de `_system`, o quitárselo, también
cuenta: solo los administradores de `_system` son operadores. Nada lo desactiva.

* **Quién recibe el correo:** todos los operadores salvo el que hizo el cambio; también el operador quitado. Un cambio
  desde la línea de comandos se envía a todos los operadores, ya que no es propio de nadie. El primer operador no avisa
  a nadie.
* **Un cambio de nombre** (la API de usuarios dentro de `_system`, `PUT /users/{id}` con un `username` nuevo) se envía a
  los demás operadores y a ambas direcciones, la antigua y la nueva. La cuenta conserva sus poderes de operador con el
  nuevo inicio de sesión, pero no su vínculo con una cuenta de Google o Microsoft: quien tenga la nueva dirección
  vincula la suya la primera vez que inicia sesión, y la cuenta del antiguo propietario deja de poder iniciar sesión. La
  contraseña de la cuenta se queda con ella. Si se renombra y se vuelve a renombrar al nombre original en una misma
  solicitud, no se envía nada.
* **Un registro que se apropia de la cuenta de un operador.** Una cuenta cuya propiedad nadie ha demostrado (la creó un
  operador o la línea de comandos, y su propietario nunca inició sesión con Google o Microsoft ni confirmó la dirección)
  puede quedársela quien se registre con su dirección. La pertenencia de un operador pasa entonces a ser una invitación
  que puede aceptar, y los operadores reciben un correo informando de ello. La cuenta del último operador nunca se puede
  apropiar: al registro se le indica que la dirección ya tiene una cuenta.
* **No mediante una importación:** `rportd postgres import --tenant _system` se rechaza; añade los operadores con `rportd org add-admin _system`.
* **Qué dice:** a quién, quién lo hizo (el operador, o «la línea de comandos del servidor» con el usuario del sistema
  que la ejecutó), cuándo, el motivo si se dio, qué puede hacer un operador (en un cambio de nombre: también el inicio
  de sesión antiguo) y cómo deshacerlo, con un enlace a la página **Operadores** (`[signup] public_url` o, si no,
  `[api] base_url`). Una invitación se comunica una vez al crearse y otra al aceptarse; reenviarla o revocarla no.
* **Registro de auditoría:** una entrada `organization.operator_access` (`add`, `invite`, `sign_in` para un cambio de
  nombre, o `remove`) en el registro de auditoría de `_system`, con el destinatario del correo, además de la entrada
  propia de la API del operador.

Funciona como los avisos a los administradores de una organización: la base de datos escribe el aviso en la transacción
del cambio, los nodos de la API lo envían al menos una vez a través de `[smtp]` (aparece en el registro de
notificaciones de `_system`) y, sin un `[smtp]` utilizable, no se envía correo a nadie (el servidor lo registra, y los
cuadros de diálogo de la consola no indican que se envíe correo a los operadores). Los servidores que envían correo a
los operadores indican la capacidad `operator_change_emails`.

**Durante una actualización.** Los nodos 0.37 que conviven con esta versión no envían estos correos; los nodos de esta
versión sí, también para los cambios que hizo un nodo 0.37. Un cambio en la API de usuarios de `_system` en un nodo 0.37
no indica qué operador lo hizo: el correo lo dice, y se envía a todos los demás operadores. Con solo nodos 0.37 en
marcha, los avisos esperan (y al cabo de 7 días se envían como un único resumen).

### Límites de dispositivos {#device-limits}

El límite de dispositivos de una organización es el máximo de dispositivos que puede tener (ilimitado si no se define).
Cuenta los dispositivos que están conectados o que se conectaron dentro de `keep_disconnected_clients`, en todos los
nodos. La lista de dispositivos los muestra, y también los dispositivos de entrada y de salida de los túneles entre
dispositivos que llevan más tiempo desconectados, que no se cuentan. Un dispositivo que la organización ya tiene siempre
se vuelve a conectar; uno nuevo se rechaza en cuanto se alcanza el límite. Un dispositivo de un túnel que estuvo
desconectado más tiempo que `keep_disconnected_clients` cuenta como nuevo cuando vuelve a conectarse: en el límite se
rechaza, también un dispositivo de salida de reserva. El dispositivo registra
`connection refused: the organization's limit of 10 clients is reached` y lo vuelve a intentar al cabo de su
`max_retry_interval`, pero no antes de un minuto. Con [planes de facturación](/docs/self-hosting/payment-provider/), el
límite sigue al plan de la organización.

### Puertos públicos {#public-ports}

Los administradores de cada organización eligen si tiene [puertos públicos](/docs/hosted/organizations/#public-ports):
Desactivados, Con una lista de IP o Abiertos a todos. Los operadores ven la elección de cada organización en la consola,
pero no pueden cambiarla. `[public_ports] max` en `rportd.conf` limita lo que pueden elegir las organizaciones, y
`new_organizations` es con lo que empieza una organización creada con `rportd org add`, el registro o la consola (`open`
salvo que lo cambies). Actualizar no cambia nada: las organizaciones que ya existían mantienen Abiertos a todos. Un
`max` reducido cierra, en el siguiente arranque, los túneles que ya no permite. Consulta [puertos
públicos](/docs/self-hosting/fine-tuning-the-server/#public-ports).

### Funciones que activan los operadores {#operator-enabled-features}

Algunas funciones te cuestan a ti, como operador, por organización: guardas sus datos en tu propio bucket. Por eso las
activas para cada organización, y las organizaciones pueden solicitarlas. Servidor 0.45.0 y posteriores. Hay dos:

| Función | Qué es | En la API y `procy operator` |
| --- | --- | --- |
| **Almacenamiento de Procy** | el [almacenamiento compartido](/docs/remote-access/shared-storage/) en tu [bucket del almacenamiento de Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage), con un límite de tamaño por organización | `procy_storage`, `procy-storage` |
| **Grabaciones de escritorio** | las [grabaciones de escritorios remotos](/docs/remote-access/session-recording/#remote-desktops), guardadas en tu almacenamiento de grabaciones de escritorio | `desktop_recordings`, `desktop-recordings` |

Solo un servidor con operadores de la plataforma (un servidor Postgres con administradores en `_system`) funciona así.
Un servidor independiente, o uno sin operadores, tiene todas las funciones activadas y nunca ofrece solicitarlas. Las
organizaciones que grababan escritorios remotos cuando el servidor se actualizó a la 0.45 tienen las grabaciones de
escritorio activadas; las demás las solicitan. Las grabaciones de terminal, y las funciones que no te cuestan por
organización, no necesitan a ningún operador.

**Activar o desactivar una función.** En la consola del operador, abre la pestaña **Settings** de la organización:
**Operator-enabled features** tiene un interruptor para cada una y, para el almacenamiento de Procy, el **Size limit**
con **Save limit** (vacío: el `procy_default_limit` del servidor) y el uso de este mes. O con
[`procy operator`](/docs/api-and-cli/cli/#procy-operator):

```shell
procy operator org show example-org
procy operator org set example-org procy-storage on --limit 50GB
procy operator org set example-org desktop-recordings off
```

Los administradores de la organización reciben un correo cuando activas o desactivas una función. Desactivar el
**almacenamiento de Procy** detiene su acceso de inmediato, y su carpeta se elimina a los 30 días. Volver a activarlo
antes conserva la carpeta si el almacenamiento compartido de la organización sigue activado en el almacenamiento de
Procy; una carpeta nunca se elimina mientras la organización lo usa. Cambiar solo el límite también tiene efecto de
inmediato: la organización pasa a estar llena, o deja de estarlo, y se avisa a sus dispositivos. Un límite es de al
menos 1 byte; en la API (`limit_bytes`), un valor menor se rechaza con 400 `invalid`. Si un cambio se guarda pero
aplicarlo falla (500 `not_applied` en la API), sigue guardado, y las tareas horarias del almacenamiento de Procy lo
aplican. Desactivar las **grabaciones de escritorio** no detiene la grabación de los escritorios que se graban
ahora. Los administradores de la organización pueden desactivar esa grabación, pero no cambiarla de otro modo.

**Solicitudes.** Donde una función está desactivada, los administradores de la organización ven **Lo activan los
operadores de Procy** y **Solicitarlo**, con un mensaje opcional. Cada solicitud se envía por correo a los operadores,
en inglés, y aparece en **Feature requests** en la consola y con `procy operator requests`. Una organización tiene como
máximo una solicitud abierta por función, y puede retirarla. Activar la función la aprueba; **Decline** pide una
respuesta que los administradores reciben por correo:

```shell
procy operator requests
procy operator requests --decline REQUEST-ID --answer "Please use your own bucket for now."
```

Cada cambio y cada solicitud quedan en el registro de auditoría de la organización y en el de los operadores
(`organization.feature` y `operator.organization.feature`). El uso se sigue midiendo por función, lo factures o no.

### Miembros de varias organizaciones {#members-of-several-organizations}

Un inicio de sesión (normalmente una dirección de correo) es una **cuenta** con una contraseña, una configuración de dos
factores y vínculos de inicio de sesión único (como máximo uno por proveedor), y puede ser **miembro** de varias
organizaciones, con sus propios grupos de usuarios en cada una. Los administradores de una organización son los miembros
de su grupo Administrators.

* **Iniciar sesión.** Un miembro de varias organizaciones elige una después de la contraseña (o del inicio de sesión
  único), antes de cualquier código de 2FA. La interfaz muestra un selector de organización; cambiar de organización no
  requiere una nueva 2FA.
* **Invitar.** Un administrador añade un miembro en la página **Usuarios** (API: `POST /api/v1/organization/members`).
  Un inicio de sesión nuevo obtiene una cuenta al instante. Una cuenta existente recibe una invitación pendiente, que su
  propietario acepta o rechaza en la página **Invitaciones**.
* **Quitar.** Quitar a un miembro termina sus sesiones y tokens de API en esta organización; sus demás pertenencias se mantienen.
* **Propiedad.** En el caso de un miembro de varias organizaciones, la contraseña, la configuración de 2FA y el nombre
  de inicio de sesión pertenecen a su propietario: un administrador solo puede cambiar sus grupos.
* **Los tokens de API** pertenecen a la organización en la que se crearon. La autenticación HTTP básica con contraseña
  solo funciona para un inicio de sesión de una sola organización.

`GET /api/v1/status` indica `capabilities.organizations: true` en los servidores Postgres.

### Idiomas de los correos {#languages-of-the-emails}

Los correos a los clientes están en inglés, alemán, francés, español, portugués de Brasil, japonés o italiano: registro
y confirmación del correo, códigos de inicio de sesión, códigos de dos factores, invitaciones, solicitudes de acceso,
avisos de facturación, avisos de eliminación y los avisos de lo que un operador de la plataforma cambió en una
organización.

* **Un miembro** los recibe en el idioma elegido en su perfil (`language` en sus preferencias: `de`, `pt-BR`, ...; `auto` o ninguno: el de la organización).
* **El idioma de la organización** es el idioma de los miembros que no eligieron ninguno y de las direcciones que no son
  de ningún miembro, como la dirección de facturación. Lo establecen los administradores (API:
  `GET`/`PUT /api/v1/organization/language`, `{"language": "de"}`, `""` para inglés; se audita como
  `organization.language`). Un registro en otro idioma lo convierte en el idioma de la nueva organización. Si no hay
  ninguno, inglés.
* **Un registro** está en el idioma de la página de registro (o del navegador), también a través de Google o Microsoft.
* Los correos con varios destinatarios se envían una vez por idioma.

Los correos a los operadores de la plataforma, el registro de auditoría, los registros del servidor y los errores de la
API siguen en inglés. Un servidor sin Postgres no tiene idioma de organización: los miembros que no eligieron ninguno
los reciben en inglés.

## Registro autoservicio {#self-service-signup}

Con `[signup]` activado, los visitantes crean su propia organización y se convierten en su primer administrador.
Desactivado de forma predeterminada; solo Postgres. Desactivarlo cierra el registro sin afectar a las organizaciones
existentes.

```toml
[signup]
  enabled = true
  public_url = "https://procy.example.com"   # la interfaz web a la que apuntan los enlaces de los correos
  require_approval = true                    # retiene los registros verificados para un operador
  # notify_email = "support@example.com"     # recibe "New signup waiting" cuando un registro espera aprobación
  captcha = "turnstile"                      # o "hcaptcha", o "" (ninguno)
  captcha_secret_file = "/run/secrets/turnstile"
  captcha_site_key = "0x4AAAA..."            # pública, se entrega a la interfaz
  blocked_domains_file = "/etc/rport/disposable-domains.txt"
  # allowed_domains_file = ""                # solo estos dominios (servidores privados)
  # check_mx = false                         # rechaza los dominios sin servidor de correo
  max_per_ip_per_day = 3                     # un valor negativo desactiva un límite
  max_per_domain_per_day = 10
  max_per_email_per_day = 3
  # unlimited_domains = [...]               # sin límite por dominio (predeterminado: grandes proveedores de correo compartidos)
  # token_ttl = "24h"                        # cuánto tiempo es válido un enlace de verificación
  # deletion_hold = "720h"                   # cuánto tiempo se conserva suspendida una organización eliminada
  # mail = "smtp"                            # "log": solo registra los correos y enlaces (desarrollo)
  # email_notice = "Preview: features and plans may change."  # se añade a cada correo de registro
```

Los correos pasan por [`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp).

Cómo funciona un registro:

1. El visitante introduce una dirección de correo y el nombre de una organización. Se comprueban el captcha, las listas
   de dominios y los límites diarios (contados en la base de datos, así que se mantienen entre nodos), y después se
   envía por correo un enlace de un solo uso. La respuesta es la misma sea cual sea la dirección, así que el formulario
   no revela quién tiene cuenta. Un enlace que el servidor de correo no aceptó de momento no cuenta para el límite por
   dirección de correo, solo para los límites por dirección IP y por dominio.
2. El visitante abre el enlace y elige una contraseña. La organización se crea con un id formado a partir de su nombre y
   un sufijo aleatorio (`acme-corp-x7k2m9`), y el visitante se convierte en su administrador. Con la
   [facturación](/docs/self-hosting/payment-provider/) activada, empieza con la prueba del archivo de planes, o con el
   plan gratuito.
3. Con `require_approval`, el registro espera en su lugar en la cola **Signups** (registros) de los operadores. La cola
   muestra cómo se demostró el correo, si su dominio tiene servidor de correo, si es un proveedor de correo gratuito, y
   los registros o denegaciones anteriores del mismo correo o dominio. Aprobar envía un correo de bienvenida; denegar
   envía el motivo del operador, si lo dio.

Con [`[oidc]`](/docs/self-hosting/oidc/) activado, la página de registro también ofrece un botón por proveedor, como
**Continuar con Google** y **Continuar con Microsoft**: el correo que avala el proveedor sustituye al enlace enviado por
correo (en Google, solo direcciones de Gmail y Google Workspace; en Microsoft, un dominio que el inquilino ha
verificado), y la cuenta inicia sesión con inicio de sesión único y no tiene contraseña. La cola de registros muestra
qué proveedor demostró el correo.

Cada paso se escribe en el registro de auditoría de `_system`. Los registros caducan al cabo de `token_ttl`; los
verificados que esperan aprobación, al cabo de 30 días.

**Confirmación del correo.** El registro confirma el correo de la cuenta. Las cuentas que crea un administrador al
invitar a un inicio de sesión nuevo empiezan sin confirmar, y los miembros confirman su dirección desde su perfil.
Mientras `[signup]` está activado, una cuenta sin confirmar no puede ser invitada a más organizaciones ni aceptar
invitaciones, y un registro con su dirección se queda con ella: demostrar que se controla el buzón es el derecho más
fuerte sobre un inicio de sesión de correo.

### Abandonar el servicio {#leaving}

Los administradores de una organización pueden, en la página **Organización** o a través de la API:

* **Exportar** la configuración en JSON (`GET /api/v1/organization/export`): usuarios y grupos, clientes y grupos de
  clientes, perfiles de dispositivos, túneles guardados, programaciones y entradas de la biblioteca. Sin contraseñas, secretos TOTP, tokens de
  API, credenciales de clientes, inicios de sesión guardados para dispositivos ni valores del almacén seguro.
* **Eliminar** la organización (`POST /api/v1/organization/deletion`). Se suspende al instante, sus administradores
  reciben un correo con un enlace para cancelarlo y, al cabo de `deletion_hold`, se elimina con todos sus datos; su
  clave del almacén seguro se destruye y su id nunca se vuelve a asignar. Un operador que reactiva la organización
  durante ese plazo anula la eliminación. Los operadores pueden iniciar, cancelar o acelerar las eliminaciones en la
  consola.
