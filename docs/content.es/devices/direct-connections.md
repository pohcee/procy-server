---
title: "Conexiones directas"
weight: 28
slug: direct-connections
source_hash: 7f408a1c67f4037f15a0c71d9ce72e712eb020ce89e7d3ef0bf5ff9a3f146739
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Las conexiones directas necesitan la versión 0.52.0 o posterior del cliente de Procy.
{{< /hint >}}

Esta página es para los administradores de TI y de redes de un sitio donde una aplicación web usa conexiones directas.
Explica qué son, qué debe permitir el firewall y qué queda abierto con ello.

## Para qué sirven {#what-they-are-for}

Algunas aplicaciones web muestran o cargan datos que están en un ordenador de tu sitio: el **dispositivo**. Sin una conexión
directa, esos datos dan un rodeo por un servidor en internet. Con ella, el navegador de una persona y el dispositivo los
intercambian directamente, cifrados de extremo a extremo. Si ambos están en la misma red, los datos se quedan en ella.
En ese caso, el navegador puede preguntar una vez a la persona si la página puede acceder a dispositivos de la red local.

Procy es el software del dispositivo que lo hace posible. Su servidor solo pone en contacto el navegador y el dispositivo:
transmite una solicitud breve y su respuesta. **Los datos nunca pasan por Procy.**

Cuando los dos no pueden alcanzarse directamente, no hay conexión directa, y el navegador lo sabe al cabo de 10 a
12 segundos. La aplicación usa entonces su otra vía, si la tiene. Pregunta a su proveedor cuál es.

## ¿Tienes que cambiar algo? {#do-you-need-to-change-anything}

A menudo no. El navegador y el dispositivo preguntan a un servidor en internet cuál es su dirección exterior (esto se llama
STUN) y luego se envían paquetes desde dentro. La mayoría de los routers dejan entrar las respuestas, así que no hay que
abrir nada.

Esto no funciona cuando el router o el firewall usa **otro puerto exterior para cada destino** (también llamado NAT
simétrico), algo habitual en las redes de empresa. En ese caso, redirige un puerto al dispositivo, como se describe abajo.

## Qué debe permitir el firewall {#what-the-firewall-must-let-through}

**Hacia fuera**, desde el dispositivo y los navegadores:

