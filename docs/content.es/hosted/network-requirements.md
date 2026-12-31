---
title: "Requisitos de red y reglas de firewall"
weight: 60
slug: network-requirements
source_hash: 7f59239a2a6d1921228f3b74918d8efec93ae3f7e55a4928eb04472dc025a9f3
---
{{< toc >}}

Esta página enumera lo que tu firewall, proxy o lista de permitidos debe dejar pasar para Procy alojado en `procy.sh`. Está dirigida a los
administradores de TI y de red de las sedes donde están tus dispositivos y usuarios. Si tienes tu propio servidor de Procy, se aplican las
mismas reglas con los nombres y puertos de tu servidor.

Todo es **saliente** desde tu red. Procy nunca necesita un puerto entrante ni una redirección de puertos en tu lado:
el dispositivo se conecta hacia fuera y mantiene la conexión abierta. La única excepción es opcional: para las
[conexiones directas](/docs/devices/direct-connections/), un sitio con un router estricto puede reenviar un puerto UDP a un dispositivo.

## Dispositivos (el cliente de Procy) {#devices-the-procy-client}

Cada dispositivo que ejecuta el cliente necesita:

| Destino | Puerto | Para qué |
| --- | --- | --- |
| `connect.procy.sh` | TCP 80 (o 443) | La conexión del dispositivo con Procy (un WebSocket de larga duración). |
| `us-central1.connect.procy.sh` | TCP 80 | Respaldo regional, si `connect.procy.sh` no está accesible (cuando está configurado como respaldo). |
| `us-east1.connect.procy.sh` | TCP 80 | Respaldo regional (cuando está configurado como servidor de respaldo). |
| `procy.sh` | TCP 443 | Instalación y actualización del cliente (`https://procy.sh/downloads/...`) y emparejamiento. |

Durante la instalación, los instaladores de Linux y Windows también consultan a `ip-api.com` (TCP 80) la ciudad y el país del dispositivo,
para asignarlos como [rótulos](/docs/devices/attributes/). Si falla, el dispositivo simplemente se queda sin rótulos de ubicación.

**Puertos 80 y 443:** los clientes se conectan normalmente a `connect.procy.sh:80`. Donde solo se permite HTTPS saliente, configura
`https://connect.procy.sh` (puerto 443) como servidor del cliente. El cliente comprueba la huella de la clave propia del servidor en ambos
casos, así que en la práctica el puerto 80 no es menos seguro.

**Proxies web e inspección de TLS:** la conexión es un WebSocket. Un proxy debe permitir el `Upgrade` de HTTP a WebSocket
y no debe cortar las conexiones de larga duración; el cliente se reconecta solo tras un corte, pero cada corte interrumpe las
sesiones en curso. Si tu proxy inspecciona TLS, excluye `connect.procy.sh` de la inspección o usa el puerto 80.

### Almacenamiento en la nube {#cloud-storage}

Los dispositivos con [copias o unidades en la nube](/docs/remote-access/cloud-storage/) se conectan a Google por sí mismos. El
contenido de los archivos va directamente entre el dispositivo y el bucket, no a través de Procy:

| Destino | Puerto | Por qué |
| --- | --- | --- |
| `storage.googleapis.com` | TCP 443 | Leer y escribir en el bucket. |
| `oauth2.googleapis.com` | TCP 443 | Solo para ubicaciones con el acceso propio del dispositivo, que entra con su archivo de clave o credenciales de gcloud. |
| `169.254.169.254` | TCP 80 | Solo en una VM de Google Cloud que usa su propia cuenta de servicio (el servidor de metadatos; nunca a través de un proxy). |
| el servidor de archivos de la unidad compartida | TCP 445 | Solo para una copia de una unidad compartida guardada en Procy, que el dispositivo lee por SMB. |

Las copias usan el ajuste de proxy del cliente (`[client] proxy`) si lo tiene. Si tu proxy inspecciona TLS, excluye
`storage.googleapis.com` de la inspección.

## Personas que usan la interfaz web y procy {#people-using-the-web-interface-and-procy}

Los equipos de las personas que gestionan los dispositivos necesitan:

| Destino | Puerto | Para qué |
| --- | --- | --- |
| `procy.sh` | TCP 443 | La interfaz web, la API, esta documentación y los comandos `procy`. |
| `accounts.google.com` | TCP 443 | Solo al iniciar sesión con Google. |
| `login.microsoftonline.com` | TCP 443 | Solo al iniciar sesión con Microsoft. |
| `usc1-1.connect.procy.sh`, `use1-1.connect.procy.sh` | TCP 20000–30000 | Solo para túneles de puerto (ver más abajo). |
| `storage.googleapis.com` | TCP 443 | Solo para el [almacenamiento compartido](/docs/remote-access/shared-storage/) como unidad (`procy mount shared`): sus archivos van directamente entre el ordenador y Google. |

