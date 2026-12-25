---
title: "Primeros pasos en procy.sh"
weight: 10
slug: getting-started
source_hash: d55d6808fbcfa38dc04c19e1ee9648648cbf59bcbb035b64f40d0108bb19d713
---
{{< toc >}}

Esta página te lleva desde cero hasta tu primer dispositivo conectado en Procy alojado, en [procy.sh](https://procy.sh): registrarte,
esperar a que se revise tu organización, añadir un dispositivo e invitar a tu equipo. Si tienes tu propio servidor, empieza mejor por
el [inicio rápido del autoalojamiento](/docs/self-hosting/quick-start/).

{{< hint type=note title="Versión preliminar" >}}
Procy alojado está en versión preliminar. Las funciones y los planes pueden cambiar.
{{< /hint >}}

## 1. Regístrate {#1-sign-up}

1. Abre [procy.sh](https://procy.sh) y elige **Prueba gratuita**.
2. Escribe el **Nombre de la organización**. Normalmente es tu empresa o tu equipo.
3. Elige **Continuar con Google** o **Continuar con Microsoft**. El proveedor confirma tu dirección de correo, así que
   normalmente no se envía ninguna confirmación. Google funciona con direcciones de Gmail y Google Workspace; Microsoft, con cuentas
   profesionales o educativas.

Te conviertes en el primer administrador de la organización. Cada organización empieza con una prueba gratuita y no hace falta
método de pago para empezar. Consulta [Facturación y uso](/docs/hosted/billing-and-usage/) para saber qué ocurre cuando termina
la prueba.

{{< hint type=note >}}
Las organizaciones nuevas [exigen inicio de sesión único (SSO)](/docs/hosted/organizations/#require-single-sign-on): los miembros inician sesión
con Google o Microsoft, y ninguno tiene contraseña de Procy.

Con Microsoft:

- No se pueden usar cuentas personales de Microsoft (como direcciones de outlook.com o hotmail.com).
- Es posible que el administrador de Microsoft de tu organización tenga que aprobar Procy primero. En ese caso, la página muestra un enlace
  para enviárselo.
- Si Microsoft no avala tu dirección, Procy te envía por correo un código para confirmarla.
{{< /hint >}}

## 2. Espera la revisión {#2-wait-for-the-review}

Una persona revisa cada organización nueva antes de abrirla. Así se mantiene el servicio libre de abusos. Te avisamos por correo cuando tu
organización esté lista. Hasta entonces no puedes iniciar sesión en ella.

Cuando llegue el correo, ve a [procy.sh](https://procy.sh), elige **Iniciar sesión** e inicia sesión de la misma forma en que te registraste.

## 3. Añade tu primer dispositivo {#3-add-your-first-device}

Antes de empezar, comprueba que el dispositivo puede llegar a Procy. Todo el tráfico es saliente, pero los firewalls y proxies estrictos
pueden necesitar las reglas de [Requisitos de red](/docs/hosted/network-requirements/).

1. En la interfaz web, abre **Dispositivos** y elige **Añadir dispositivo**.
2. Conserva el ID y la contraseña generados, o escribe un ID que te resulte significativo, y confirma.
3. Se abre el diálogo **Instalar cliente**. Deja la URL de conexión en `https://connect.procy.sh` y elige las opciones
   del instalador que quieras. Consulta [Opciones del instalador](/docs/devices/install-and-run-a-client/#installer-options).
4. Copia el comando de Linux o de Windows y ejecútalo en el dispositivo: en Linux como root y en Windows en PowerShell como
   administrador.

Al cabo de unos segundos, el dispositivo aparece en la página **Dispositivos**. Selecciónalo para ver sus detalles, ejecutar un comando o
abrir un túnel.

El comando de instalación contiene un código de un solo uso que caduca al cabo de una hora. Si caduca, abre **Ajustes → Credenciales de dispositivo**,
busca el ID del dispositivo y elige **Instalar cliente** en su menú de acciones para obtener un comando nuevo. Para macOS y otros sistemas que el instalador
no cubre, consulta [Instalar y ejecutar un cliente de Procy](/docs/devices/install-and-run-a-client/).

## 4. Invita a tu equipo {#4-invite-your-team}

1. Abre **Ajustes → Usuarios** y elige **Invitar a un miembro**.
2. Escribe la dirección de correo de la persona y elige sus [grupos de usuarios](/docs/hosted/permissions-model/). Los miembros de
   **Administradores** pueden hacerlo todo. A las demás personas, dales un grupo que conceda solo lo que necesitan.
3. Diles que inicien sesión en [procy.sh](https://procy.sh).

Quien ya tenga una cuenta de Procy recibe una invitación que puede aceptar después de iniciar sesión. Una dirección nueva obtiene una cuenta
al instante. Consulta [Organizaciones y miembros](/docs/hosted/organizations/) para conocer los detalles.

## Próximos pasos {#next-steps}

- Agrupa tus dispositivos y controla quién puede acceder a ellos: [Quién puede acceder a un dispositivo](/docs/devices/who-can-reach-a-device/),
  [grupos de dispositivos](/docs/devices/client-groups/) y el [modelo de permisos](/docs/hosted/permissions-model/).
- Accede a SSH, al escritorio remoto o a una página web de un dispositivo: [Gestionar túneles](/docs/remote-access/managing-tunnels/).
- Ejecuta un comando en muchos dispositivos a la vez: [Ejecución de comandos](/docs/automation/command-execution/).
- Automatiza Procy desde scripts: [Autenticación de la API](/docs/api-and-cli/api-authentication/).