| Desde | Destino | Puerto | Por qué |
| --- | --- | --- | --- |
| Dispositivo | `connect.procy.sh` | TCP 80 o 443 | La conexión del dispositivo con Procy, consulta los [requisitos de red](/docs/hosted/network-requirements/#devices-the-procy-client) |
| Navegadores | `procy.sh` | TCP 443 | La puesta en contacto |
| Dispositivo y navegadores | los servidores STUN de los ajustes del dispositivo | UDP, normalmente 3478 | Conocer la dirección exterior |
| Dispositivo y navegadores | cualquiera | UDP, cualquier puerto | La propia conexión directa |

**Hacia dentro**, solo si rediriges un puerto:

| Regla | Valor |
| --- | --- |
| Protocolo | UDP |
| Puerto exterior | un puerto de tu elección, por ejemplo 7651 |
| Redirigir a | la dirección interior del dispositivo, su `udp_port` |
| Orígenes permitidos | cualquier dirección: los navegadores pueden estar en cualquier parte |

- El firewall del propio dispositivo también debe dejar entrar el puerto, consulta los [ejemplos](#examples).
- La regla también debe cubrir lo que el dispositivo **envía** desde ese puerto: tiene que salir con la misma dirección y el
  mismo puerto exteriores que se redirigen. La mayoría de los routers lo hacen solos con un puerto redirigido. En un sitio con
  varias direcciones exteriores, quizá tengas que configurarlo de forma explícita, con una regla de NAT de salida (de origen)
  para este puerto.
- Con IPv6 no se redirige nada. Si tu firewall bloquea el IPv6 entrante, puedes abrir el mismo puerto UDP hacia el dispositivo.

## Qué expone el puerto abierto {#what-the-open-port-exposes}

- **Solo responde a conexiones anunciadas.** Una conexión debe anunciarse primero a través de Procy, con un pase que la
  aplicación firmó para un solo navegador y para este único dispositivo, y que caduca en minutos. Todo lo demás que llega al
  puerto no recibe ninguna respuesta, así que un escaneo de puertos no puede saber que ahí hay algo.
- **Lleva a un solo programa.** Los ajustes del dispositivo indican el único programa local al que llegan los navegadores. Ni
  un navegador, ni el pase de la aplicación, ni el servidor de Procy pueden elegir otro programa, puerto u ordenador.
- **No da acceso de mantenimiento.** El acceso remoto al dispositivo con Procy usa otra conexión, que el dispositivo abre desde
  dentro. Las conexiones directas se ejecutan en un proceso propio.
- **Todo va cifrado** entre el navegador y el dispositivo, y cada uno comprueba la clave del otro.
- **Los registros** no contienen direcciones de navegadores, ni pases, ni ninguno de los datos.

Lo que una persona puede ver o hacer depende de la aplicación, igual que sin conexión directa.

## Los ajustes {#the-settings}

Están en la sección `[direct]` del archivo de configuración del cliente: `/etc/rport/rport.conf` en Linux,
`C:\Program Files\rport\rport.conf` en Windows. El proveedor de la aplicación te da `target`, `keys` y `stun`.

| Ajuste | Valor predeterminado | Qué hace |
| --- | --- | --- |
| `enabled` | `false` | Activa las conexiones directas |
| `target` | ninguno, obligatorio | El programa del dispositivo al que llegan los navegadores. Una dirección del propio dispositivo, por ejemplo `127.0.0.1:8090` |
| `keys` | ninguno, obligatorio | Las claves públicas de la aplicación, como `'ID:KEY'`. El dispositivo no deja entrar a nadie sin un pase firmado con una de ellas |
| `stun` | ninguno | Servidores que le dicen al dispositivo su dirección exterior, como `'NAME:PORT'` |
| `udp_port` | cualquier puerto libre | El puerto del dispositivo al que rediriges. Sin definir: no hace falta redirigir nada |
| `outside_port` | igual que `udp_port` | El puerto redirigido en el exterior, si es otro |
| `outside_addresses` | la que ve el servidor STUN | Tus direcciones IP exteriores desde las que se redirige el puerto |
| `program_group` | ninguno | El grupo en el que se ejecuta el programa, consulta [más abajo](#the-programs-access). En Windows también un usuario |
| `max_browsers` | `16` | El máximo de navegadores conectados a la vez |
| `idle` | `'15m'` | Cuánto tiempo sigue abierta una conexión que no se usa |
| `listen` | `'127.0.0.1:7650'` | Dónde preguntan los programas del dispositivo por las conexiones. Solo una dirección del propio dispositivo |
| `dir` | la carpeta `direct` en `data_dir` | Contiene la clave del dispositivo y `program.json`, que indica al programa su dirección y su secreto |

Reinicia el cliente después de un cambio. Un error en la sección desactiva las conexiones directas, y el registro del cliente
dice qué está mal. Todo lo demás sigue funcionando.

**Varias direcciones exteriores o líneas de internet:** indica en `outside_addresses` todas las direcciones desde las que se
redirige el puerto. Si no, el dispositivo solo anuncia la que usa para salir, que puede ser distinta de la redirigida.

### El acceso del programa {#the-programs-access}

El programa del dispositivo lee su dirección y su secreto en `program.json`. Los administradores pueden leer el archivo. Un
programa que se ejecuta con otro usuario obtiene acceso con `program_group`. En Linux, la carpeta del cliente está cerrada
para los demás, así que da a los archivos una carpeta propia, aquí para un programa del grupo `example-app`:

```sh
sudo usermod -aG example-app rport
sudo install -d -o rport -g example-app -m 750 /var/lib/procy-direct
```

```toml
  dir = '/var/lib/procy-direct'
  program_group = 'example-app'
```

## Ejemplos {#examples}

### Linux {#linux}

En `/etc/rport/rport.conf`:

```toml
[direct]
  enabled = true
  target = '127.0.0.1:8090'
  keys = ['2026-a:11qYAYKxCrfVS_7TyWQHOg7hcvPapiMlrwIaaPcHURo']
  stun = ['stun.example.com:3478']
  udp_port = 7651
  outside_addresses = ['203.0.113.10']
```

Después, abre el puerto en el dispositivo y reinicia el cliente:

```sh
sudo ufw allow 7651/udp                                                         # Ubuntu, Debian with ufw
sudo firewall-cmd --permanent --add-port=7651/udp && sudo firewall-cmd --reload # Red Hat and others with firewalld
sudo systemctl restart rport
```

### Windows {#windows}

La misma sección va en `C:\Program Files\rport\rport.conf`. Después, en PowerShell como administrador:

```powershell
New-NetFirewallRule -DisplayName 'Direct connections' -Direction Inbound -Action Allow `
  -Protocol UDP -LocalPort 7651 -Program 'C:\Program Files\rport\rport.exe'
Restart-Service rport
```

### Dos dispositivos detrás de un router {#two-devices-behind-one-router}

Cada dispositivo necesita su propio puerto exterior. El puerto en el dispositivo puede ser el mismo:

| Exterior | Redirigido a | Ajustes de ese dispositivo |
| --- | --- | --- |
| `203.0.113.10`, UDP 7651 | `10.1.0.2`, UDP 7651 | `udp_port = 7651` |
| `203.0.113.10`, UDP 7652 | `10.1.0.3`, UDP 7651 | `udp_port = 7651` y `outside_port = 7652` |

La aplicación indica a qué dispositivo debe llegar un navegador. Una página puede estar conectada a varios a la vez.

## Comprobar que funciona {#check-that-it-works}

**1. El cliente.** Tras reiniciarlo, su registro (`/var/log/rport/rport.log`, `C:\Program Files\rport\rport.log`) tiene una
línea con `direct:` y `msg=ready`. Si dice `Direct connections are off`, el motivo está al lado.

**2. El puerto redirigido.** Un escáner de puertos no puede comprobarlo, porque el puerto no responde. Mira en cambio en el
dispositivo si llegan paquetes. En Linux:

```sh
sudo tcpdump -n -i any udp port 7651
```

Luego envía algo desde **fuera** de tu red, por ejemplo desde un ordenador con Linux:

```sh
echo test | nc -u -w1 203.0.113.10 7651
```

El paquete debe aparecer en el dispositivo. No hay respuesta, y así debe ser.

**3. Una conexión.** Abre la aplicación desde fuera de tu red y úsala. Después, muestra las conexiones en el dispositivo:

```sh
S=$(sudo sed -n 's/.*"secret": *"\([^"]*\)".*/\1/p' /var/lib/rport/direct/program.json) # or in your dir
curl -s -H "Authorization: Bearer $S" http://127.0.0.1:7650/v1/connections
```

Una conexión con `links` mayor que 0 está abierta. También aparecen las que terminaron en la última hora.

| Lo que ves | Motivo probable |
| --- | --- |
| Ninguna línea con `msg=ready` | `enabled` no es `true`, o el cliente es anterior a 0.52.0 |
| El paquete de prueba no llega | La regla de redirección, o un firewall delante del dispositivo |
| El paquete llega, pero no hay conexión | El firewall del propio dispositivo, un `outside_port` o unas `outside_addresses` incorrectos, o falta la regla de salida |
| Solo funciona desde algunos lugares | La otra red bloquea UDP. Allí la aplicación usa su otra vía |

## Para desarrolladores de una aplicación {#for-developers-of-an-application}

La aplicación firma los pases, y sus páginas usan un pequeño módulo de JavaScript. El protocolo, el módulo y el formato de los
pases se describen [junto al código fuente](https://github.com/pohcee/procy-server/blob/main/share/direct/PROTOCOL.md). Un
administrador de la organización de Procy define las claves de la aplicación y las direcciones de sus páginas con la
[API](https://procy.sh/docs/api/): `PUT /organization/direct`.
