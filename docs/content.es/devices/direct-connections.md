---
title: "Conexiones directas"
weight: 28
slug: direct-connections
source_hash: 906ce2b348618046e483f0974906434b5d66777d7b9ea71120a0c69de5c09816
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Las conexiones directas necesitan la versión 0.52.0 o posterior del cliente de Procy en el dispositivo. `procy` en tu
ordenador necesita la versión 1.17.0.
{{< /hint >}}

Con una conexión directa, los datos van directamente entre sus dos extremos, cifrados de uno a otro. También se llama conexión
punto a punto. Procy solo pone en contacto a los dos: transmite una solicitud breve y su respuesta. **Los datos en sí no pasan
por Procy.** Cuando ambos extremos están en la misma red, no salen de ella.

Esta página es para los administradores de una organización en Procy y para quienes gestionan la red de un sitio. Estos últimos
encontrarán lo que necesitan en [qué debe permitir la red](#what-the-network-must-allow).

## Qué puede ir directamente {#what-can-go-directly}

| Conexión | Dónde lo eliges | Si no hay vía directa |
| --- | --- | --- |
| [Entre dos dispositivos](/docs/remote-access/tunnels-between-devices/) | en el túnel, o en el [perfil de dispositivos](/docs/devices/device-profiles/#tunnels) del que procede | lo que elijas: a través de Procy, o nada |
| [Desde un ordenador con `procy`](/docs/remote-access/connecting-with-procy/#straight-to-the-device) | para la organización, o en el comando | lo que elijas, como arriba |
| [Desde páginas web](#tunnels-from-web-pages) de tu propia aplicación a un programa de un dispositivo | siempre directamente | ninguna; la aplicación puede usar otra vía |

Para las dos primeras hay tres opciones:

| Opción | En la API | Qué hace |
| --- | --- | --- |
| **A través del servidor de Procy** | `relay` | Como siempre. Funciona en cualquier red que permita a los dispositivos llegar a Procy. Es la opción predeterminada. |
| **Directamente si es posible** | `direct_first` | Directamente donde las redes lo permiten; si no, a través del servidor de Procy. |
| **Solo directamente** | `direct` | Nunca a través del servidor de Procy. Donde las redes no permiten una conexión directa, no hay conexión. |

Con **Directamente si es posible**, la primera conexión puede esperar hasta 4 segundos mientras lo intenta.

Con `procy`, pueden ir directamente: `ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` y `connect`.

Siguen pasando por el servidor de Procy: los puertos públicos, porque son puertos de ese servidor; las páginas de terminal,
escritorio remoto y archivos del sitio web; y `procy mount`, porque el servidor inicia sesión en el dispositivo por él.

**Todo esto se configura en Procy, y nada en los dispositivos.** Los cambios llegan a un dispositivo conectado en pocos
segundos, sin reiniciarlo.

## Qué debe permitir la red {#what-the-network-must-allow}

A menudo no hay nada que cambiar. Ambos extremos preguntan a un servidor en internet cuál es su dirección exterior (esto se
llama STUN) y luego se envían paquetes desde dentro. La mayoría de los routers dejan entrar las respuestas.

**Hacia fuera**, desde la red de cada extremo:

| Desde | Destino | Puerto | Por qué |
| --- | --- | --- | --- |
| Dispositivo | `connect.procy.sh` | TCP 80 o 443 | La conexión del dispositivo con Procy, consulta los [requisitos de red](/docs/hosted/network-requirements/#devices-the-procy-client) |
| Ordenadores y navegadores | `procy.sh` | TCP 443 | La puesta en contacto |
| Todos | `us-central1.connect.procy.sh`, `us-east1.connect.procy.sh` | UDP 3478 | Conocer la dirección exterior (STUN) |
| Todos | cualquiera | UDP, cualquier puerto | La propia conexión directa |

Estos son los nombres de Procy alojado. Para tu propio servidor, usa los nombres de sus [ajustes](#on-your-own-server). Las
direcciones fijas están en los [requisitos de red](/docs/hosted/network-requirements/#if-your-firewall-allows-ip-addresses-only).

**Hacia dentro**, nada, salvo que los routers sean demasiado estrictos. Algunos routers y cortafuegos usan otro puerto exterior
para cada destino (NAT simétrico), algo habitual en las redes de empresa. Cuando ambos extremos tienen un router así, o uno lo
tiene y el otro solo deja entrar a remitentes conocidos, no pueden encontrarse. En ese caso, [reenvía un puerto UDP](#forward-a-port)
al dispositivo.

### Reenviar un puerto {#forward-a-port}

Un puerto UDP basta para todas las conexiones directas de un dispositivo, de cualquier tipo. La regla en el router o el
cortafuegos:

| Regla | Valor |
| --- | --- |
| Protocolo | UDP |
| Puerto exterior | un puerto de tu elección, por ejemplo 7651 |
| Reenviar a | la dirección interior del dispositivo, y un puerto UDP libre en él, por ejemplo 7651 |
| Orígenes permitidos | cualquier dirección, si las personas o los navegadores pueden estar en cualquier parte; si no, las direcciones de los otros extremos |

Después, indícaselo a Procy: abre la página del dispositivo, pestaña **Túneles**, tarjeta **Conexiones directas**, y elige
**Configurar** junto a **Puerto UDP reenviado**.

- **Puerto UDP del dispositivo**: aquel al que lleva la regla.
- **Puerto externo**: solo si es otro.
- **Direcciones públicas del sitio**: normalmente vacío, porque Procy encuentra la dirección por sí mismo. Si el sitio tiene
  varias líneas de internet o direcciones exteriores, introduce aquellas desde las que se reenvía el puerto.

Al guardar se cierran las conexiones directas abiertas del dispositivo; las nuevas usan el puerto.

Ten en cuenta estas tres cosas en el lado de la red:

- **Da al dispositivo una dirección fija** en su red, o un día la regla llevará a otra parte.
- **El cortafuegos del propio dispositivo** también debe dejar entrar el puerto:

  ```sh
  sudo ufw allow 7651/udp                                                         # Ubuntu, Debian con ufw
  sudo firewall-cmd --permanent --add-port=7651/udp && sudo firewall-cmd --reload # Red Hat y otros con firewalld
  ```

  En Windows, en PowerShell como administrador:

  ```powershell
  New-NetFirewallRule -DisplayName 'Procy direct connections' -Direction Inbound -Action Allow `
    -Protocol UDP -LocalPort 7651 -Program 'C:\Program Files\rport\rport.exe'
  ```

- **Lo que el dispositivo envía desde ese puerto** tiene que salir con la misma dirección y el mismo puerto exteriores que se
  reenvían. La mayoría de los routers lo hacen solos. En un sitio con varias direcciones exteriores, quizá tengas que añadir
  una regla de NAT de salida (de origen) para el puerto.

Con IPv6 no se reenvía nada. Si tu cortafuegos bloquea el IPv6 entrante, puedes abrir el mismo puerto UDP hacia el dispositivo.

### Varios dispositivos detrás de un router {#several-devices-behind-one-router}

Cada dispositivo necesita su propio puerto exterior. El puerto en el dispositivo puede ser el mismo:

| Exterior | Reenviado a | En Procy, para ese dispositivo |
| --- | --- | --- |
| `203.0.113.10`, UDP 7651 | `10.1.0.2`, UDP 7651 | puerto UDP 7651 |
| `203.0.113.10`, UDP 7652 | `10.1.0.3`, UDP 7651 | puerto UDP 7651, puerto externo 7652 |

### Qué expone el puerto abierto {#what-the-open-port-exposes}

- **Solo responde a conexiones anunciadas.** Cada una debe anunciarse primero a través de Procy, que comprueba quién la pide.
  Todo lo demás que llega al puerto no recibe ninguna respuesta, así que un escaneo de puertos no puede saber que ahí hay algo.
- **Solo lleva a lo que está configurado en Procy.** Una página web llega a un programa, un túnel entre dispositivos a su único
  destino, y una persona a lo que permite su acceso. El dispositivo vuelve a comprobar lo que rechazan sus propios ajustes.
- **Todo el tráfico va cifrado** entre los dos extremos, y cada uno comprueba la clave del otro.
- **No da acceso de mantenimiento.** Nadie puede iniciar sesión en el dispositivo ni en Procy a través del puerto. La conexión
  que usa el propio Procy para el dispositivo es otra, que el dispositivo abre desde dentro.
- **Los registros** no contienen direcciones exteriores, ni tokens, ni ninguno de los datos.

## Entre dispositivos {#between-devices}

Crea o edita un [túnel entre dispositivos](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices) y, en
**Camino de los datos**, elige **Directamente si es posible** o **Solo directamente**. En un perfil de dispositivos, la opción
está en el formulario del túnel y se aplica al túnel de cada dispositivo. Ambos dispositivos necesitan el cliente de Procy
0.52.0; con uno más antiguo, **Directamente si es posible** pasa por el servidor de Procy, y **Solo directamente** muestra que el
dispositivo necesita una actualización.

Todo lo demás sigue igual: los orígenes permitidos, las claves de los dispositivos, la conmutación por error, los límites y la
actividad. Además, los dos dispositivos mantienen abierta su conexión cifrada a través de Procy mientras se usa la directa. Esa
conexión no transporta datos entonces, pero cuando termina, por ejemplo porque desactivas el túnel, la conexión directa
también termina.

## Personas con procy {#people-with-procy}

En **Ajustes → Organización → Conexiones directas**, **Conexiones de las personas** indica cómo se conecta `procy` salvo que un
comando diga otra cosa. Consulta [directamente al dispositivo](/docs/remote-access/connecting-with-procy/#straight-to-the-device).

## Túneles desde páginas web {#tunnels-from-web-pages}

Algunas aplicaciones web muestran o cargan datos que están en un ordenador de un sitio. Normalmente esos datos dan un rodeo por
un servidor en internet. Con un túnel desde páginas web, las páginas de la aplicación en el navegador de una persona los
intercambian directamente con un programa del dispositivo. El navegador no necesita nada instalado; puede preguntar una vez a la
persona si la página puede acceder a dispositivos de la red local.

Tienes que ser **administrador** en Procy, y la aplicación tiene que [admitirlo](#for-developers).

1. **Una vez para la organización:** abre **Ajustes → Organización → Conexiones directas**. Añade la clave pública con la que
   firma la aplicación y las direcciones de sus páginas, por ejemplo `https://app.example.com`. El proveedor de la aplicación te
   da ambas cosas. La tarjeta también muestra la **Dirección para la aplicación** y los **Servidores STUN**, que el proveedor
   necesita.
2. **Para cada dispositivo:** abre **Túneles**, elige **Nuevo túnel** y haz que empiece desde páginas web. Elige el
   dispositivo e introduce un nombre y el **puerto** en el que escucha el programa en el dispositivo.

El programa debe escuchar en el propio dispositivo (`127.0.0.1`), para que el puerto no esté abierto en la red del
dispositivo. Debe escuchar siempre, también cuando no hay ninguna página conectada: si no, la comprobación dice que el
programa no responde (`unavailable` con el motivo `program`). Un dispositivo puede tener un túnel desde páginas web, y hasta
64 navegadores pueden estar conectados a él a la vez. Una página puede estar conectada a varios dispositivos, cada uno con su
propio túnel.

{{< hint type=important >}}
**Comprueba el puerto.** Las páginas llegan a cualquier programa que escuche en él. El programa debe comprobar
[la primera línea](#the-first-line) de cada conexión, para que nada más en el dispositivo pueda hacerse pasar por Procy. No
introduzcas el puerto de una base de datos, de un recurso compartido de archivos ni de otro programa que no se haya hecho para esto.
{{< /hint >}}

**Quién entra.** Para cada conexión, la aplicación firma un token para un navegador y un dispositivo, que caduca en 5 minutos
como máximo. El servidor de Procy y el dispositivo lo comprueban con la clave pública, y el servidor solo deja preguntar a las
páginas que introdujiste. Sin una clave, nadie entra. Lo que una persona puede ver o hacer depende de la aplicación.

Un token abre este único programa y nada más: ningún otro puerto ni dispositivo, y ningún acceso de mantenimiento. Si el
`rport.conf` del dispositivo tiene una lista `tunnel_allowed` que no incluye el puerto, o rechaza las conexiones del servidor, no
hay túnel. Los cambios del túnel aparecen en el registro de auditoría como `client.direct`, con los valores anteriores y nuevos
y quién los hizo; los de las claves y las páginas, como `organization.direct`.

### El archivo del programa {#the-programs-file}

El cliente de Procy escribe un archivo, `program.json`, que indica al programa lo que necesita. Está en la primera de estas
carpetas que existe o se puede crear; la página del túnel muestra cuál:

| | Linux | Windows |
| --- | --- | --- |
| Primero | `/var/lib/procy-direct` | `C:\Program Files\procy-direct` |
| Si no | la carpeta `direct` del directorio de datos del cliente, normalmente `/var/lib/rport/direct` | la carpeta `direct` del directorio de datos del cliente |

```json
{"v": 1, "device": "…", "target": "127.0.0.1:8090", "fingerprint": "AB:CD:…", "secret": "…", "api": "http://127.0.0.1:7650"}
```

| Campo | Qué es |
| --- | --- |
| `device` | El ID del dispositivo, que nombran los tokens |
| `target` | La dirección del túnel. Un programa que encuentra ahí una dirección distinta de la suya no recibe conexiones |
| `fingerprint` | La huella de la clave del dispositivo, que comprueban las páginas de la aplicación |
| `secret` | Demuestra al programa que una conexión viene del cliente de Procy. No cambia hasta que se elimina el archivo |
| `api` | Dónde los programas del dispositivo pueden enumerar y cerrar conexiones |

Pueden añadirse más campos. El archivo se escribe cada vez que cambia el túnel, así que vuelve a leerlo cuando el secreto no
coincida.

**Quién puede leerlo.** El propio usuario del cliente y los administradores. Un programa que se ejecuta con otro usuario obtiene
acceso a través de un grupo, de una de estas dos formas:

- **La carpeta tiene el grupo.** Quien instala el programa crea la carpeta de antemano, y no hay que introducir nada en Procy.
  En Linux, para un programa del grupo `example-app`:

  ```sh
  sudo install -d -o rport -g example-app -m 2750 /var/lib/procy-direct
  ```

  En Windows, en PowerShell como administrador:

  ```powershell
  New-Item -ItemType Directory 'C:\Program Files\procy-direct'
  icacls 'C:\Program Files\procy-direct' /grant 'example-app:(OI)(CI)RX'
  ```

- **El grupo está en el túnel**, en **Grupo del programa**. En Linux, el usuario del cliente debe estar en ese grupo, y el
  programa necesita una forma de entrar en la carpeta.

Los grupos a los que pertenecen todos, como `users`, `nogroup`, `Everyone` o `Domain Users`, se rechazan en el túnel y se
ignoran en la carpeta. El cliente solo usa la carpeta si pertenece al usuario del cliente o a root y los demás no pueden
escribir en ella.

### La primera línea {#the-first-line}

El programa recibe una conexión TCP por cada flujo que abre una página. El cliente de Procy **siempre envía primero una
línea**, antes de nada de la página:

```json
{"v":1,"secret":"…","connection":"0f62f9f1…","fingerprint":"AB:CD:…"}
```

Es JSON y termina con un salto de línea. El programa compara `secret` con el de `program.json` y cierra la conexión cuando es
incorrecto o falta. `fingerprint` es la huella de la clave del navegador, aquella para la que se firmó el token de la
aplicación. Después del salto de línea vienen los bytes de la página.

**Esta línea forma parte de la interfaz y se mantiene.** Las versiones posteriores pueden añadirle campos, que los programas
deben ignorar, pero no la omitirán ni cambiarán el significado de estos campos mientras `v` sea 1.

## Comprobar y probar {#check-and-test}

Encontrarás ambas cosas en la página del dispositivo, pestaña **Túneles**, tarjeta **Conexiones directas**, y en la página de un
túnel desde páginas web.

**Comprobar ahora** pregunta al dispositivo lo que puede ver: si le responden los servidores STUN, detrás de qué tipo de router
está, si se llega al puerto reenviado desde fuera y si el programa acepta conexiones. Procy también lo hace por sí mismo cada
10 minutos aproximadamente en los dispositivos con un túnel desde páginas web. Una comprobación nunca afecta a las conexiones
abiertas.

| Resultado | Qué significa |
| --- | --- |
| **Listo** | La mayoría de los navegadores, ordenadores y dispositivos llegan |
| **Depende de la red** | Depende de la red del otro extremo. Un puerto reenviado lo resuelve |
| **UDP está bloqueado en …** | El dispositivo no recibió ninguna respuesta por UDP desde internet. Otros de la misma red quizá sí lleguen a él |
| **No se llega al puerto reenviado** | La regla del router, o un cortafuegos |
| **El programa no responde** | Nada acepta conexiones en el puerto del túnel |
| **Desconocido**, **Aún sin comprobar** | La propia comprobación falló, o todavía no se ha hecho ninguna. Vuelve a intentarlo |

La página también indica si un dispositivo está sin conexión, necesita una actualización o no permite conexiones directas.

**Probar desde este navegador** establece una conexión directa real desde el navegador en el que estás hasta el dispositivo, y
la vuelve a cerrar. No envía nada al programa. Esta es la prueba que debes usar: si funciona desde fuera del sitio, la red está
bien. Si falla, indica en qué extremo está bloqueado UDP, en la medida en que se puede saber.

Con `procy`, `procy --path direct forward DEVICE PORT` intenta lo mismo desde tu ordenador, y `procy direct check DEVICE`
muestra la comprobación.

### Si no funciona {#if-it-doesnt-work}

| Lo que ves | Motivo probable |
| --- | --- |
| Funciona en la red del sitio, pero no desde fuera | Un router estricto o UDP bloqueado. [Reenvía un puerto](#forward-a-port) |
| No se llega al puerto reenviado | El cortafuegos del propio dispositivo, un puerto o una dirección exterior incorrectos, o falta la regla de salida |
| Solo funciona desde algunos lugares | La otra red bloquea UDP, por ejemplo en un hotel o en una red de empresa estricta |
| Un túnel entre dispositivos va «Por ahora, a través del servidor de Procy» | Ahora mismo no hay vía directa. Se vuelve a intentar a los 2 minutos |

Un escáner de puertos no puede comprobar el puerto reenviado, porque no responde. Para ver si llegan paquetes, ejecuta esto en
un dispositivo Linux y envía algo desde **fuera** de la red:

```sh
sudo tcpdump -n -i any udp port 7651          # en el dispositivo
echo test | nc -u -w1 203.0.113.10 7651       # desde fuera
```

El paquete debe aparecer en el dispositivo. No hay respuesta, y así debe ser.

## Lo que ves en Procy {#what-you-see-in-procy}

- La página **Túneles** enumera los túneles desde páginas web junto con los demás. Su **Mapa** dibuja las conexiones directas
  como una línea recta entre los dos extremos.
- La [actividad de túneles](/docs/remote-access/tunnel-activity/) muestra **Directo** en cada conexión de un túnel entre
  dispositivos y de `procy` que fue directamente. Los dos extremos informan de sus bytes, y no cuentan como tráfico de tu
  organización. Las conexiones desde páginas web no aparecen ahí; la página del túnel muestra cuántos navegadores están
  conectados.

## Qué velocidad alcanza {#how-fast-it-is}

Una conexión directa no siempre es la más rápida. A la misma distancia, suele transferir archivos grandes más despacio que el
camino por el servidor, porque las conexiones que pueden crear los navegadores frenan más cuando se pierden paquetes.

Esto es cuánto **más lenta** fue la conexión directa que por el servidor, con un archivo de 100 MB entre dos dispositivos con
100 Mbit/s cada uno:

| Ida y vuelta entre los extremos | Sin paquetes perdidos | 1 de cada 10 000 perdido | 1 de cada 1000 perdido |
| --- | --- | --- | --- |
| < 1 ms (una misma red) | 4 % | 4 % | 4 % |
| 10 ms | 4 % | 4 % | 19 % |
| 30 ms | 4 % | 8 % | 57 % |
| 80 ms | 2 % | 56 % | 73 % |

- **Con 1 Gbit/s**, la directa fue entre un 28 % y un 88 % más lenta. Una conexión alcanzó como máximo unos 30 MB/s, y más en un
  ordenador más rápido.
- **Son valores de laboratorio** de la versión 0.52, con un servidor a medio camino entre los extremos y sin más trabajo. Si el
  servidor está lejos u ocupado, la directa puede ser más rápida. Para comparar en tus propias líneas, copia un archivo grande
  con `procy --path direct` y con `procy --path relay`.
- **Establecer la conexión** tarda hasta un segundo más, aproximadamente, que por el servidor.

Elige la directa para que los datos no pasen por el servidor, o porque los extremos están cerca. Para archivos grandes a larga
distancia, el camino por el servidor suele ser más rápido. Los túneles desde páginas web son siempre directos.

## En tu propio servidor {#on-your-own-server}

El servidor 0.52.0 incluye las conexiones directas. Para dispositivos y personas que no están en una misma red, necesita
servidores STUN en `rportd.conf`:

```toml
[direct]
  stun_listen = "0.0.0.0:3478"
  stun_servers = ["stun1.example.com:3478", "stun2.example.com:3478"]
```

- `stun_listen` convierte este servidor en un servidor STUN en esa dirección UDP. Abre el puerto en su cortafuegos. STUN le dice
  a un ordenador su propia dirección exterior, y nada más; no transporta datos.
- `stun_servers` son aquellos a los que preguntan los dispositivos, los navegadores y `procy`: normalmente el propio nombre de
  este servidor. Indica dos con direcciones IP distintas si puedes; si no, Procy no puede saber lo estricto que es el router de
  un dispositivo. También sirven otros servidores STUN.

En un clúster, `stun_servers` debe ser igual en todos los nodos. Consulta también
[actualizar a la 0.52](/docs/self-hosting/postgres/#upgrading-to-052).

## Para desarrolladores {#for-developers}

La aplicación firma los tokens, y sus páginas usan un pequeño módulo de JavaScript sin dependencias. El módulo, el formato de
los tokens y el protocolo se describen
[junto al código fuente](https://github.com/pohcee/procy-server/blob/main/share/direct/PROTOCOL.md).

**Prueba antes de confiar en ello.** `test()` del módulo averigua desde el navegador de una persona si se puede establecer una
conexión directa, para que la aplicación pueda usar otra vía cuando no se puede. Necesita un token firmado, igual que una
conexión, y no abre ningún flujo hacia el programa. Responde con un JSON como

```json
{"ok": false, "reason": "no_direct_connection", "detail": "device_udp", "message": "…", "ms": 10480}
```

| `reason` | Qué significa |
| --- | --- |
| `no_direct_connection` | Las redes no lo permiten; `detail` da más información, consulta abajo |
| `offline` | El dispositivo no está conectado a Procy |
| `not_set_up` | El dispositivo no tiene un túnel desde páginas web, o está desactivado |
| `update_needed` | El cliente de Procy del dispositivo es demasiado antiguo |
| `refused_by_device` | El propio `rport.conf` del dispositivo no lo permite |
| `unavailable` | Las conexiones directas no funcionan en el dispositivo; su página en Procy indica por qué |
| `refused` | El token no es válido |
| `wrong_device` | La respuesta vino de un dispositivo distinto del que esperaba la aplicación |
| `busy`, `rate_limited` | Demasiadas conexiones o intentos. Vuelve a intentarlo más tarde |
| `unsupported` | El navegador no puede establecer conexiones directas, o sus ajustes las desactivan |
| `signaling` | No se pudo llegar al servidor de Procy, o la página no es de la organización: el navegador oculta a esa página el rechazo del servidor |

Con `no_direct_connection`, `detail` indica lo que probablemente lo impide, en la medida en que se puede saber: UDP está
bloqueado en el extremo del navegador (`browser_udp`), en el del dispositivo (`device_udp`) o en ambos (`both_udp`), o los
routers son demasiado estrictos (`no_path`).

**Desde el servidor de tu aplicación**, la [API](https://procy.sh/docs/api/) ofrece la comprobación de un dispositivo. Necesita un usuario
o un token de API con el permiso de **túneles**:

```sh
curl -s -u "$CREDS" https://procy.sh/api/v1/clients/DEVICE_ID/direct/check           # la última, al instante
curl -s -u "$CREDS" -X POST https://procy.sh/api/v1/clients/DEVICE_ID/direct/check   # comprobar ahora
```

La respuesta tiene `result` (`ready`, `depends`, `unavailable` o `unknown`), `reason` y `checked_at`. `unavailable` significa
que ningún navegador pudo llegar, y `unknown`, que la propia comprobación falló. Los administradores configuran los túneles con
`PUT /clients/{client_id}/direct`, y las claves y páginas de la organización con `PUT /organization/direct`.