La interfaz web y los [comandos `procy`](/docs/remote-access/connecting-with-procy/) (`procy forward`,
`procy connect`, `procy ssh`, `scp`, `rsync`, `sshfs` y `rdp`) solo necesitan el puerto 443 saliente. Funcionan a través de un
proxy HTTPS que permita WebSockets; consulta [proxies](/docs/remote-access/connecting-with-procy/#proxies).

Los puertos 20000–30000 solo hacen falta para los [túneles de puerto](/docs/remote-access/managing-tunnels/): un túnel se abre en el
servidor que tiene el dispositivo, en un puerto de este rango; su enlace indica cuál. Al abrir un túnel puedes restringirlo
a tu propia dirección (la lista de acceso del túnel). Hazlo para todo lo que sea sensible.

Si tu organización tiene los [puertos públicos](/docs/hosted/organizations/#public-ports) desactivados, nadie necesita este rango: no hay
túneles de puerto y todo va por el puerto 443. Lo único que necesita un túnel de puerto es el tráfico UDP hacia un dispositivo.

Esto se refiere a los equipos de las personas. Los propios dispositivos se siguen conectando como se describe
[más arriba](#devices-the-procy-client), por el puerto 80 o 443.

## Conexiones directas {#direct-connections}

Las [conexiones directas](/docs/devices/direct-connections/) van directamente entre dos dispositivos, o entre el ordenador o el
navegador de una persona y un dispositivo, sin pasar por Procy. Son opcionales, y están desactivadas salvo que un administrador de
tu organización las active para un túnel o para `procy`. En ese caso, ambos extremos necesitan además, hacia fuera:

| Destino | Puerto | Por qué |
| --- | --- | --- |
| `us-central1.connect.procy.sh`, `us-east1.connect.procy.sh` | UDP 3478 | Conocer la propia dirección exterior (STUN). No transporta datos. |
| el otro extremo, así que cualquier dirección | UDP, cualquier puerto | La propia conexión, cifrada de extremo a extremo. |

Donde esto no se permite, o los routers de ambos extremos son estrictos, se puede
[reenviar un puerto UDP al dispositivo](/docs/devices/direct-connections/#forward-a-port). Sin una vía directa, los túneles entre
dispositivos y `procy` pueden pasar por Procy como siempre.

## Si tu firewall solo admite direcciones IP {#if-your-firewall-allows-ip-addresses-only}

Es preferible usar reglas por nombre de host: las direcciones pueden cambiar cuando Procy añade regiones. Si tu equipo de red solo puede permitir
direcciones, estas son las actuales:

| Nombre | Dirección |
| --- | --- |
| `connect.procy.sh`, `procy.sh` | `34.149.36.189` (balanceador de carga global de Google; una sola dirección en todo el mundo) |
| `us-central1.connect.procy.sh`, `usc1-1.connect.procy.sh` | `35.232.37.46` |
| `us-east1.connect.procy.sh`, `use1-1.connect.procy.sh` | `34.26.223.147` |

Estas direcciones son estáticas. Consulta esta página si un dispositivo deja de conectarse después de un cambio en el firewall.

## Correo electrónico de Procy {#email-from-procy}

Los correos de registro, invitación y notificación llegan desde `procy@procy.sh` a través de Google Workspace (SPF, DKIM y
DMARC están configurados para `procy.sh`). Si tu filtro de correo los retiene, permite ese remitente. Las preguntas van a
[support@procy.sh](mailto:support@procy.sh); los informes de seguridad, a [security@procy.sh](mailto:security@procy.sh).

## Comprobación desde un dispositivo {#checking-from-a-device}

Desde la red del dispositivo:

```sh
# Linux / macOS: un 404 significa que la conexión funciona (el servidor responde con 404 a las peticiones web normales).
curl -s -o /dev/null -w '%{http_code}\n' http://connect.procy.sh/
curl -s -o /dev/null -w '%{http_code}\n' https://connect.procy.sh/
```

```powershell
# Windows
Test-NetConnection connect.procy.sh -Port 80
Test-NetConnection connect.procy.sh -Port 443
```

Si fallan mientras otros sitios web funcionan, tu firewall o proxy está bloqueando Procy: permite los destinos anteriores.
