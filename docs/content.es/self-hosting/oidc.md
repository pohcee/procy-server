---
title: "Iniciar sesión con Google o Microsoft (OpenID Connect, SSO)"
weight: 80
slug: oidc
source_hash: 0e0834ba8f099234cbc1e8a3bc814708c981f5924f4fad7a6811f3a94473bd6b
---
{{< toc >}}

Permite que los usuarios de un servidor autoalojado inicien sesión con Google, Microsoft (cuentas profesionales y educativas de Microsoft Entra ID) u
otro proveedor de OpenID Connect en lugar de una contraseña, o además de ella. En [procy.sh](https://procy.sh), el inicio de sesión con Google y Microsoft
ya está activado. Con `[oidc]` activado, la página de inicio de sesión muestra un botón por proveedor, como **Iniciar sesión con Google** e
**Iniciar sesión con Microsoft**, junto al formulario de contraseña. El servidor nunca ve una contraseña de Google o Microsoft: el
proveedor inicia la sesión del usuario y el servidor verifica el ID token que recibe de vuelta.

Un servidor, y una organización, pueden tener miembros de todos los proveedores a la vez: Alice inicia sesión con Google, Bob con
Microsoft, y la misma persona puede usar ambos para el mismo nombre de inicio de sesión.

## Cómo se asocian las cuentas {#how-accounts-are-matched}

Todos los proveedores funcionan igual: la dirección de correo de la cuenta del proveedor se asocia con un nombre de inicio de sesión existente de
este servidor, bien porque el proveedor avala la dirección, bien porque la confirma un código enviado a ella por correo.

* **Un inicio de sesión nunca crea una cuenta.** Inicia sesión en un nombre de inicio de sesión existente cuyo nombre de usuario es la dirección de correo de la
  cuenta. Las direcciones se comparan solo en minúsculas ASCII; una dirección con cualquier otro carácter (una letra parecida,
  como el signo Kelvin en lugar de la K) no coincide con ningún nombre de inicio de sesión. Los usuarios siguen procediendo de un administrador, de una invitación o del
  [registro de autoservicio](/docs/self-hosting/multi-tenancy/#self-service-signup), donde las cuentas de Google y Microsoft
  se registran de la misma forma. Añadir un miembro nunca indica qué proveedor usará.
* **El proveedor avala la dirección**, cada uno a su manera:
  * **Google:** solo las direcciones que gestiona Google: cuentas de Gmail y de Google Workspace. Una cuenta de Google de consumo
    registrada con otra dirección (que su titular quizá ya no controla) se rechaza (`unmanaged_email`), al igual que
    una sin verificar (`email_unverified`). Google nunca recibe un código.
  * **Microsoft:** solo un **miembro** del inquilino (tenant) del token (`acct` 0, y ningún `idp` que nombre a otro emisor) cuyo
    inquilino verificó el dominio de la dirección (`xms_edov` true). Con `tenant` definido, también la dirección de un miembro en un
    dominio de los `allowed_domains` de ese proveedor. Nunca la dirección de un invitado (`acct` 1): para un invitado, `xms_edov` solo
    indica cómo inició sesión el invitado en su propia organización, y el administrador del inquilino que invita puede asignar cualquier dirección a un invitado.
    Las cuentas personales de Microsoft (outlook.com, hotmail.com) se rechazan (`personal_account`).
  * **Otro proveedor:** cuando su ID token indica `email_verified`.
* **En los demás casos, un código confirma la dirección.** Consulta [más abajo](#when-the-provider-doesnt-vouch-for-the-address). Una
  cuenta de Microsoft sin dirección de correo escribe su dirección profesional, que se confirma de la misma forma.
* **El primer inicio de sesión fija la cuenta del proveedor** al nombre de inicio de sesión: el emisor y el sujeto en Google; el inquilino
  y el object id del usuario en Microsoft (nunca el correo ni el UPN). Después, el nombre de inicio de sesión se encuentra por esa fijación, aunque
  cambie el correo, sin código, y una cuenta distinta del mismo proveedor que más tarde reclame la dirección se rechaza
  (`account_mismatch`), también la cuenta de la misma persona en otro inquilino de Microsoft e incluso después de un código. Un nombre de inicio de sesión tiene
  como máximo una fijación por proveedor, es decir, una cuenta de Google y una de Microsoft. La política de inicio de sesión de la organización se comprueba
  antes de fijar nada, así que un inicio de sesión rechazado no vincula nada.
* **Una dirección solo vincula un nombre de inicio de sesión mientras este no tenga una fijación de otro proveedor configurado.** Quien inicia sesión con
  Google y luego prueba con Microsoft recibe `other_provider` («Inicia sesión de esa forma y luego añade tu cuenta de Microsoft
  en «Formas de iniciar sesión» de tu perfil»), que solo se muestra una vez avalada o confirmada la dirección. La conecta desde su perfil
  ([más abajo](#connect-another-provider)); las direcciones no tienen por qué coincidir.
* **Las fijaciones de un proveedor que ya no está configurado no dejan a nadie fuera, pero tampoco abren la cuenta.** Cuando las únicas
  fijaciones de un nombre de inicio de sesión son de proveedores retirados de `[oidc]` (por ejemplo, un proveedor genérico sustituido por otro
  emisor), un inicio de sesión mediante un proveedor configurado lo vincula por la dirección solo después de un **código enviado por correo a la
  dirección**, sea cual sea el proveedor y avale lo que avale; el nuevo vínculo se notifica por correo a la cuenta y queda auditado.
  Sin `[smtp]`, ese inicio de sesión se rechaza (`email_confirmation_unavailable`); la persona inicia sesión con su
  contraseña, o un administrador quita las fijaciones antiguas (ver más abajo). Por tanto, retirar un proveedor durante un tiempo nunca permite que
  otro se quede con sus cuentas solo por el correo.
* **Una excepción mantiene funcionando una configuración que no ha cambiado:** las fijaciones escritas por la versión anterior a la de varios proveedores
  (no tienen grupo de emisor), por ejemplo de un emisor sustituido entonces. El **proveedor heredado** (ver más abajo) vincula
  ese nombre de inicio de sesión por la dirección sin código, como hacía esa versión, cuando avala la dirección según las reglas de esa
  versión (un correo verificado; para Google, una dirección de Gmail o Workspace), y solo cuando **todas** las fijaciones antiguas del
  nombre de inicio de sesión son de ese tipo. El vínculo queda auditado y, cuando el servidor puede enviar correo, se notifica a la cuenta. Otro
  proveedor, o una fijación escrita por esta versión (aunque sea de un proveedor retirado después), sigue necesitando el código.
* **El emisor de Google es uno solo, con o sin `https://`**: los ID tokens de Google pueden nombrarlo `accounts.google.com`, y
  las versiones anteriores lo fijaban tal como venía en el token. Esas fijaciones corresponden a la misma cuenta de Google.
* **Quitar fijaciones antiguas en un servidor que no puede enviar correo:** un administrador abre el miembro en la página **Usuarios**
  y quita sus cuentas de inicio de sesión, o llama a `GET /api/v1/users/{user}/oidc-identities` para verlas y a
  `DELETE /api/v1/users/{user}/oidc-identity` (todas las fijaciones; con `?provider=<id>`, las de un proveedor configurado). Las fijaciones de un
  proveedor que ya no está configurado solo se quitan con la llamada sin `provider`. El siguiente inicio de sesión vincula entonces el nombre de inicio de sesión por
  su dirección, mediante un proveedor que la avale.
* Un administrador quita una fijación en la página **Usuarios** (`DELETE /api/v1/users/{user}/oidc-identity?provider=<id>`;
  sin `provider`, todas) cuando alguien cambia de cuenta; `GET /api/v1/users/{user}/oidc-identities` las enumera,
  y los miembros ven las suyas en `GET /api/v1/me/oidc-identities`. Renombrar un nombre de inicio de sesión también quita las fijaciones. Cada fijación
  nueva se escribe en el registro de auditoría y se notifica por correo a la cuenta (cuando el servidor puede enviar correo).
* **El servidor no pide un segundo factor.** El proveedor impone el suyo (verificación en dos pasos de Google, MFA de Microsoft Entra
  o acceso condicional), así que un inicio de sesión único no pide ningún código TOTP ni 2FA. Para exigir un segundo factor a todos los
  miembros, impónlo en el proveedor.
* Un miembro de varias organizaciones recibe el mismo selector de organización que tras una contraseña. La sesión es la misma que
  tras un inicio de sesión con contraseña (token, duración, permisos), y recuerda el proveedor (`auth_provider` de
  `GET /api/v1/me`).

## Cuando el proveedor no avala la dirección {#when-the-provider-doesnt-vouch-for-the-address}

Una cuenta de Microsoft cuyo inquilino no verificó el dominio, un invitado, una cuenta cuyo token no tiene `acct` ni `xms_edov`,
o un proveedor genérico sin `email_verified`: en lugar de rechazarlos, el servidor envía un código por correo a la dirección y la
página lo pide. Una cuenta de Microsoft que no envía dirección pide primero la dirección profesional de la persona (`POST
/api/v1/oidc/confirm/email`); una dirección escrita nunca se da por buena antes de que vuelva su código.

* **El buzón es lo que demuestra la dirección.** Introducir el código permite que la cuenta del proveedor que lo pidió inicie sesión como el
  titular de la dirección, así que la página (`POST /api/v1/oidc/confirm/info`, con los datos del servidor, nunca de la URL) y
  el correo nombran esa cuenta (su nombre de inicio de sesión y su nombre visible tal como los envió el proveedor y, en Microsoft, su
  ID de inquilino) y lo dicen claramente. El correo también indica la hora, la dirección del cliente y el navegador de la solicitud. Quien
  reciba un código que no ha pedido puede ignorarlo: sin el código no cambia nada.
* El código tiene 6 dígitos, vale 10 minutos y 5 intentos, una sola vez, y solo en el navegador que inició el inicio de sesión
  (`POST /api/v1/oidc/confirm`, con la cookie de la confirmación). Se guarda como hash. Una página de código válida abierta en
  otro navegador se rechaza, pero no cuenta como intento para el bloqueo por IP; uno inventado, sí.
* Como máximo 5 códigos por hora por dirección y por cuenta del proveedor, y 20 por dirección del cliente (una dirección IPv6 cuenta
  por su /64), también para una dirección escrita. Cada recuento y su nuevo código son un único paso bajo un bloqueo de la base de datos, así que las peticiones
  en paralelo, en cualquier número de nodos, nunca superan un límite.
* La página y el correo son los mismos tenga o no la dirección un nombre de inicio de sesión; solo tras el código correcto el
  inicio de sesión indica «No hay ninguna cuenta para …».
* El correo nombra el servidor y la cuenta del proveedor que lo pidió (en Microsoft, su ID de inquilino), y dice que nunca se
  comparta el código.
* Con el código correcto, el inicio de sesión o el registro continúa como si el proveedor hubiera avalado la dirección: la identidad queda fijada, así que los
  inicios de sesión posteriores no necesitan código. En un registro, el código es un paso del mismo registro (el nombre de la organización se mantiene).
* Cada paso queda en el registro de auditoría (`confirmation_sent`, `confirmation_wrong_code`, `confirmation_confirmed`), y
  funciona en todos los nodos de un clúster.
* **El servidor debe poder enviar correo:** `[smtp]` o el sistema de correo del registro. Sin ninguno, estos inicios de sesión se rechazan
  con `email_confirmation_unavailable` (o `email_required` cuando Microsoft no envió dirección); los miembros inician sesión con
  su contraseña.

## Conectar otro proveedor {#connect-another-provider}

Un miembro que inicia sesión con un proveedor añade otro en su **Perfil**, en **Formas de iniciar sesión** (**Añadir una
cuenta de Microsoft**). Todas las cuentas que aparecen ahí abren el mismo usuario, y la fila de la que usó esta sesión
lo indica. Solo funciona
desde una sesión iniciada **en el sitio web**: una sesión creada al iniciar sesión con contraseña (con su segundo factor, cuando se
exige) o con un proveedor en el sitio web, o creada a partir de una sesión así al cambiar de organización. Nunca una
sesión de `procy login` (aunque la haya aprobado una sesión del sitio web), un token de API ni una sesión anterior a esta versión.
La sesión debe ser de los últimos 15 minutos (si no, `reauth_required`; vuelve a iniciar sesión), y solo para esa
sesión **y ese navegador**:

1. `POST /api/v1/me/oidc-connect {provider}` define una cookie que vincula la conexión a este navegador y devuelve la
   dirección a la que va el navegador (`GET /api/v1/oidc/login?connect=…`, válida una vez durante 2 minutos y solo con la
   cookie: en cualquier otro navegador no hace nada).
2. El proveedor inicia la sesión de la persona y devuelve el navegador a la interfaz web con un código de conexión.
3. La interfaz web muestra la cuenta del proveedor según el servidor (`POST /api/v1/me/oidc-connect/pending {code}`) y el
   nombre de inicio de sesión que abrirá, y pregunta **¿Añadir esta forma de iniciar sesión?**; nunca conecta por sí sola. Cuando la dirección de la cuenta
   no es la del nombre de inicio de sesión, la persona confirma primero que ambas direcciones son suyas.
4. Al hacer clic, `POST /api/v1/me/oidc-connect/finish {code}` fija esa cuenta.

Una conexión iniciada por otra sesión, cuenta o navegador se rechaza (`connect_mismatch`), de modo que un enlace que envíe otra persona
no puede asociar su cuenta a la tuya. La dirección de la cuenta del proveedor no tiene por qué ser la del nombre de inicio de sesión. La cuenta recibe
un correo al respecto, y el registro de auditoría, una entrada (`connected`). El registro de accesos (`access_log_file`) omite los
valores de un solo uso de estas direcciones (`connect`, y `code` y `state` del proveedor).

## Quién puede iniciar sesión y cómo {#who-may-sign-in-how}

En un servidor independiente (SQLite), todos los usuarios pueden usar tanto una contraseña como el inicio de sesión único. En un servidor con
`[storage] backend = "postgres"`, cada miembro inicia sesión con **contraseña**, con **inicio de sesión único** (cualquier proveedor de
`[oidc]`) o con **ambos** (el valor predeterminado). El ajuste nunca nombra un proveedor:

* Los **operadores de la plataforma** (miembros de `_system`) solo inician sesión con inicio de sesión único, y solo mediante los proveedores con
  `operators = true` (definido en cada proveedor de la lista; consulta [más abajo](#configure-the-server)); otro proveedor recibe
  `operator_provider`. Un inicio de sesión con contraseña se rechaza aunque la cuenta tenga contraseña, y
  `rportd org add-admin _system <email>` crea operadores sin contraseña.
* **Una organización puede exigir el inicio de sesión único.** Sus administradores lo activan con el interruptor **Exigir inicio de sesión con …**
  de la página **Organización** (API: `PUT /api/v1/organization/sign-in`; operadores:
  `PUT /api/v1/operator/organizations/{id}/sign-in`). Los inicios de sesión con contraseña reciben entonces 403 `oidc_required`, las sesiones con contraseña
  terminan en su siguiente petición (en otros nodos, en 15 segundos) y los miembros nuevos se crean sin contraseña.
  Los miembros siguen iniciando sesión con el proveedor que usen. Un administrador solo puede activarlo con la sesión iniciada mediante
  inicio de sesión único (cualquier proveedor), así que no puede dejarse fuera a sí mismo.
* **Por miembro.** Un administrador define el método de un miembro en la página **Usuarios** (API: `sign_in` en
  `POST /api/v1/users` y `PUT /api/v1/users/{user}`). Los miembros cambian el suyo en su perfil
  (`PUT /api/v1/me/sign-in`); «solo SSO» requiere antes un inicio de sesión único. Los valores guardados siguen siendo `both`,
  `password`, `oidc` y `service`.
* Los **tokens de API** no son contraseñas: siguen funcionando.
* **`procy login`** (la CLI) se aprueba en la interfaz web e inicia sesión igual que lo hizo la sesión que aprueba, proveedor incluido.
* Las **cuentas de servicio** son para la automatización (CI, scripts) en organizaciones que exigen inicio de sesión único: nunca inician
  sesión, así que no necesitan cuenta de proveedor ni un nombre de inicio de sesión de correo. Consulta
  [cuentas de servicio](/docs/api-and-cli/api-authentication/#service-accounts).

La política solo se aplica mientras `[oidc]` está activado, así que una caída del proveedor o un error de configuración se pueden arreglar
desactivando `[oidc]`. Las cuentas creadas sin contraseña siguen sin poder iniciar sesión con una: una contraseña vacía nunca
coincide.

## Crear el cliente OAuth de Google {#create-the-google-oauth-client}

1. En la [consola de Google Cloud](https://console.cloud.google.com/), elige un proyecto, abre **APIs & Services → OAuth
   consent screen** y configúrala: tipo de usuario **External** (o **Internal** para permitir solo tu Workspace), el nombre
   de la aplicación, un correo de soporte y solo los ámbitos `openid`, `email` y `profile`.
2. Abre **APIs & Services → Credentials → Create credentials → OAuth client ID**, tipo de aplicación **Web
   application**.
3. En **Authorized redirect URIs**, añade exactamente la dirección de retorno del servidor: `https://<api domain>/api/v1/oidc/callback`.
   Google no admite comodines: cada dominio por el que se accede a la API necesita su propia entrada.
4. Guarda y copia el ID de cliente y el secreto. Guarda el secreto en un archivo que solo pueda leer el usuario con el que se ejecuta `rportd`, por
   ejemplo `/etc/rport/oidc-client-secret` con modo `0640`, propietario `root` y grupo `rport`.

## Crear la aplicación de Microsoft {#create-the-microsoft-app}

El inicio de sesión con Microsoft acepta cuentas profesionales y educativas de cualquier inquilino de Microsoft Entra ID (organizaciones de Microsoft 365), o
de un solo inquilino. Necesitas una cuenta que pueda registrar aplicaciones en un inquilino propio; sirve cualquier inquilino, incluido
uno gratuito.

1. Abre el [centro de administración de Microsoft Entra](https://entra.microsoft.com/) y luego **Entra ID → App registrations → New
   registration**.
2. Ponle un nombre (los usuarios lo ven al dar su consentimiento). En **Supported account types**, elige **Accounts in any
   organizational directory (Any Microsoft Entra ID tenant - Multitenant)**. Para un servidor de una sola empresa, elige
   **Accounts in this organizational directory only (Single tenant)** y define `tenant` (ver más abajo).
3. En **Redirect URI**, elige la plataforma **Web** e introduce exactamente la dirección de retorno del servidor:
   `https://<api domain>/api/v1/oidc/callback`. Registra la aplicación.
4. En **Overview**, copia el **Application (client) ID** y, para un solo inquilino, el **Directory (tenant) ID**.
5. Añade las notificaciones (claims) opcionales del token **ID** (tabla más abajo). Acepta activar el permiso `email` de Microsoft Graph
   cuando se te pida.
6. **API permissions** solo necesita los permisos delegados de Microsoft Graph `openid`, `email` y `profile` (el
   `User.Read` predeterminado puede quedarse).
7. Abre **Certificates & secrets → Client secrets → New client secret** y copia su **Value** (no el ID del secreto)
   en un archivo que solo pueda leer el usuario con el que se ejecuta `rportd`, por ejemplo `/etc/rport/oidc-microsoft-secret` con modo
   `0640`, propietario `root` y grupo `rport`. Los secretos caducan (como mucho, a los 24 meses): anota la fecha y sustituye el archivo
   antes.

**Notificaciones opcionales.** A diciembre de 2026:

| Notificación | Para qué sirve aquí | Cómo añadirla | Sin ella |
| --- | --- | --- | --- |
| `email` | la dirección que se asocia | **Token configuration → Add optional claim**, tipo **ID** | la persona escribe su dirección y la confirma con un código |
| `acct` | distingue miembros (0) de invitados (1) | igual | cada primer inicio de sesión necesita un código |
| `xms_edov` | el dominio está verificado | en **Manifest** (ver más abajo) | cada primer inicio de sesión necesita un código, salvo que `tenant` y `allowed_domains` avalen la dirección |
| `idp` | nombra el emisor de origen de un invitado | nada: Microsoft la envía cuando difiere del emisor | — |

El portal ya no muestra `xms_edov`: abre **Manifest** y añade `{"name": "xms_edov", "essential": false}` a
`optionalClaims.idToken`. Puede que el portal avise de que no es una notificación opcional válida; aun así, se envía.

El servidor no usa `upn`, `preferred_username`, `verified_primary_email` ni `verified_secondary_email`. Nunca
actives **`acceptMappedClaims`** en el manifiesto, ni asignes a la aplicación una directiva de asignación de notificaciones: ambas permiten que un
administrador del inquilino reescriba notificaciones como `email` en los tokens en los que confía este servidor.

**Aprobación por cada organización.** Muchos inquilinos no permiten que sus usuarios den su consentimiento a aplicaciones de un editor no verificado, así que
su primer inicio de sesión termina con `admin_consent_required`. La página muestra entonces al administrador del inquilino un enlace,
`https://<api domain>/api/v1/oidc/admin-consent?provider=microsoft`, que lo lleva a Microsoft para aprobar la aplicación
para toda su organización y lo devuelve a la página de inicio de sesión (con `&signup=1`, a la página de registro, donde la
persona termina más tarde su registro con el nombre de organización que introdujo). Verificarte como editor (**Branding &
properties → Publisher verification**, que requiere un ID del Microsoft AI Cloud Partner Program) hace que la aprobación sea menos frecuente, pero
es opcional.

Una nube nacional usa su propia autoridad como `issuer`, por ejemplo `https://login.microsoftonline.us/organizations/v2.0`.

## Configurar el servidor {#configure-the-server}

Añade una tabla `[[oidc.providers]]` por proveedor. El orden es el de los botones.

```toml
[oidc]
  enabled = true
  ## La URI de redirección registrada en todos los proveedores.
  redirect_url = "https://procy.example.com/api/v1/oidc/callback"
  ## La interfaz web a la que vuelve un inicio de sesión (su página /auth/oidc). Por defecto: el esquema y el host de redirect_url.
  #ui_url = "https://procy.example.com"

[[oidc.providers]]
  ## Un ID corto: letras minúsculas, dígitos y "-". Se guarda con cada fijación y cada sesión: no lo cambies.
  id = "google"
  ## google, microsoft o generic
  type = "google"
  client_id = "1234-abc.apps.googleusercontent.com"
  ## El secreto del cliente solo se lee de este archivo, nunca de la propia configuración.
  client_secret_file = "/etc/rport/oidc-client-secret"
  ## Solo estos dominios de Google Workspace (notificación hd).
  #allowed_domains = ["example.com"]
  ## Los operadores de la plataforma pueden iniciar sesión con este proveedor: obligatorio, y true en al menos un proveedor.
  operators = true

[[oidc.providers]]
  id = "microsoft"
  type = "microsoft"
  client_id = "00000000-0000-0000-0000-000000000000"
  client_secret_file = "/etc/rport/oidc-microsoft-secret"
  ## Por defecto: cuentas profesionales y educativas de cualquier inquilino.
  #issuer = "https://login.microsoftonline.com/organizations/v2.0"
  ## Una sola empresa: su Directory (tenant) ID.
  #tenant = "11111111-2222-3333-4444-555555555555"
  ## Solo estos dominios de correo. Con tenant, la dirección de un miembro en uno de ellos cuenta como avalada.
  #allowed_domains = ["example.com"]
  #button_label = "Sign in with Microsoft"
  operators = true

#[[oidc.providers]]
#  id = "okta"
#  type = "generic"
#  issuer = "https://example.okta.com"
#  client_id = "…"
#  client_secret_file = "/etc/rport/oidc-okta-secret"
#  button_label = "Sign in with Okta"
#  operators = false
```

* **`tenant`** (solo Microsoft) admite un único inquilino: cualquier otro recibe `wrong_tenant`, comprobado tanto con la notificación `tid`
  como con el emisor. Las direcciones de sus miembros en un dominio de `allowed_domains` cuentan entonces como avaladas sin
  `xms_edov`, porque las avala el propio directorio de esa empresa. Las demás direcciones, los invitados (cuentas invitadas desde
  fuera) y todo el mundo cuando falta la notificación `acct` necesitan `xms_edov` o un código.
* **`operators`** debe definirse en cada entrada `[[oidc.providers]]` y ser true en al menos una, o el servidor
  no arranca. El registro de arranque enumera los proveedores que pueden usar los operadores. La forma antigua de un solo proveedor permite
  a los operadores, como antes.
* **El proveedor heredado** es el que usaban las versiones anteriores, que tenían un solo proveedor: sus sesiones, los inicios de sesión
  pendientes y las aprobaciones de `procy login` no registran ningún proveedor y cuentan como suyos, y sus sesiones y códigos de inicio de sesión
  mantienen los formatos que aceptan esas versiones. Es fijo, nunca el primero de la lista por posición: el proveedor de la
  forma de un solo proveedor; si no, el que tenga `legacy = true` (como máximo uno); y si no, el proveedor de tipo `google`. Marca tu
  proveedor anterior con `legacy = true` cuando no sea Google. Sin proveedor heredado, las sesiones que no nombran ninguno terminan, todas las
  sesiones tienen el formato nuevo y los nombres de inicio de sesión que solo fijaron versiones anteriores necesitan un código por correo; el servidor registra un
  aviso al arrancar. Reordenar la lista no cambia nada.
* Puede haber un solo proveedor `microsoft`; un proveedor genérico no puede usar el emisor de Google.

La forma antigua de un solo proveedor sigue funcionando y equivale a un proveedor (ID `google` cuando `issuer` es el de Google o
no está definido; si no, ID `oidc` de tipo generic):

```toml
[oidc]
  enabled = true
  #issuer = "https://accounts.google.com"
  client_id = "1234-abc.apps.googleusercontent.com"
  client_secret_file = "/etc/rport/oidc-client-secret"
  redirect_url = "https://procy.example.com/api/v1/oidc/callback"
  #allowed_domains = ["example.com"]
  #button_label = "Sign in with Google"
```

Para añadirle Microsoft, mueve `issuer`, `client_id`, `client_secret_file`, `allowed_domains` y `button_label` a
un `[[oidc.providers]]` con `id = "google"` (o `id = "oidc"`, `type = "generic"` y `legacy = true` para otro
emisor), para que las fijaciones y sesiones existentes conserven su proveedor. Mezclar ambas formas es un error.

El servidor lee los archivos de secretos al arrancar y se niega a arrancar si falta alguno o está vacío. El documento de descubrimiento
y las claves de un proveedor se obtienen en su primer inicio de sesión, así que el servidor arranca aunque no se pueda llegar a un proveedor.
`redirect_url` y los emisores deben ser `https` (`http` sin cifrar solo para `localhost` y direcciones de loopback).

En un [clúster](/docs/self-hosting/postgres/#run-several-nodes), da a todos los procesos de la API los mismos ajustes de `[oidc]`. Un
inicio de sesión puede empezar en un nodo y volver a otro: los inicios de sesión pendientes y los códigos se guardan en la base de datos. Retirar
un proveedor de `[oidc]` detiene sus sesiones a partir de su siguiente petición: se rechazan mientras el proveedor no esté
configurado. Si lo vuelves a configurar con el mismo ID antes de que caduquen, vuelven a funcionar. Para terminarlas definitivamente, elimina
las sesiones de las personas afectadas (`DELETE /api/v1/users/{user_id}/sessions`).

### Actualizar y revertir un clúster {#upgrading-and-rolling-back-a-cluster}

Para añadir un proveedor, actualiza primero todos los nodos a una versión que conozca `[[oidc.providers]]`, después la interfaz web, y solo
entonces cambia la configuración: un nodo anterior no puede leer la nueva forma. Mientras funcionan nodos de ambas versiones, los
anteriores rechazan lo que solo deberían aceptar los más nuevos:

* una sesión de cualquier proveedor que no sea el heredado se firma con HS384, y los nodos anteriores solo aceptan HS256: responden
  401, y la interfaz web vuelve a iniciar sesión en el nodo al que llegue;
* su código de inicio de sesión se busca en un formato que los nodos anteriores no encuentran, así que no pueden convertirlo en una sesión de su único
  proveedor;
* un inicio de sesión pendiente de otro proveedor que vuelve a un nodo anterior no supera sus comprobaciones (el proveedor equivocado
  canjea el código).

* por https, la cookie de inicio de sesión es ahora `__Host-procy_oidc` (definida solo por este host, ruta `/`), donde las versiones anteriores
  usaban `procy_oidc`. Un inicio de sesión iniciado en un nodo anterior termina igualmente en uno más nuevo, que acepta la cookie antigua
  solo para eso: un inicio de sesión pendiente o un código de inicio de sesión que escribió un nodo anterior (no nombra ningún proveedor), nunca uno que escribió
  un nodo más nuevo, una confirmación ni una conexión. Uno iniciado en un nodo más nuevo y terminado en uno anterior falla
  con «started in another browser», y la persona vuelve a iniciar sesión. La cookie antigua se puede eliminar en la versión
  siguiente a esta, una vez que todos los nodos ejecuten esta.

Las sesiones del proveedor heredado, las sesiones con contraseña y los tokens de API funcionan en todos los nodos. **Notas de actualización:**

* Las fijaciones de un proveedor que retires ya no bloquean a otros proveedores; esas cuentas se vinculan por correo solo tras un código
  enviado por correo, salvo las fijaciones que escribieron versiones anteriores, que el proveedor heredado sigue vinculando por correo como antes (consulta
  [Cómo se asocian las cuentas](#how-accounts-are-matched)). Sin `[smtp]`, quita las fijaciones antiguas como se describe allí.
* Con la forma de lista, mantén un proveedor heredado (`legacy = true` en tu proveedor anterior, salvo que sea Google). El
  servidor registra un aviso al arrancar cuando no hay ninguno.
* Un inicio de sesión, una confirmación y una conexión tienen cada uno su propia cookie (`procy_oidc`, `procy_oidc_confirm`,
  `procy_oidc_connect`, con `__Host-` por https), por navegador, de modo que una segunda pestaña no estropea la primera.

Para revertir:

1. Vuelve a poner la configuración de un solo proveedor (o una lista solo con el proveedor heredado) en todos los nodos y reinícialos:
   las sesiones de los demás proveedores terminan en su siguiente petición.
2. Instala la versión anterior. Rechaza cualquier sesión de otro proveedor que quede (HS384); esas personas vuelven a iniciar sesión
   con el proveedor heredado o con su contraseña.
3. Las fijaciones, los códigos y las conexiones se quedan en la base de datos para la siguiente actualización; la versión anterior los ignora.

## Cómo funciona un inicio de sesión {#how-a-sign-in-works}

1. El botón envía el navegador a `GET /api/v1/oidc/login?provider=<id>` (sin `provider`, como lo envían las interfaces web
   anteriores: el primer proveedor de la lista). El servidor guarda un inicio de sesión pendiente (proveedor, state aleatorio, nonce y
   verificador PKCE; válido 10 minutos, de un solo uso), lo vincula a este navegador con una cookie (por https,
   `__Host-procy_oidc`, que ningún otro host, ni siquiera un subdominio hermano, puede definir ni suplantar; una petición con dos cookies así
   se rechaza) y redirige al proveedor. El navegador guarda un único valor de este tipo para todos sus inicios de sesión (una
   confirmación y una conexión tienen su propia cookie), así que un inicio de sesión en una segunda pestaña no estropea el primero.
2. El proveedor devuelve el navegador a `GET /api/v1/oidc/callback`. El servidor comprueba la cookie, canjea el código
   con el verificador PKCE del proveedor con el que empezó el inicio de sesión (nunca uno que indique la petición) y verifica el ID
   token: firma, emisor (en Microsoft, el emisor del propio inquilino del token), audiencia (el ID de cliente), caducidad
   y nonce. El correo debe estar verificado como se describe más arriba, y se aplica `allowed_domains`.
3. Cuando el proveedor no avala la dirección, el servidor envía un código por correo y la página lo pide (ver más arriba).
   En caso contrario, y tras el código correcto, el servidor comprueba la política de inicio de sesión, fija la cuenta y redirige a la
   página `/auth/oidc` de la interfaz con un código de inicio de sesión de un solo uso en el fragmento de la URL (válido 5 minutos), o con un
   error. La página canjea el código por una sesión en `POST /api/v1/oidc/token`. Solo puede hacerlo el navegador
   que inició el inicio de sesión (la cookie va con él), así que nadie puede iniciar la sesión de otra persona en su propia
   cuenta con un enlace.

**No sirvas otras páginas web en este nombre de host.** Las cookies no distinguen puertos: una página servida en el propio nombre de host
del servidor en otro puerto, como la página web de un dispositivo a través de un túnel, recibe las cookies de vinculación y puede definir las suyas.
Con una de ellas podría iniciar la sesión de un visitante en la cuenta del propietario de la página (login CSRF); no puede apropiarse de un inicio de sesión ni de una
conexión, que también necesitan los valores de un solo uso que solo ven las páginas del propio servidor. Da a los túneles otro nombre de host
(`[server] tunnel_host`).

Los inicios de sesión únicos fallidos no cuentan para los bloqueos por adivinación de contraseñas; solo los códigos de inicio de sesión inventados en
`POST /api/v1/oidc/token` cuentan contra la dirección IP. Cada inicio de sesión, fallido o correcto, se escribe en el registro de
auditoría (aplicación `auth.oidc`, con el ID del proveedor); los fallos que no pertenecen a ninguna organización van al registro de auditoría de los
operadores de la plataforma.

## Gestionar los operadores {#managing-operators}

```shell
# añade un operador de la plataforma: sin contraseña; inicia sesión con un proveedor de operadores como ops@example.com
rportd org add-admin _system ops@example.com -c /etc/rport/rportd.conf
# quita uno (las sesiones y los tokens de API terminan; el último se queda salvo con --force)
rportd org remove-admin _system ops@example.com -c /etc/rport/rportd.conf
```

Los operadores también pueden añadir y quitar operadores en la página **Operadores** del sitio web, con una cuenta de Google o de Microsoft
indistintamente. Se haga como se haga, los demás operadores (y el que se quita) reciben un correo al respecto, que indica quién lo hizo y
cómo deshacerlo; un cambio desde la línea de comandos se notifica por correo a todos los operadores. Renombrar el nombre de inicio de sesión de un operador también se notifica
por correo, a ambas direcciones: el cambio de nombre desvincula su cuenta de Google o Microsoft, y quien tenga la nueva dirección vincula
la suya en el primer inicio de sesión. Consulta [se avisa a los operadores de los nuevos
operadores](/docs/self-hosting/multi-tenancy/#the-operators-are-told-of-new-operators).

Consulta [organizaciones](/docs/self-hosting/multi-tenancy/) para todo lo demás que hacen los operadores.
