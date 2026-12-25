---
title: "Procy: acceso remoto y gestión de servidores y dispositivos"
draft: false
source_hash: 40a664ca5bad42d86650a2490fe423f79187cfe8dfc335f6a84bc463ed239e2b
---

![Procy: el astuto mapache que cuela un túnel seguro por debajo de un firewall hasta un servidor](/docs/images/procy-hero.svg)

Procy te da acceso remoto y gestión de tus servidores, routers y estaciones de trabajo, sin VPN, sin hosts de salto
y sin redirección de puertos. Un pequeño cliente (`rport`) en cada dispositivo se conecta hacia fuera al servidor de Procy (`rportd`) y mantiene la
conexión abierta. A través de ella puedes ver tu flota, ejecutar comandos y scripts, programar tareas, abrir túneles SSH, de escritorio remoto
y web desde el navegador, y guardar secretos compartidos en un almacén seguro.

![Cómo funciona Procy: administradores y usuarios llegan al servidor de Procy por HTTPS; los clientes de redes privadas
se conectan hacia fuera a través de su firewall, y los túneles viajan por esa
conexión](/docs/images/procy-principle.svg)

Toda conexión empieza en el lado del dispositivo. Nada en la red del dispositivo tiene que aceptar conexiones entrantes.
Las personas acceden a los dispositivos con su inicio de sesión en Procy, desde el sitio web o con el comando [`procy`](/docs/api-and-cli/cli/),
sin abrir ningún puerto en internet. Los túneles también pueden unir dos dispositivos directamente, por ejemplo los terminales de un almacén
y su servidor ERP en sedes distintas.

**Novedades de diciembre de 2026:** conexiones con tu inicio de sesión de forma predeterminada, un ajuste de puertos públicos por organización,
túneles entre dispositivos y un único programa `procy` para todos los sistemas. Consulta las [novedades](/docs/whats-new/).

## Elige tu camino {#choose-your-path}

**Procy alojado.** Nosotros gestionamos el servidor por ti en [procy.sh](https://procy.sh). Regístrate con Google o Microsoft, obtén una prueba gratuita,
invita a tu equipo y añade dispositivos en pocos minutos.
{{< button relref="/hosted/getting-started" >}}Empezar en procy.sh{{< /button >}}

**Autoalojado.** Ejecuta el mismo servidor de código abierto en tu propia máquina, con SQLite o Postgres, y en varios nodos si
los necesitas.
{{< button relref="/self-hosting/quick-start" >}}Inicio rápido del autoalojamiento{{< /button >}}

Ambos ejecutan el mismo software. La mayoría de las páginas sirven para los dos. Las páginas y secciones que solo se aplican a uno de ellos lo indican al
principio.

## Qué contiene esta documentación {#whats-in-these-docs}

| Sección | Qué abarca |
| --- | --- |
| [Procy alojado](/docs/hosted/) | Registro, organizaciones, miembros, permisos, facturación y las reglas de firewall para procy.sh. |
| [Dispositivos](/docs/devices/) | Instalar y emparejar el cliente, quién puede acceder a un dispositivo, grupos de dispositivos, etiquetas y rótulos, estado de actualizaciones y monitorización. |
| [Túneles y acceso remoto](/docs/remote-access/) | Túneles SSH, RDP, VNC y web, bajo demanda o permanentes, y los proxies del navegador. |
| [Comandos y automatización](/docs/automation/) | Comandos, scripts y la biblioteca de scripts, programaciones, envío de archivos y el almacén seguro. |
| [API y CLI](/docs/api-and-cli/) | Tokens de API y autenticación, la API REST y la línea de comandos `procy`. |
| [Autoalojamiento](/docs/self-hosting/) | Instalar, proteger y escalar tu propio servidor: HTTPS, Postgres, inicio de sesión con Google o Microsoft, 2FA. |

La API REST se describe en la [referencia de la API](/docs/api/).

{{< hint type=note >}}
Los programas, paquetes y archivos de configuración siguen usando los nombres de `rport`: `rportd` (servidor), `rport` (cliente),
`/etc/rport/rportd.conf` y `/etc/rport/rport.conf`.
{{< /hint >}}

## Ayuda y comentarios {#help-and-feedback}

- **Errores y peticiones de funciones:** [abre una incidencia](https://github.com/pohcee/procy-server/issues) en GitHub.
- **Preguntas y charla:** únete al [Discord de Procy](https://discord.gg/uyTU7WkCrx).
- **Soporte de Procy alojado:** [support@procy.sh](mailto:support@procy.sh).
- **Informes de seguridad:** [security@procy.sh](mailto:security@procy.sh). Por favor, no abras una incidencia pública.

## ¿Por qué Procy? {#why-procy}

Todo proyecto necesita una mascota, y la nuestra es un mapache: hábil con las manos, activo de noche y muy bueno colándose en
sitios a los que nunca debió llegar. Ese es precisamente el trabajo de un túnel remoto.

El primer nombre que se puso sobre la mesa fue **Cannie**. Suena como *canny* («astuto» en inglés), que es exactamente lo que es un mapache, y también
suena como *can*, el cubo de basura que todo mapache sabe abrir. Por desgracia, medio internet había tenido la misma idea.

Así que recurrimos al latín. El género del mapache es *Procyon*, y *callidus* significa astuto o hábil: ***Procyon callidus***,
el mapache astuto. Además, Procyon es la estrella más brillante de *Canis Minor*, así que algo de Cannie sigue vivo en
el cielo nocturno.

*Procyon callidus* es un trabalenguas, así que se quedó en **Procy** (se pronuncia «PRÓ-si»). Suena muy parecido a *proxy*, algo que, para una
herramienta de túneles y acceso remoto, decidimos que es una virtud y no un defecto.

## Licencia y créditos {#license-and-credits}

Procy es código abierto bajo la [GNU Affero General Public License v3.0](https://github.com/pohcee/procy-server/blob/main/LICENSE)
(AGPL-3.0-only). Si ejecutas una versión modificada como servicio de red, debes ofrecer su código fuente a los usuarios
de ese servicio.

Procy continúa los proyectos de código abierto rport y OpenRPort. Su código se publicó bajo la licencia MIT y se
incluye bajo sus términos originales. El aviso está en
[LICENSES/MIT-rport-openrport.txt](https://github.com/pohcee/procy-server/blob/main/LICENSES/MIT-rport-openrport.txt),
y el archivo [NOTICE](https://github.com/pohcee/procy-server/blob/main/NOTICE) contiene los detalles. Gracias a
[jpillora/chisel](https://github.com/jpillora/chisel) por sentar las bases de los túneles.
