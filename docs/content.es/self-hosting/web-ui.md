---
title: "Interfaz web"
weight: 20
slug: web-ui
source_hash: 8f5d0504f0acbb5357c22700ef98deac7c7d121f53070c34de411f70c0c47650
---
{{< toc >}}

Instala la interfaz web de Procy en tu propio servidor. Esta página es solo para el autoalojamiento: en [procy.sh](https://procy.sh) la interfaz ya está disponible.

La interfaz es un paquete de HTML estático, JavaScript y recursos, que se publica por separado del servidor. `rportd` la sirve desde su `doc_root` en la dirección de la API, así que la interfaz y la API comparten una URL y no necesitan ningún otro servidor web. Como el servidor, es de código abierto bajo la AGPL-3.0: el código está en el [repositorio procy-ui](https://github.com/pohcee/procy-ui).

## Instalarla {#install-it}

1. En la sección `[api]` de `rportd.conf`, escucha en una dirección a la que llegue tu navegador y define el doc root:

   ```text
   [api]
     address = "0.0.0.0:3000"
     doc_root = "/var/lib/rport/docroot"
   ```

2. Descarga el `procy-ui-<version>.zip` más reciente de las [versiones de la interfaz](https://github.com/pohcee/procy-ui/releases/latest) y descomprímelo en el doc root:

   ```shell
   sudo mkdir -p /var/lib/rport/docroot
   cd /var/lib/rport/docroot
   UI_TAG=$(curl -fsSL https://api.github.com/repos/pohcee/procy-ui/releases/latest \
     | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')
   sudo curl -fsSL -o procy-ui.zip \
     "https://github.com/pohcee/procy-ui/releases/download/${UI_TAG}/procy-ui-${UI_TAG#v}.zip"
   sudo unzip -qq procy-ui.zip && sudo rm -f procy-ui.zip
   cd ~
   sudo chown -R rport:rport /var/lib/rport/docroot
   ```

3. Reinicia `rportd`, abre la URL de la API en un navegador e inicia sesión con un [usuario de la API](/docs/api-and-cli/api-authentication/).

{{< hint type=caution >}}
El servidor suele estar expuesto a internet. Nunca sirvas la API y la interfaz por HTTP sin cifrar: [activa HTTPS](/docs/self-hosting/securing-rportd-with-https/) primero.
{{< /hint >}}

## Actualizarla {#update-it}

Descomprime una versión más reciente sobre el doc root de la misma forma; no hace falta reiniciar. Elimina antes los archivos antiguos si quieres una copia limpia. Mantén la interfaz y el servidor en versiones correspondientes: una interfaz nueva puede llamar a rutas de la API que un servidor más antiguo no tiene.

## Qué se muestra {#what-shows-up}

La interfaz pregunta al servidor qué admite (`GET /api/v1/status`) y solo muestra esas páginas. Un servidor independiente sobre SQLite muestra dispositivos, túneles, comandos, scripts, programaciones, la biblioteca, el almacén seguro, los usuarios y el registro de auditoría. Un servidor sobre [Postgres](/docs/self-hosting/postgres/) también puede mostrar organizaciones, miembros e invitaciones, uso, facturación y la consola del operador, según lo que actives. Con [Iniciar sesión con Google o Microsoft](/docs/self-hosting/oidc/), la página de inicio de sesión muestra un botón por proveedor junto al formulario de contraseña.

## Analítica (desactivada de forma predeterminada) {#analytics-off-by-default}

La interfaz no envía nada a terceros salvo que lo actives. Para medir las visitas a las páginas públicas con tu propio contenedor de [Google Tag Manager](https://tagmanager.google.com/), define su ID en la sección `[api]`:

```text
[api]
  gtm_container_id = "GTM-XXXXXXX"
```

Con él definido, y solo entonces:

* Tag Manager se carga solo en las páginas públicas, mientras nadie ha iniciado sesión: la página de inicio, la página de inicio de sesión (y su página de retorno de Google) y las páginas de registro. Las páginas con la sesión iniciada nunca lo cargan. Pasar de una página que lo cargó a una página con la sesión iniciada (al iniciar sesión, por ejemplo) supone una carga de página completa, así que no se envía nada desde la aplicación.
* Las vistas de página llevan solo la ruta de la página, nunca su cadena de consulta ni su fragmento, por donde viajan los códigos de inicio de sesión y los tokens de los enlaces de correo. Una página abierta con una cadena de consulta o un fragmento, como un enlace de correo, no carga Tag Manager. La única excepción es la página en la que termina un registro: cuando ya ha quitado el token o la dirección de correo de la barra de direcciones y el registro se ha completado, carga Tag Manager para enviar `procy_sign_up`, solo si el visitante había aceptado antes.
* Los valores predeterminados del [Modo de consentimiento v2](https://developers.google.com/tag-platform/security/guides/consent) deniegan todo el almacenamiento (`ad_storage`, `ad_user_data`, `ad_personalization`, `analytics_storage`) antes de que se cargue el contenedor. Un banner pide permiso para las cookies de analítica: *Aceptar* concede solo `analytics_storage`, y el consentimiento publicitario sigue denegado. El navegador conserva la elección durante 12 meses, y *Configuración de cookies*, en el pie de la página, la cambia.
* `rportd` no envía ninguna Content-Security-Policy, así que no hay nada que cambiar. Si tu proxy inverso añade una, permite `https://www.googletagmanager.com` (script, img, connect) y `https://*.google-analytics.com` y `https://*.analytics.google.com` (connect, img) en las páginas de la interfaz.

Las etiquetas en sí, como una etiqueta de Google Analytics 4 que requiere `analytics_storage`, se configuran en el contenedor de Tag Manager. En cada vista de una página pública, incluida la primera, la interfaz envía a `dataLayer` un evento `procy_page_view` con `page_path`, `page_location` y `page_title`.

Otros dos eventos están pensados como eventos clave. Solo se envían después de *Aceptar*, con los mismos tres campos de página:

* `procy_sign_up`: un registro se ha completado, también si espera aprobación. `method` es `google`, `microsoft`, `generic` (otro proveedor) o `email`. Nunca dice quién se ha registrado.
* `procy_generate_lead`: un clic en la dirección de contacto que aparece bajo los planes de la página de inicio. `lead_type` es `sales`.
