---
title: "Agentes de IA (MCP) con acceso limitado a tus dispositivos"
weight: 60
slug: agent-access
source_hash: c7f57b3faeeee7e9a34164796f24886d95126b564c773080500ac3b574394ebf
---
{{< toc >}}

El acceso de agentes de IA permite que un agente de IA, como Claude, un asistente de tu editor o tu propio agente, haga unas pocas cosas elegidas en
tus dispositivos y nada más. Un administrador publica **herramientas** con nombre; el agente se conecta al endpoint
[MCP](https://modelcontextprotocol.io) del servidor con un token y ve y usa exactamente las herramientas que se le han publicado. Cada llamada
queda en el registro de auditoría, las llamadas arriesgadas esperan la aprobación de una persona y un solo interruptor detiene a todos los agentes a la vez.

Está desactivado hasta que un administrador lo activa, y no hay nada disponible para un agente hasta que se le publica.

## Cómo encaja todo {#how-it-fits-together}

- Un **agente** es la identidad propia de un agente de IA, con sus propios tokens y límites. No es un usuario: no tiene contraseña ni
  derechos de usuario, y no puede iniciar sesión en la interfaz web ni usar la API. En las solicitudes de acceso y en los historiales de trabajos aparece como
  `agent:<name>/<id>` (ningún nombre de inicio de sesión puede empezar por `agent:`).
- Una **herramienta** es una cosa que un agente puede hacer, en dispositivos que eliges uno a uno:
  - un **script** de la biblioteca, en la versión que elijas, con los **parámetros** que declares (tipo, longitud, patrón, valores
    permitidos), o
  - **peticiones HTTP** a un servicio al que se llega a través de los dispositivos (por ejemplo, una API web local en `127.0.0.1:8080`),
    limitadas a los métodos y prefijos de ruta que elijas, con cabeceras cuyos valores proceden del almacén seguro.
- Una **llamada** es un uso de una herramienta por parte de un agente. Las llamadas aparecen en **Agentes de IA → Actividad** y en el registro de auditoría.

Los agentes nunca ven dispositivos, herramientas ni nada que no se les haya publicado, ni siquiera sus nombres.

## Activarlo {#turn-it-on}

Los administradores abren **Ajustes → Agentes de IA**:

1. Activa el acceso de agentes para la organización (el interruptor pasa a **Los agentes pueden llamar a herramientas**).
2. En **Agentes**, crea un agente, por ejemplo `triage`. Sus límites predeterminados son 30 llamadas por minuto y 2 a la vez.
3. Crea un **token** para él y cópialo: solo se muestra una vez. Ponle una fecha de caducidad si puedes.
4. En **Herramientas**, publica una herramienta para el agente (ver más abajo).
5. En **Conectar**, copia la configuración para el cliente del agente.

## Publicar un script {#publish-a-script}

Elige un elemento de la biblioteca, la versión que se ejecutará, los dispositivos y los agentes. La herramienta ejecuta exactamente esa versión: editar el
elemento más tarde no cambia nada hasta que un administrador vuelva a publicar la herramienta con la nueva versión (el editor lo ofrece).
Si se elimina el elemento o la versión, la herramienta deja de funcionar en lugar de ejecutar otra cosa.

Declara los parámetros del script. Cada valor llega al script como una variable llamada `PROCY_PARAM_<NAME>`, definida al principio del
script y entrecomillada para su shell:

| Dispositivo | Script | Variable |
| --- | --- | --- |
| Linux, macOS | `sh`, `bash`, `dash`, `zsh`, `ksh` (también un intérprete vacío con una línea `#!` de este tipo) | `$PROCY_PARAM_SERVICE` |
| Windows | PowerShell | `$PROCY_PARAM_SERVICE` |
| Windows | `cmd` | `%PROCY_PARAM_SERVICE%` |

```sh
#!/bin/sh
# reinicia un servicio que nombra el agente (un parámetro "service", patrón [a-z0-9-]+)
systemctl restart "$PROCY_PARAM_SERVICE"
```

Procy comprueba cada valor con su declaración antes de ejecutar nada, y rechaza los valores que un shell podría interpretar como
código: saltos de línea y caracteres de control en todos los casos, caracteres fuera de ASCII para PowerShell y, para `cmd`, todo lo que no sean
letras, dígitos, espacios y `_ . , : @ + = / \ -`. Un script cuyo intérprete Procy no sabe entrecomillar (por ejemplo, Python)
solo se puede publicar sin parámetros. Aun así, escribe scripts que usen las variables como datos: entrecomíllalas y no
las pases a `eval`, `Invoke-Expression` ni a otro shell. El entrecomillado no impide que el comando que recibe un valor lo interprete como una opción
o una ruta: un valor que empieza por `-` (`--force`) es una opción para la mayoría de los comandos, y `..`
o `\` (permitido para `cmd`) pueden salir de una carpeta. Da a los parámetros un patrón que rechace lo que el script no espera, como
`[a-z0-9][a-z0-9-]*`, y pon `--` antes de los valores en las líneas de comandos que lo admitan.

El editor de herramientas indica cuándo la versión elegida se ejecuta como root (o como administrador): en ese caso, una llamada de un agente puede hacer
todo lo que hace el script con esos derechos.

Nunca uses parámetros para secretos: los envía un agente, y el script que Procy envía al dispositivo los define al principio, así que
el valor está en el comando del trabajo, que el servidor guarda en el historial de trabajos del dispositivo (pueden
leerlo los miembros que pueden ejecutar comandos)
y que el dispositivo muestra en su lista de procesos mientras se ejecuta. Marca un parámetro como **confidencial**
(**Ocultar a las personas que aprueban, en la actividad y en el registro de auditoría**) para mantener su valor
fuera del registro de auditoría, de la lista de actividad de Procy y de lo que se muestra a quienes aprueban; el historial de trabajos lo sigue teniendo.

## Publicar peticiones HTTP {#publish-http-requests}

Indica el host y el puerto del servicio tal como los ve el dispositivo (`127.0.0.1` de forma predeterminada), si es HTTPS o no, los **métodos** (`GET` y
`HEAD`, salvo que añadas más) y los **prefijos de ruta** que puede usar un agente, por ejemplo `/api/v1/status/`. Procy rechaza las rutas
que salen de los prefijos, también mediante `..`, caracteres codificados o un segundo host, y nunca sigue una redirección, de modo que un
servicio no puede enviar la petición del agente a otro sitio.

Las cabeceras del almacén seguro (por ejemplo `Authorization: Bearer <value>`) las añade el servidor. Un agente nunca ve sus
valores: Procy los elimina de lo que responde el servicio, también cuando están codificados. Un valor debe tener al menos 6 caracteres; Procy
lo lee con el grupo del almacén seguro que tenía cuando se publicó la herramienta, así que mover el valor a otro grupo detiene la herramienta.

Las respuestas se cortan a 64 KiB salvo que elijas más (hasta 1 MiB), y una petición dispone de 30 segundos salvo que elijas hasta 120.

## Aprobaciones {#approvals}

Cada herramienta indica qué llamadas necesitan la aprobación de una persona:

- **Cada llamada necesita la aprobación de una persona**, el valor predeterminado para los scripts.
- **Aprobación solo para escrituras**, el valor predeterminado para las herramientas HTTP: los métodos distintos de `GET` y `HEAD`.
- **Sin aprobación (arriesgado)**: solo para scripts y peticiones que no pueden causar ningún daño.

La solicitud en Procy muestra a quien aprueba el agente, la herramienta, lo que se ejecutaría y cada argumento completo: para un script,
el valor de cada parámetro; para una petición HTTP, el método, la ruta completa y el cuerpo exacto. Los caracteres de control y de formato
invisibles se escriben explícitamente (`<U+202E>`), un `<U+` que haya enviado el agente se escribe `<U+003C>U+` para que no pueda hacerse pasar
por uno, y los caracteres fuera de ASCII se marcan, de modo que quien aprueba lee lo que se enviaría. Los únicos valores que no se muestran son
los de los parámetros confidenciales: quien aprueba ve que el agente eligió uno y cuántos caracteres tiene. El correo
a quienes aprueban solo nombra el agente y el dispositivo, y remite a la solicitud en Procy: no contiene nada de lo que envía la llamada.

Una llamada que necesita aprobación envía como máximo 16 KB en total (sus argumentos, ruta y cuerpo, tal como se muestran a quien aprueba), o
se rechaza indicando el motivo: aparte de los valores confidenciales, Procy nunca pide a una persona que apruebe lo que no puede mostrar
completo. La solicitud de un agente solo se puede aprobar en su página, debajo de sus detalles: la lista de solicitudes ofrece **Revisar**
para ella, no **Aprobar**, y el servidor rechaza una aprobación que no venga con los detalles que mostró la página (a una página más
antigua se le indica que se recargue). Procy olvida los detalles en cuanto se ha ejecutado la llamada, o la solicitud se ha denegado, cancelado o
ha caducado (en un minuto aproximadamente), y como muy tarde al cabo de un día.

Una llamada que necesita aprobación no se ejecuta. Procy registra una [solicitud de acceso](/docs/remote-access/access-requests/) que nombra
el agente, la herramienta y los argumentos (los confidenciales, ocultos) y responde al agente que la llamada espera aprobación,
con un `call_id`. Una vez que una persona la aprueba, el agente vuelve a llamar a la herramienta con exactamente los mismos argumentos, y se ejecuta
una vez: la aprobación termina tras esa llamada. Otra llamada, o la misma herramienta con otros argumentos, necesita su propia aprobación. El
agente puede preguntar a la herramienta integrada `procy_call_status` si ya se ha decidido su llamada.

En un dispositivo de un grupo de clientes que requiere solicitudes de acceso aprobadas, un agente también necesita una
aprobación antes de las llamadas que no necesitan
ninguna propia: pide una hora en el dispositivo (o en el servicio), o la aprobación más larga del grupo si es más corta,
y sus llamadas se ejecutan hasta que termina la aprobación. Solo cuenta una solicitud de tiempo así: una aprobación para una llamada permite que esa llamada
se ejecute una vez y nada más, aunque siga vigente. Editar o eliminar una herramienta termina las aprobaciones de sus llamadas y cancela
las que están en espera.

Quién aprueba lo definen los ajustes de solicitudes de acceso de los grupos de clientes; en los dispositivos que no los
tienen, deciden los administradores. Solo
una persona con la sesión iniciada en la interfaz web puede aprobar.

Un agente no puede usar un dispositivo de un grupo de clientes que solo permite aprobaciones de sesiones grabadas (un
[terminal grabado](/docs/remote-access/access-requests/#recorded-terminal-only), un
[escritorio remoto grabado](/docs/remote-access/access-requests/#recorded-remote-desktop-only) o ambos): no puede pedirla
ahí, y una aprobación que obtuvo antes de activarse el ajuste ya no permite ejecutar ninguna llamada.

Las aprobaciones de un agente terminan, y sus solicitudes en espera se cancelan, cuando se desactiva o elimina el agente, cuando se elimina su último
token y cuando se desactiva el acceso de agentes; una solicitud que el agente estuviera registrando en ese momento también se cancela. Un agente
pide como `agent:<name>/<id>`, así que un agente creado más tarde con el mismo nombre no tiene ninguna de las aprobaciones del anterior. Un agente puede
tener como máximo 10 solicitudes en espera y hacer 100 al día; por encima de eso, las llamadas que necesitan una aprobación se rechazan, con el
motivo, durante un tiempo.

## Conectar un agente {#connect-an-agent}

El endpoint es `https://<your server>/api/v1/mcp` (se muestra en **Agentes de IA → Conectar**). Los agentes envían su token como
`Authorization: Bearer <token>`.

Con **Claude Code**:

```sh
claude mcp add --transport http procy https://procy.example.com/api/v1/mcp \
  --header "Authorization: Bearer <token>"
```

**Claude** (web, escritorio): en **Settings → Connectors**, añade un conector personalizado con el endpoint como URL, y añade la
cabecera `Authorization` con el valor `Bearer <token>` en su configuración avanzada.

**VS Code** (`.vscode/mcp.json`; VS Code pide el token una vez y lo guarda):

```json
{
  "inputs": [{ "type": "promptString", "id": "procy-token", "description": "Procy agent token", "password": true }],
  "servers": {
    "procy": {
      "type": "http",
      "url": "https://procy.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer ${input:procy-token}" }
    }
  }
}
```

**Cursor** (`~/.cursor/mcp.json`):

```json
{
  "mcpServers": {
    "procy": {
      "url": "https://procy.example.com/api/v1/mcp",
      "headers": { "Authorization": "Bearer <token>" }
    }
  }
}
```

También funcionan otros clientes que hablan MCP sobre Streamable HTTP: el endpoint sirve la versión del protocolo `2026-07-28` y las
anteriores, de `2025-03-26` a `2025-11-25`.

## Detener a los agentes {#stop-agents}

- **Detener todos los agentes**: desactiva el acceso de agentes en **Ajustes → Agentes de IA**. Todos los nodos rechazan
  de inmediato las llamadas nuevas, y las llamadas
  en curso se detienen en cuestión de segundos.
- Desactiva o elimina un agente, o elimina su token: lo mismo, para ese agente.
- Retira la publicación de una herramienta o modifícala: se detienen sus llamadas en curso.

Un agente puede enviar 300 peticiones por minuto, contadas en todos los nodos, incluidas las rechazadas; por encima de eso, el endpoint responde
`429` hasta el minuto siguiente (cada nodo lo recuerda, así que no cuenta esas peticiones). Un inicio de sesión fallido (un token
incorrecto) no se cuenta contra una dirección: los tokens de agente contienen un secreto de 256 bits que no se puede
adivinar, y bloquear una dirección dejaría fuera a todos los agentes que hay detrás.

Un script que ya se ha iniciado en un dispositivo sigue ejecutándose allí hasta que termina o alcanza su tiempo límite: Procy deja de
esperarlo y registra la llamada como cancelada, pero no puede detenerlo en el dispositivo.

## Qué se registra {#what-is-recorded}

Cada llamada queda en el registro de auditoría (aplicación `agent.tool`) con el agente (`agent:<name>/<id>`), la herramienta y su versión,
el dispositivo, los argumentos (los confidenciales como `[redacted]`, los largos recortados; para HTTP, el método, la ruta y un hash del
cuerpo) y el resultado. Un rechazo se registra una vez; el mismo tipo de rechazo repetido, de la misma herramienta en el mismo dispositivo,
se cuenta, envíe lo que envíe el agente, y el recuento se registra aproximadamente un minuto después. El texto que eligió un agente (un nombre, un valor)
se recorta a 64 caracteres dondequiera que Procy lo repita: en sus respuestas, en el registro del servidor y en el registro de auditoría. Una organización
en solo lectura, o que ha superado su límite de transferencia, también rechaza a los agentes, pero solo después de comprobar su token. Los cambios en
agentes, tokens, herramientas y el interruptor se registran con el administrador que los hizo; cuando los hace un operador de la plataforma,
también se avisa por correo a los administradores de la organización, como con el token de API de una cuenta de servicio. Lo que recibió un agente
se conserva un día, para que `procy_call_status` pueda responderle, y después se olvida; las propias llamadas se
conservan 90 días (el registro de auditoría guarda su propio registro). Las versiones de la biblioteca que ejecuta una
herramienta se conservan cuando se depuran
las versiones antiguas.

## El riesgo que queda {#the-risk-that-remains}

Trata a un agente como a un usuario al que puede estar dirigiendo cualquiera que pueda ponerle texto delante: una página web, un correo, una incidencia o
la salida de un dispositivo. Procy limita lo que puede hacer; no puede hacer que haga lo correcto.

- **La salida no es de confianza.** Procy marca lo que respondió un dispositivo o un servicio como datos no fiables, entre marcadores que el dispositivo
  no puede falsificar, y se lo indica al agente, pero que un cliente y su modelo lo tengan en cuenta depende de ellos.
- **Las herramientas son tan seguras como las hagas.** Un script que ejecuta lo que se le da, o un endpoint de un servicio que cambia cosas
  mediante `GET`, da ese poder al agente. Publica herramientas acotadas, mantén la aprobación **Cada llamada necesita la
  aprobación de una persona** para todo lo que
  modifique un dispositivo y da a los agentes los menos dispositivos posibles.
- **Las aprobaciones muestran lo que se ejecuta, no lo que significa.** Lee los argumentos, y el cuerpo, antes de aprobar.
- **Los tokens son llaves.** Quien tenga el token de un agente es ese agente. Pon caducidad a los tokens, guárdalos en el almacén de secretos
  del cliente y elimínalos cuando hayas terminado.
- **Secretos dentro de otras codificaciones.** Procy elimina un valor del almacén seguro de las respuestas en las codificaciones que conoce (texto plano, URL,
  Base64, JSON); un servicio que lo devuelva transformado de otra forma, o como parte de un valor codificado más grande, podría seguir
  mostrándolo.
- **Los nombres de los dispositivos llegan al agente.** Una herramienta enumera sus dispositivos por nombre (solo letras, dígitos, espacios y `. _ : -`; dos
  dispositivos con el mismo nombre llevan sus IDs entre paréntesis), así que quien pone nombre a un dispositivo puede poner palabras delante del agente.
  Una llamada designa un dispositivo con la denominación exacta que muestra uno solo de ellos, o se rechaza.
- **Los parámetros son visibles en el dispositivo y en el historial de trabajos**, incluidos los confidenciales, para cualquiera que pueda leer los
  procesos del dispositivo o que pueda ejecutar comandos en Procy.
