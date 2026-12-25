---
title: "Correo y mensajes de 2FA"
weight: 90
slug: 2fa-messaging
source_hash: 109dcda1e2965d7ce45d68d211f636b5dd278461961593a062820700ac308973
---
{{< toc >}}

Configura cómo envía mensajes un servidor autoalojado: correo electrónico por SMTP, notificaciones push por Pushover, o
tu propio script o servicio web. En [procy.sh](https://procy.sh) esto ya está hecho.

El servidor envía mensajes para:

* la [autenticación de dos factores](/docs/self-hosting/user-authentication/#two-factor-auth): el código de verificación
  que se envía al iniciar sesión, por el método elegido con `two_fa_token_delivery` en `[api]`;
* en [Postgres](/docs/self-hosting/postgres/): los enlaces de registro y de confirmación del correo, los [avisos de
  eliminación](/docs/self-hosting/multi-tenancy/#leaving) y los [avisos de
  facturación](/docs/self-hosting/payment-provider/), siempre por correo electrónico.

## SMTP {#smtp}

```text
[smtp]
  server = 'smtp.example.com:587'
  sender_email = 'procy@example.com'
  reply_to = 'support@example.com'
  auth_username = 'john.doe'
  auth_password = 'secret'
  secure = false
```

`server`
: El servidor SMTP y el puerto, separados por dos puntos. Obligatorio.

`sender_email`
: La dirección de remitente de los correos del servidor. Obligatorio.

`reply_to`
: Adónde van las respuestas a los correos, por ejemplo de un administrador que no esperaba [un cambio de un
operador](/docs/self-hosting/multi-tenancy/). Predeterminado: `sender_email`, así que defínelo cuando nadie lea ese
buzón. Los códigos de 2FA no lo llevan.

`auth_username`, `auth_password`
: Credenciales, si el servidor las necesita.

`secure`
: `true` para TLS implícito (normalmente el puerto 465). Con `false`, se usa STARTTLS siempre que el servidor lo ofrezca (normalmente el puerto 587).

`rportd` se conecta al servidor SMTP al arrancar para comprobar la configuración, así que debe ser accesible en ese momento.

Un correo que el servidor SMTP con seguridad no aceptó (no se puede llegar a él, o responde con un error temporal 4xx)
se vuelve a enviar al cabo de unos 10 y 30 segundos y, tras una respuesta 4xx, una vez más unos 5 minutos después. Hasta
entonces no aparece en el registro de notificaciones. Un correo que alguien está esperando, como un enlace de registro,
recibe en su lugar un único segundo intento rápido. Los códigos de 2FA se envían una sola vez. Si la conexión se corta
mientras se entrega un mensaje, no se vuelve a enviar, porque podría llegar dos veces.

Para enviar los códigos de 2FA por correo, define `two_fa_token_delivery = 'smtp'` en `[api]`.

## Pushover {#pushover}

[Pushover](https://pushover.net) entrega notificaciones push a teléfonos y ordenadores de escritorio.

1. [Regístrate](https://pushover.net/signup) para obtener una cuenta y [crea una aplicación](https://pushover.net/apps/build) para obtener un token de API.
2. Añade ambos a `rportd.conf`:

    ```text
    [pushover]
      api_token = "afapzrcv5801jeaw71b4odjyn1m2e5"
      user_key = "pgcjszdyures33k4m4e12e9ggc1syo"
    ```

3. Define `two_fa_token_delivery = 'pushover'` en `[api]`.
4. Recibe los mensajes con una de las [aplicaciones de Pushover](https://pushover.net/clients).

## Script {#script}

Envía los códigos de 2FA con tu propio script, por ejemplo a través de Telegram u otra aplicación de mensajería. En
`[api]`, define en `two_fa_token_delivery` la ruta completa de un ejecutable:

```text
two_fa_token_delivery = '/usr/local/bin/2fa-sender'
```

El código y el destinatario se pasan en variables de entorno. Para verlos, crea `/usr/local/bin/2fa-sender`, hazlo ejecutable con `chmod +x` e inicia sesión:

```bash
#!/bin/bash
date > /tmp/2fa-sender.txt
printenv >> /tmp/2fa-sender.txt
```

```text
RPORT_2FA_SENDTO=email@example.com
RPORT_2FA_TOKEN_TTL=600
RPORT_2FA_TOKEN=7SM7j2
RPORT_2FA_USER_AGENT='Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:99.0) Gecko/20100101 Firefox/99.0'
RPORT_2FA_REMOTE_ADDRESS=::1
```

`RPORT_2FA_SENDTO` es la dirección de 2FA del usuario (el campo `two_fa_send_to` del almacén de usuarios). Si tu script
necesita un formato concreto, haz que la API lo compruebe cuando los usuarios lo cambien:
`two_fa_send_to_type = 'email'` solo acepta direcciones de correo, y `two_fa_send_to_type = 'regex'` con
`two_fa_send_to_regex` acepta lo que coincida con la expresión.

Si el script termina con un código distinto de `0`, la solicitud de inicio de sesión recibe HTTP 500 con la salida STDERR del script.

{{< hint type=tip >}}
Cuando el script pase el código a un servicio web con curl, usa `curl -f`: así curl termina con un código distinto de
cero ante cualquier error HTTP, y el servidor informa del fallo.
{{< /hint >}}

### Ejemplo con Telegram {#telegram-example}

Primero [crea un bot](https://core.telegram.org/bots#6-botfather) y copia su token. Los usuarios introducen su id de chat de Telegram como dirección de 2FA.

```bash
#!/bin/sh
BOT_TOKEN="<YOUR_BOT_TOKEN>"
URL="https://api.telegram.org/bot${BOT_TOKEN}/sendMessage"
curl -fs -X POST $URL \
  -d chat_id=$RPORT_2FA_SENDTO \
  -d text="Your Procy 2FA token: $RPORT_2FA_TOKEN (valid for $RPORT_2FA_TOKEN_TTL seconds)"
```

## URL {#url}

Envía los códigos de 2FA a tu propio servicio web. En `[api]`, define en `two_fa_token_delivery` su URL; también debe estar definido `base_url`:

```text
two_fa_token_delivery = 'https://2fa-sender.example.com/send'
```

El servidor hace un `POST` codificado como formulario con los campos `email` (la dirección de 2FA del usuario, que debe
ser una dirección de correo), `token`, `ttl` (segundos), `user_agent`, `remote_address` y `url` (el `base_url` del
servidor). Cualquier respuesta distinta de 2xx hace fallar el inicio de sesión.
