---
title: "Gestionar túneles"
weight: 10
slug: managing-tunnels
source_hash: d7f6347659a872ed4c49bec2026ab74263aaedb1bd13dd21c199ebbbb18ff1eb
---
{{< toc >}}

Un túnel lleva a un puerto detrás de un dispositivo, sin VPN y sin abrir ningún puerto en la red del dispositivo. Hay
tres tipos, que se diferencian en dónde empiezan:

| Túnel | Empieza en | Lleva a | Úsalo cuando |
| --- | --- | --- | --- |
| **A un dispositivo** | un puerto del servidor de Procy | un puerto en un dispositivo o tras él | SSH, escritorio o web de un dispositivo desde otro equipo |
| **Entre dispositivos** (beta) | la dirección de un dispositivo | un puerto en otro dispositivo o tras él | una máquina sin Procy usa un servicio remoto |
| **Desde páginas web** (beta) | el navegador de alguien que usa tu aplicación web | un programa de un dispositivo | tu aplicación usa datos guardados en un dispositivo |

Esta página trata los túneles **a un dispositivo**: cómo crearlos, usarlos y cerrarlos en la interfaz web y a través de
la API. Para los demás, consulta [túneles entre dispositivos](/docs/remote-access/tunnels-between-devices/) y
[túneles desde páginas web](/docs/devices/direct-connections/#tunnels-from-web-pages). Todos funcionan en Procy alojado y en
servidores autoalojados.

![Túneles bajo demanda: el dispositivo se conecta hacia fuera y espera; pides un túnel; el servidor abre un puerto y se
lo comunica al dispositivo por su conexión existente; te conectas a ese puerto y llegas al puerto del
dispositivo](/docs/images/procy-on-demand-tunnel.svg)

El dispositivo mantiene una conexión saliente con el servidor. Cuando pides un túnel, el servidor abre un puerto (el
**puerto del servidor**) y reenvía todo lo que llega a él, por la conexión del dispositivo, a un puerto del dispositivo
(el **puerto del dispositivo**). No hay nada abierto hasta que lo pides, y los túneles se cierran solos cuando están
inactivos.

{{< hint type=note >}}
**Sin un puerto en el servidor:** [`procy forward`](/docs/remote-access/connecting-with-procy/) y los comandos
`procy ssh`, `scp`, `rsync`, `sshfs` y `rdp` llegan al puerto de un dispositivo a través de tu inicio de sesión, por el
puerto 443, y no abren ningún puerto en el servidor. Usa un túnel de puerto cuando un programa de otro equipo deba
conectarse, o para UDP, y solo donde tu organización permita puertos públicos.
{{< /hint >}}

La página **Túneles** enumera todos los tipos. Su **Mapa** muestra tus dispositivos con sus túneles. Los datos que van
[directamente](/docs/devices/direct-connections/), sin el servidor de Procy, son una línea recta entre los dos extremos. El
mapa, y la opción **Unidades** de la lista, también muestran las [unidades conectadas](/docs/remote-access/drives/), y
las [unidades en la nube y copias](/docs/remote-access/cloud-storage/#the-tunnels-page), de cada dispositivo.

Para crear túneles, tu grupo de usuarios necesita el permiso de **túneles** (consulta los
[permisos](/docs/hosted/permissions-model/)), y solo ves los dispositivos a los que tienes acceso.

## Puertos públicos en tu organización {#public-ports-in-your-organization}

Cada túnel a un dispositivo es un puerto público: cualquiera en internet puede intentar conectarse a él, y solo su lista
de IP lo impide. Los túneles entre dispositivos no usan ningún puerto en el servidor, así que nada de esto se les
aplica. Los administradores de tu organización eligen cuánto de eso se permite, en **Ajustes → Organización → Puertos
públicos** (consulta [organizaciones](/docs/hosted/organizations/#public-ports)):

| Puertos públicos | Qué puedes abrir |
| --- | --- |
| **Desactivados** | Ningún túnel a dispositivos. Conéctate con [`procy`](/docs/remote-access/connecting-with-procy/) o el sitio web. |
| **Con una lista de IP** | Solo túneles con una lista de IP. Ninguna entrada puede ser más amplia que /8 en IPv4 o /32 en IPv6. |
| **Abiertos a todos** | Túneles con o sin lista de IP, como antes. |

Las organizaciones que existían antes de que llegara este ajuste mantienen **Abiertos a todos** hasta que un
administrador lo cambie. Todos los miembros ven el ajuste en la página Organización.

El ajuste abarca todas las formas en que se abre un puerto: el formulario de túneles, la API, `procy tunnel`, los
túneles guardados, una lista de IP modificada, los [túneles propios](#tunnels-the-device-opens-itself) del dispositivo y
los túneles que un dispositivo recupera al volver a conectarse. Se comprueba en el servidor que mantiene el dispositivo,
justo antes de abrir el puerto.

**Con los puertos desactivados**, la pestaña **Túneles** de un dispositivo muestra el comando `procy` que funciona en su
lugar, con **Copiar**: `procy ssh NAME` para un terminal en un dispositivo que no es Windows, `procy rdp NAME` para un
escritorio remoto y para cualquier dispositivo Windows, y `procy forward NAME PORT` para todo lo demás. Por ahora, las
páginas web de los dispositivos también necesitan `procy forward`. UDP no es posible sin un puerto público:
`procy forward` solo transporta TCP.

**Con una lista de IP**, la lista permite el acceso por dirección. Entra todo aquel cuya conexión venga de una dirección
permitida: por ejemplo, todos los equipos detrás de la dirección NAT de una oficina, cuando esa dirección está en la
lista.

## Abrir un dispositivo en tu propia aplicación {#open-a-device-in-your-own-app}

Para SSH y escritorio remoto no tienes que configurar un túnel tú mismo. El dispositivo debe estar conectado.

* **SSH:** abre el menú junto a **Terminal** en la página del dispositivo y elige **Abrir en mi aplicación SSH**.
* **Escritorio remoto:** haz clic en **Escritorio remoto** en un dispositivo Windows, o elige **Abrir en mi aplicación
  de escritorio remoto** en su menú. Los demás dispositivos tienen esta opción en el menú **...** cuando tienen una
  credencial de escritorio remoto guardada.

Ambas opciones están también en el menú **...** de la página del dispositivo y de la lista de dispositivos, también en los teléfonos.

La ventana muestra primero el comando `procy` para el dispositivo, como `procy ssh web-01` o `procy rdp office-pc`, para
copiarlo en un terminal. No necesita ningún puerto en el servidor; **Instalar procy** lleva a [conectarse con
procy](/docs/remote-access/connecting-with-procy/). Con los puertos públicos desactivados, es todo lo que muestra la
ventana. Si no, en **Sin procy**, Procy abre un túnel al dispositivo que solo puede usar tu dirección IP actual, y pasa
la dirección y el nombre de usuario guardado a tu aplicación: como un enlace `ssh://` y, para el escritorio remoto, como
un archivo `.rdp` o un enlace `rdp://`, según tu preferencia. El túnel se cierra tras 5 minutos sin conexión. Si ya
tienes un túnel adecuado, se reutiliza; uno abierto a todos, o solo a otras direcciones, nunca se reutiliza.

* **Si no se abre ninguna aplicación**, usa el comando o la dirección de la ventana, con **Copiar**. Un sitio web no puede saber qué aplicaciones tienes.
* **Tu aplicación pide la contraseña**, o usa tu propia clave SSH. Procy no transmite contraseñas guardadas.
* **El puerto** es el guardado con la [credencial](/docs/remote-access/terminal/#credentials) del dispositivo; si no, 22
  para SSH y 3389 para el escritorio remoto. El nombre de usuario es el de la credencial. Si lo cambias en la ventana,
  este navegador lo recuerda para el dispositivo.
* **Si cambia tu dirección IP**, por ejemplo al pasar de wifi a datos móviles, vuelve a abrirlo. Los túneles necesitan una dirección IPv4.

Para que el botón principal use tu propia aplicación, configura **Ajustes → Perfil → Preferencias → Abrir sesiones en**,
por separado para SSH y para el escritorio remoto. El ajuste se guarda en tu navegador.

{{< hint type=note >}}
Los puertos del servidor se reutilizan para otros dispositivos. Tu cliente SSH puede advertir entonces que la clave de
host de una dirección ha cambiado, porque vio otro dispositivo allí. Elimina la entrada antigua con
`ssh-keygen -R '[<host>]:<port>'`. Si recibes la advertencia para un túnel al mismo dispositivo que antes, averigua el
motivo antes de continuar.
{{< /hint >}}

## Crear un túnel en la interfaz web {#create-a-tunnel-in-the-web-interface}

Puedes empezar desde la página **Túneles** (elige el dispositivo en **Nuevo túnel**) o desde la página de un
dispositivo, pestaña **Túneles**, **Añadir túnel**. Ambas muestran el mismo formulario.

1. **Servicio**: elige a qué quieres llegar. El puerto del dispositivo se rellena automáticamente:

   | Servicio | Puerto del dispositivo |
   | --- | --- |
   | SSH | 22 |
   | RDP | 3389 |
   | VNC | 5900 |
   | HTTP | 80 |
   | HTTPS | 443 |
   | Otro | cualquier puerto; elige TCP, UDP o TCP + UDP |
   | Reenvío | un puerto de *otro* host al que el dispositivo puede llegar (consulta [reenvío de servicios](#reach-other-hosts-through-a-device)) |

   Cambia **Puerto del dispositivo** si el servicio escucha en otro.
2. **Puerto del servidor**: deja **Puerto libre aleatorio**. El servidor elige un puerto libre de su rango de túneles.
3. **Permitido desde**: quién puede conectarse al puerto del servidor.
   * **Solo mi dirección IP actual** (predeterminado): solo la dirección pública desde la que navegas.
   * **Rango de red específico**: una lista separada por comas de direcciones IP o rangos CIDR, por ejemplo `198.51.100.0/24,203.0.113.7`. Solo se admite IPv4.
   * **Sin restricciones (cualquiera puede acceder)**: cualquiera que encuentre el puerto puede llegar al dispositivo.
     Debes marcar **Soy consciente del riesgo**. Evítalo para cualquier cosa delicada. Esta opción solo aparece cuando
     los puertos públicos de tu organización están en **Abiertos a todos**.

   Si se exige una lista de IP, el formulario rechaza una entrada más amplia que /8, como `10.0.0.0/7`.
4. **Cerrar automáticamente**:
   * **Tras una inactividad de *N* min** (activado de forma predeterminada, 5 minutos): el túnel se cierra cuando no han
     pasado datos durante ese tiempo. Desmárcalo para mantener el túnel abierto aunque esté inactivo.
   * **Eliminar después de *h* h *m* min**: cierra el túnel tras un tiempo fijo, se use o no (como máximo 31 días).
5. Si quieres, marca **Guardar en la biblioteca para reutilizarlo más tarde** y ponle un nombre. La configuración del
   túnel se guarda en la pestaña **Túneles** del dispositivo, en **Túneles guardados y reenvío de servicio**.
6. Haz clic en **Crear túnel**.

Si el servidor no puede crear el túnel, el formulario lo indica. Las causas habituales son que nada escucha en el puerto
del dispositivo, que ya existe un túnel a ese puerto con la misma lista de acceso, o que los puertos públicos de tu
organización no lo permiten.

Con los puertos públicos desactivados, el formulario no aparece. La pestaña indica «Los puertos públicos están
desactivados en esta organización.» y muestra en su lugar el comando `procy` para el dispositivo.

{{< hint type=note >}}
El servidor comprueba que el puerto del dispositivo está escuchando antes de abrir el túnel. Un dispositivo también
puede limitar a qué destinos pueden llegar los túneles con `tunnel_allowed` en su `rport.conf`; un túnel fuera de esa
lista se rechaza con "Tunnel destination is not allowed by client configuration."

Un dispositivo cuyo `rport.conf` tiene `accept_from_server = false` no acepta túneles del servidor (consulta [qué acepta
un dispositivo](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Usa `procy forward` para llegar a él.
{{< /hint >}}

## Conectarse {#connect}

Los túneles activos aparecen en la página **Túneles** y en la pestaña **Túneles** del dispositivo, con el puerto del
servidor, quién tiene permitido conectarse y cuándo se cierra el túnel. Selecciona un túnel en la página Túneles para
ver **Conectarse a *dispositivo*** con un comando listo para usar y un botón **Copiar**. El botón **Conectar** (o
**Abrir**) inicia un cliente por ti:

* **SSH**: pide el nombre de usuario en el dispositivo y después abre el cliente SSH de tu sistema mediante un enlace
  `ssh://`, o la extensión Secure Shell para Chrome si la activaste. El comando que muestra es como
  `ssh -p 20417 <user>@usc1-1.connect.procy.sh`.
* **RDP**: descarga un archivo `.rdp` para cualquier cliente RDP, o abre un enlace `rdp://`, según tu preferencia.
* **VNC**: abre un enlace `vnc://` en tu visor VNC.
* **HTTP / HTTPS**: abre la página en una nueva pestaña del navegador.

Configura tus valores predeterminados en **Ajustes → Perfil**: **nombre de usuario RDP predeterminado**, **ancho** y
**alto de ventana preferidos**, **abrir las conexiones RDP fuera del navegador con** y **Usar la extensión Secure Shell
para Chrome**. Se guardan en tu navegador.

El host del túnel es el servidor que mantiene la conexión del dispositivo. En Procy alojado es un nodo regional como
`usc1-1.connect.procy.sh`, con los puertos 20000–30000; tu cortafuegos debe permitirlos como salientes (consulta los
[requisitos de red](/docs/hosted/network-requirements/)). Usa siempre el host y el puerto que muestra el túnel.

## Cerrar un túnel {#close-a-tunnel}

Haz clic en la acción de cerrar junto al túnel en la página Túneles, o en **Eliminar** en el menú del túnel en la
pestaña Túneles del dispositivo. Las conexiones abiertas a través del túnel se cortan.

Los túneles también se cierran cuando un administrador restringe los puertos públicos: al pasar de **Abiertos a todos**
a **Con una lista de IP**, se cierra cada túnel sin lista o con una entrada más amplia de lo permitido; al pasar a
**Desactivados**, se cierran todos los túneles. Sus conexiones abiertas terminan con ellos. La [actividad de
túneles](/docs/remote-access/tunnel-activity/#why-a-connection-ended) muestra una conexión así como «Cerrada: se
restringieron los puertos públicos».

## Cuando el dispositivo se vuelve a conectar {#when-the-device-reconnects}

Un túnel abierto en el sitio web, a través de la API o con `procy tunnel` vuelve cuando su dispositivo se vuelve a
conectar: después de una interrupción de la red, después de que se reinicie el dispositivo o el servidor y, en un
clúster, también cuando el dispositivo vuelve a través de otro nodo. Conserva su id, su puerto si ese puerto está libre
(si no, recibe otro, en el caso de un puerto que había elegido el servidor), su lista de IP, su configuración de proxy y
de autenticación básica, y la hora en que se abrió.

Cada uno se vuelve a comprobar como si se abriera en ese momento: los puertos públicos de tu organización, las
solicitudes de acceso aprobadas, `tunnel_allowed` y `accept_from_server` del dispositivo, y los puertos permitidos del
servidor. Un túnel no vuelve cuando:

* alguien lo cerró;
* los puertos públicos de la organización ya no lo permiten;
* ha pasado su tiempo de **Eliminar después de**. Conserva ese tiempo: un túnel abierto para dos horas se cierra dos
  horas después de abrirse, también si el dispositivo estuvo ausente entretanto;
* estuvo inactivo durante su tiempo de **inactividad**. El tiempo cuenta desde el último uso del túnel, que el servidor
  anota cuando el dispositivo se va y cada pocos minutos mientras el túnel está en uso; la reconexión no lo reinicia.
  Para un túnel anotado por un servidor 0.41 o anterior, que no anotaba su uso, el tiempo cuenta desde que se abrió el
  túnel;
* no puede volver tal como estaba: un puerto que elegiste y que ahora está ocupado (o no hay ningún puerto libre), un
  proxy o una autenticación básica que el servidor no puede configurar;
* se abrió en otra organización, por ejemplo antes de mover el dispositivo. Mover un dispositivo no se lleva sus túneles abiertos;
* la comprobación de `tunnel_allowed` del dispositivo falla o no responde: el dispositivo comprueba sus túneles uno tras
  otro, y los que no reciben respuesta en unos 10 segundos desde la reconexión no vuelven;
* no se puede leer la versión del dispositivo, como en una compilación propia;
* en un clúster, dos nodos tienen copias distintas del túnel (otra lista de IP, autenticación o destino) y no se puede saber cuál es la más reciente.

Un túnel que vuelve mientras aún no se pueden comprobar las solicitudes de acceso del dispositivo se reintenta durante
dos minutos, y no después de su tiempo de **Eliminar después de**; no aparece en la lista hasta que está abierto. Pasado
ese tiempo, se abandona.

Un túnel que vuelve mantiene el límite de transferencia de su organización tal como está: cuando la organización supera
la transferencia de su plan, el túnel vuelve a la velocidad reducida, como los túneles que siguieron abiertos.

En un clúster, cerrar un túnel o restringir su lista de IP queda en la base de datos antes de responder al cambio, para
que se mantenga si el nodo se detiene justo después; si en ese momento no se puede llegar a la base de datos, el cambio
se aplica y se responde igualmente, y se escribe cuando la base de datos vuelve.

El registro del servidor indica qué túnel no volvió y por qué. El dispositivo se conecta en cualquier caso.

Cuando el dispositivo vuelve con una conexión nueva antes de que el servidor note que la antigua ha desaparecido (una
breve interrupción de la red), el servidor cierra primero la conexión antigua y espera hasta unos 3 segundos a que sus
túneles se detengan, para que vuelvan en los mismos puertos.

Un túnel con subdominio recibe su propia ruta en el servidor web para ese subdominio. Cuando el túnel termina y la ruta
no se puede quitar al instante, el servidor lo reintenta en segundo plano y no usa el puerto del túnel hasta que la ruta
desaparece, para que el subdominio nunca lleve a otro dispositivo.

El host de un túnel que volvió es el nodo que mantiene ahora el dispositivo: en un clúster con un nombre por nodo, el
host puede cambiar aunque el puerto se mantenga. Usa siempre el host y el puerto que muestra el túnel.

## Llegar a otros hosts a través de un dispositivo {#reach-other-hosts-through-a-device}

Un dispositivo puede reenviar a otros hosts de su red, por ejemplo la página web de una impresora, un switch o un
servidor sin el cliente de Procy. Elige **Reenvío** como servicio, elige el **Servicio reenviado** (SSH, RDP, HTTP,
...), introduce la **IP / nombre de host de destino** tal como la ve el dispositivo (como `192.168.1.20`) y define el
**Puerto del dispositivo**.

El dispositivo debe tener permitido llegar a ese destino. De forma predeterminada puede llegar a cualquier dirección; su
administrador puede restringirlo con `tunnel_allowed` en `rport.conf`, por ejemplo `tunnel_allowed = ['127.0.0.0/8']`
para permitir túneles solo al propio dispositivo. Una entrada con solo un puerto, como `':22'`, permite ese puerto en el
propio dispositivo; para permitirlo en todos los hosts a los que el dispositivo puede llegar, escribe `'0.0.0.0/0:22'`.
Los clientes hasta la versión 0.30.1 interpretaban `':22'` como el puerto 22 en todos los hosts. Consulta
`rport.example.conf` para ver más ejemplos.

## Gestionar túneles a través de la API {#manage-tunnels-through-the-api}

Todo lo anterior está disponible a través de la API. Los ejemplos usan un [token de
API](/docs/api-and-cli/api-authentication/) y Procy alojado; para tu propio servidor, sustituye `procy.sh` por su
dirección.

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

### Listar túneles {#list-tunnels}

Todos los túneles activos que puedes ver:

```shell
curl -s -u "$CREDS" "$PROCY/tunnels" | jq
```

Los túneles de un dispositivo forman parte de los detalles del dispositivo:

```shell
CLIENT_ID=2ba9174e-640e-4694-ad35-34a2d6f3986b
curl -s -u "$CREDS" "$PROCY/clients/$CLIENT_ID" | jq '.data.tunnels'
```

### Crear un túnel {#create-a-tunnel}

`PUT /clients/{client_id}/tunnels` con la configuración como parámetros de consulta:

```shell
curl -s -u "$CREDS" -X PUT -G "$PROCY/clients/$CLIENT_ID/tunnels" \
  -d remote=22 \
  -d scheme=ssh \
  -d acl=203.0.113.7 \
  -d idle-timeout-minutes=15 | jq
```

*`-G` hace que curl añada los pares `-d` a la URL.*

La respuesta contiene el nuevo túnel:

```json
{
  "data": {
    "id": "1",
    "lhost": "0.0.0.0",
    "lport": "20417",
    "rhost": "0.0.0.0",
    "rport": "22",
    "lport_random": true,
    "scheme": "ssh",
    "acl": "203.0.113.7",
    "idle_timeout_minutes": 15,
    "tunnel_host": "usc1-1.connect.procy.sh"
  }
}
```

Conéctate a `tunnel_host` (o a la dirección de tu servidor, cuando esté vacío) en el puerto `lport`.

Parámetros:

`remote` (obligatorio)
: El puerto del dispositivo, como `22`, o `<host>:<port>` para reenviar a través del dispositivo a otro host, como `192.168.1.20:80`.

`local`
: El puerto del servidor. Omítelo para obtener un puerto libre aleatorio. Debe estar dentro de `used_ports` del servidor
(de forma predeterminada `20000-30000`) y no estar en `excluded_ports`.

`scheme`
: Lo que transporta el túnel: `ssh`, `rdp`, `vnc`, `http`, `https` u otro esquema de URI de hasta 15 caracteres. Se usa
para crear enlaces y para elegir el proxy del navegador.

`protocol`
: `tcp` (predeterminado), `udp` o `tcp+udp`.

`acl`
: Direcciones IPv4 o rangos CIDR separados por comas que pueden conectarse, como `203.0.113.7,198.51.100.0/24`. Omítelo para permitir a cualquiera.

`idle-timeout-minutes`
: Cierra el túnel tras este número de minutos de inactividad. De forma predeterminada 5, como máximo una semana (10080).

`skip-idle-timeout`
: `1` mantiene el túnel abierto aunque esté inactivo. No lo combines con `idle-timeout-minutes`.

`auto-close`
: Cierra el túnel tras un tiempo fijo, como una duración del tipo `90m` o `2h30m` (como máximo 31 días).

`check_port`
: `0` omite la comprobación de que el puerto del dispositivo está escuchando (solo TCP; activada de forma predeterminada).

`name`
: Una etiqueta para el túnel.

`http_proxy`, `host_header`, `auth_user`, `auth_password`
: El proxy de navegador integrado en los servidores autoalojados; consulta [el proxy inverso más abajo](#reverse-proxy-for-web-pages).

Los errores se devuelven con un código que puedes comprobar, por ejemplo `ERR_CODE_TUNNEL_TO_PORT_EXIST` (ya existe un
túnel a ese puerto con la misma lista de acceso), `ERR_CODE_REMOTE_PORT_NOT_OPEN` (nada escucha en el puerto del
dispositivo), `ERR_CODE_LOCAL_PORT_IN_USE` y `ERR_CODE_INVALID_ACL`. En Procy alojado, una organización que ha alcanzado
su [límite de transferencia estricto](/docs/hosted/billing-and-usage/#when-you-reach-the-transfer-allowance) recibe
`403` con `ERR_CODE_TRANSFER_LIMIT` para los túneles nuevos.

Cuando los [puertos públicos](#public-ports-in-your-organization) de tu organización no permiten el túnel, la respuesta
llega antes de preguntar nada al dispositivo:

| Código | HTTP | Mensaje |
| --- | --- | --- |
| `ERR_CODE_PUBLIC_PORTS_OFF` | 403 | Public ports are off in this organization. Connect with procy forward instead: procy forward DEVICE PORT. |
| `ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED` | 400 | This organization allows public ports only with an IP list. Add the addresses that may connect. |
| `ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE` | 400 | *entry* is wider than this organization allows (at most /8 for IPv4, /32 for IPv6). |
| `ERR_CODE_PUBLIC_PORTS_UNKNOWN` | 503 | The server couldn't check this organization's public ports setting. Try again in a minute. |

`ERR_CODE_PUBLIC_PORTS_UNKNOWN` significa que el servidor no pudo leer el ajuste. En ese caso no abre ningún puerto
nuevo ni cierra ninguno abierto. Un dispositivo que rechaza las conexiones establecidas por el servidor responde `409`
con `ERR_CODE_DEVICE_REFUSES_SERVER`: "NAME doesn't accept connections made by the Procy server (its [connections]
accept_from_server setting)."

### Cambiar quién puede conectarse {#change-who-may-connect}

Reemplaza la lista de acceso de un túnel en funcionamiento:

```shell
curl -s -u "$CREDS" -X PUT "$PROCY/clients/$CLIENT_ID/tunnels/1/acl" \
  -H 'Content-Type: application/json' \
  --data-raw '{"acl": "203.0.113.7,198.51.100.0/24"}'
```

Las conexiones abiertas desde una dirección que la nueva lista no permite terminan al instante; las de direcciones
permitidas continúan. La actividad de túneles muestra cada una de las terminadas como «Terminada: ya no está en la lista
de IP del túnel». A través del proxy del navegador, también terminan las páginas y los websockets abiertos desde una
dirección así. Una lista no válida no cambia nada, y tampoco una que los puertos públicos de tu organización no
permiten: la respuesta es el código de la tabla anterior.

### Cerrar un túnel a través de la API {#close-a-tunnel-through-the-api}

```shell
curl -s -u "$CREDS" -X DELETE "$PROCY/clients/$CLIENT_ID/tunnels/1"
```

Añade `?force=1` para cerrarlo aunque haya conexiones abiertas.

### Túneles guardados {#stored-tunnels}

Los túneles guardados son configuraciones de túnel guardadas por dispositivo: `GET`, `POST`, `PUT` y `DELETE` en
`/clients/{client_id}/stored-tunnels`. Consulta la [referencia de la API](/docs/api/).

Guardar un túnel que los puertos públicos de tu organización no dejarían iniciar se rechaza con el mismo código que
iniciarlo. Los túneles guardados antes de un cambio se mantienen; la interfaz web marca los que no pueden iniciarse, por
ejemplo «No puede iniciarse mientras los puertos públicos estén desactivados».

## Túneles que abre el propio dispositivo {#tunnels-the-device-opens-itself}

Un dispositivo también puede abrir túneles al arrancar, indicados como `remotes` en su `rport.conf`:

```toml
[client]
  remotes = ['22', '3389:3389']
```

`'22'` deja disponible el puerto 22 del dispositivo en un puerto aleatorio del servidor; `'2222:22'` usa el puerto 2222
del servidor. Estos túneles se mantienen mientras el dispositivo está conectado y tienen un puerto abierto todo el
tiempo, así que es preferible usar [túneles bajo demanda](/docs/remote-access/on-demand-tunnels/), salvo que necesites
un puerto fijo.

Los túneles propios del dispositivo siguen los puertos públicos de tu organización como cualquier otro. Un túnel que el
ajuste no permite no se abre; el dispositivo se conecta igualmente, y todo lo demás funciona: comandos, scripts,
terminales y `procy forward`. Esto también vale para los clientes antiguos. Un dispositivo con
`accept_from_server = false` no abre túneles propios: registra
`remotes are ignored: [connections] accept_from_server = false` y se conecta sin ellos.

## Proxy inverso para páginas web {#reverse-proxy-for-web-pages}

**Solo autoalojado.** Un servidor autoalojado puede poner su propio proxy inverso HTTPS delante de un túnel, de modo que
abres la interfaz web de un dispositivo (router, switch, NAS) con el certificado válido del servidor en lugar del
certificado autofirmado del dispositivo y, si quieres, protegida por un nombre de usuario y una contraseña. El mismo
proxy sirve [noVNC](/docs/remote-access/novnc-proxy/) y [RDP en el navegador](/docs/remote-access/rdp-proxy/). No está
disponible en Procy alojado; la interfaz web oculta la opción cuando el servidor no la ofrece.

{{< mermaid class="text-center">}}
flowchart LR
  0[Tu navegador] --> 1[Proxy HTTPS en el servidor] --> 2[Túnel] --> 3[Cliente de Procy] --> 4[Servidor web]
{{< /mermaid >}}

Actívalo con un certificado y una clave en la sección `[server]` de `rportd.conf` y reinicia `rportd`:

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
```

El certificado debe coincidir con el nombre de host con el que abres los túneles, así que accede al servidor por su
nombre, no por su dirección IP. Si ejecutas la API con el mismo nombre, puedes usar el mismo certificado. También puedes
dejar que el servidor obtenga un certificado por sí mismo con `tunnel_enable_acme` (consulta [el ACME
integrado](/docs/self-hosting/securing-rportd-with-https/#use-the-built-in-acme)).

Con el proxy activado, el formulario de túneles muestra **Abrir en el navegador mediante el proxy HTTP integrado** para
HTTP y HTTPS. A través de la API, añade `http_proxy=1`:

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=192.168.1.1:443 \
  -d scheme=https \
  -d acl=203.0.113.7 \
  -d http_proxy=1 \
  -d host_header=router.lan \
  -d auth_user=admin \
  -d auth_password='<password>' | jq
```

* El proxy escucha en el puerto del túnel en el servidor; el túnel sin procesar que hay detrás solo está vinculado a
  localhost. La lista de acceso se aplica al proxy.
* `host_header` sustituye la cabecera `Host` enviada al dispositivo, para servidores web que necesitan un nombre
  concreto. De forma predeterminada se transmite la cabecera de tu navegador.
* `auth_user` y `auth_password` (ambos o ninguno) ponen una autenticación HTTP básica delante de la página.

Abre `https://procy.example.com:<lport>/`, o la `tunnel_url` de la respuesta si el servidor usa [subdominios](/docs/remote-access/tunnels-on-subdomains/).
