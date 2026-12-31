---
title: "Túneles entre dispositivos"
weight: 11
slug: tunnels-between-devices
source_hash: 16e87d839d4aad681313a2852186851cfa7b4e728fe884dbe9b1f55e28832263
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Los túneles entre dispositivos son nuevos. Con la versión 0.46.0 o posterior del cliente de Procy en ambos
dispositivos, y del servidor de Procy si lo alojas tú, los configuras solo en Procy. Los clientes a partir de la 0.33.0
también funcionan, pero necesitan [líneas en su `rport.conf`](#lines-in-rportconf).
{{< /hint >}}

Un túnel entre dispositivos permite que una máquina que no puede ejecutar Procy, como un terminal de almacén o un
controlador, llegue a **un** servicio de otra sede. La máquina se conecta a una dirección de un dispositivo cercano. La
conexión sale por un segundo dispositivo, que la pasa al servicio.

```text
LAN machine ─────────▶ entry device ═════════▶ Procy ═════════▶ exit device ─────────▶ target
192.0.2.31             192.0.2.20:11112                                                127.0.0.1:11112
       not encrypted               encrypted from the entry               not encrypted
       by Procy                    device to the exit device              by Procy
```

| Nombre | Qué es |
| --- | --- |
| **Dispositivo de entrada** | el dispositivo donde empieza el túnel: escucha a las máquinas de la LAN |
| **Dispositivo de salida** | el dispositivo que se conecta al destino |
| **Destino** | el único `host:port` al que lleva el túnel, visto desde el dispositivo de salida |
| **Orígenes permitidos** | las direcciones de las máquinas de la LAN que pueden usar el túnel |

La máquina de la LAN no necesita software, VPN ni contraseña. Solo le das otra dirección a la que conectarse. Un túnel
entre dispositivos transporta cualquier protocolo TCP sin modificarlo, y solo TCP. Ambos dispositivos deben estar en la
misma organización.

`rport.conf`, `rportd.conf` y la API llaman a estos túneles *doors* (puertas): `[doors]`, `[[doors.entry]]`, `/doors`.

Para llegar a un dispositivo desde tu propio equipo, usa en su lugar un [túnel a un
dispositivo](/docs/remote-access/managing-tunnels/) o [`procy`](/docs/remote-access/connecting-with-procy/). Para ver un
ejemplo completo, lee primero esta página y después [Una aplicación a través de un
túnel](/docs/remote-access/tcp-tunnel/).

## Qué va cifrado {#what-is-encrypted}

Los servidores de Procy retransmiten este tráfico cifrado y no ven su contenido. Con [Camino de los datos](#how-the-data-goes)
también puede ir directamente de dispositivo a dispositivo, cifrado del mismo modo. Procy no cifra las otras dos partes del
recorrido: de la máquina de la LAN al dispositivo de entrada, y del dispositivo de salida al destino.

| Parte del recorrido | Cifrada |
| --- | --- |
| Máquina de la LAN → dispositivo de entrada | solo si lo hace la aplicación |
| Dispositivo de entrada → Procy → dispositivo de salida | sí, con TLS 1.3 de dispositivo a dispositivo |
| Dispositivo de salida → destino | solo si lo hace la aplicación |

Mantén cortas las dos partes sin cifrar:

* **Ejecuta el cliente del dispositivo de salida en la propia máquina de destino**, con un destino como
  `127.0.0.1:11112`. Así esa parte nunca sale de la máquina.
* **Coloca el dispositivo de entrada en el mismo switch o VLAN que la máquina de la LAN.** Si la máquina que envía puede
  ejecutar el cliente de Procy, conviértela en el dispositivo de entrada y escucha en `127.0.0.1`.

El servidor sí ve qué túnel se usa, la dirección de origen, las horas y el número de bytes.

### Qué no cubre {#what-this-doesnt-cover}

Un túnel entre dispositivos protege el tráfico que pasa por él. No cierra las demás vías de entrada a los dos
dispositivos. Alguien que controle el servidor de Procy, o la cuenta de un administrador, podría usar estas:

* **Comandos, scripts y recepción de archivos**, donde estén activados. Se ejecutan con el mismo usuario que el cliente,
  así que podrían leer la clave del dispositivo o cambiar su configuración.
* **Inicios de sesión guardados.** Un inicio de sesión SSH o de Windows guardado en Procy, o usado a través de él, abre el propio dispositivo.
* **Túneles al dispositivo y otras conexiones** al mismo destino, si el dispositivo las acepta.
* **Actualizaciones del cliente** que llegan a través de Procy.
* **El propio túnel.** Procy indica a los dispositivos adónde lleva un túnel, así que podría cambiar su destino o
  llevarlo a otro dispositivo.

Para cerrarlas, haz esto en **ambos** dispositivos:

1. Desactiva lo que no necesites y rechaza otras conexiones en `rport.conf`:

   ```toml
   [remote-commands]
     enabled = false
   [remote-scripts]
     enabled = false
   [file-reception]
     enabled = false
   [connections]
     accept_from_server = false
     accept_people = false
   ```

   Cambia estas secciones donde ya existan en el archivo; una sección solo puede aparecer una vez. Los túneles entre
   dispositivos siguen funcionando con todo esto desactivado. El terminal, el escritorio remoto, las unidades, los
   túneles al dispositivo y `procy`, no.
2. Fija el túnel en el archivo: pon `from_server = false` en `[doors]` y añade las [líneas](#lines-in-rportconf) del
   túnel. Así Procy no puede abrir otro túnel entre dispositivos allí ni llevar este a otro sitio. Con los comandos o
   las conexiones desactivados, como arriba, `false` es el valor predeterminado.
3. Si mantienes activadas las conexiones, define `tunnel_allowed` con una lista que excluya el destino del túnel. No se
   aplica a los túneles que tienen líneas.
4. Elimina de Procy los inicios de sesión guardados del dispositivo.
5. Lee las claves de los dispositivos en los propios dispositivos, como en [leer las claves de los
   dispositivos](#read-the-device-keys).
6. Instala las actualizaciones del cliente en el propio dispositivo.

## Configurar un túnel entre dispositivos {#set-up-a-tunnel-between-devices}

{{< anchor "set-up-a-door" "1-prepare-the-server-and-the-devices" >}}

Tienes que ser **administrador** en Procy. Introduces el túnel una sola vez, en Procy, y Procy lo configura en ambos
dispositivos. No hay nada que editar ni reiniciar en ellos.

Los ejemplos usan un dispositivo de entrada `warehouse-gateway` con la dirección `192.0.2.20`, máquinas de la LAN en
`192.0.2.0/28` y un dispositivo de salida `erp-gateway` que se ejecuta en la máquina de destino.

### 1. Actualizar ambos clientes {#1-update-both-clients}

[Actualiza el cliente](/docs/devices/client-pairing/#updating-clients) en ambos dispositivos a la versión 0.46.0 o
posterior. No hay nada que activar. Si no puedes actualizar un dispositivo, o su `rport.conf` desactiva los comandos o
las conexiones desde Procy, necesita [líneas en su `rport.conf`](#lines-in-rportconf); la página del túnel en Procy lo
indica.

### 2. Crear el túnel en Procy {#2-create-the-tunnel-in-procy}

{{< anchor "2-create-the-door-in-procy" >}}

Abre **Túneles**, elige **Nuevo túnel** y haz que empiece en una dirección de un dispositivo. Introduce:

* **Nombre**: de 1 a 100 caracteres.
* **Dispositivo de entrada**, **dirección** y **puerto**: una de las direcciones IP propias del dispositivo y un puerto
  libre, por ejemplo `192.0.2.20` y `11112`. Aquí no se aceptan nombres.
* **Orígenes permitidos**: al menos una dirección o red, por ejemplo `192.0.2.31` o `192.0.2.0/28`. Para un túnel que
  escucha en `127.0.0.1`, usa `127.0.0.1`. Se rechazan las redes más amplias que `/8` (IPv4) o `/32` (IPv6).
* **Dispositivo de salida**, **destino** y **puerto**: por ejemplo `127.0.0.1` y `11112`. Se admite un nombre de host
  como destino; el dispositivo de salida lo resuelve. Si el dispositivo de salida tiene una lista `tunnel_allowed` en su
  `rport.conf`, esta debe permitir el destino.

En la API y en `rport.conf`, la dirección y el puerto son un único valor, con las direcciones IPv6 entre corchetes: `[2001:db8::20]:11112`.

* **Camino de los datos**: a través del servidor de Procy, salvo que elijas otra cosa. Consulta [más abajo](#how-the-data-goes).

Los dispositivos reciben el túnel en pocos segundos. También puedes crearlo [a través de la API](#api).

Si muchos dispositivos necesitan el mismo túnel, configúralo una vez en un [perfil de
dispositivos](/docs/devices/device-profiles/#tunnels): Procy crea entonces uno para cada uno de sus dispositivos, también para
los que se añadan más tarde.

### 3. Dejar que el dispositivo de entrada escuche {#3-let-the-entry-device-listen}

{{< anchor "5-let-the-entry-device-listen" >}}

El sistema operativo del dispositivo de entrada todavía puede bloquear las máquinas de la LAN. Si puedes ejecutar
comandos en el dispositivo a través de Procy, puedes hacer este paso desde allí.

**Windows: abre el cortafuegos** en el dispositivo de entrada, solo para el puerto del túnel y las máquinas de la LAN. En PowerShell como administrador:

```powershell
New-NetFirewallRule -DisplayName 'Procy tunnel 11112' -Direction Inbound -Protocol TCP `
  -LocalPort 11112 -RemoteAddress 192.0.2.0/28 -Action Allow
```

**Linux:** si el dispositivo de entrada tiene cortafuegos, permite lo mismo en él.

**Linux con un puerto por debajo de 1024**, como el 515: el cliente no se ejecuta como root, así que systemd tiene que
permitirlo. Ejecuta `sudo systemctl edit rport` y añade:

```ini
[Service]
AmbientCapabilities=CAP_NET_BIND_SERVICE
```

Después reinicia el cliente: `sudo systemctl restart rport`. Windows no necesita este paso.

El dispositivo de salida no necesita ningún puerto abierto, y el servidor de Procy tampoco: los túneles entre
dispositivos también funcionan cuando tu organización tiene los [puertos
públicos](/docs/hosted/organizations/#public-ports) desactivados.

### 4. Comprobar el túnel {#4-check-the-tunnel}

{{< anchor "7-check-the-door" "7-check-the-tunnel" >}}

1. El estado del túnel en Procy es **listening** (escuchando). Si no lo es, consulta [estado](#status).
2. Conecta la máquina de la LAN a la dirección del dispositivo de entrada, aquí `192.0.2.20:11112`. Para probar solo el
   puerto desde una máquina Windows que esté entre los orígenes permitidos:

   ```powershell
   Test-NetConnection 192.0.2.20 -Port 11112
   ```

   Esto demuestra que el dispositivo de entrada responde, no que lo haga el destino.
3. Busca la conexión en la [actividad de túneles](/docs/remote-access/tunnel-activity/). `allowed` significa que el dispositivo de salida llegó al destino.

## Camino de los datos {#how-the-data-goes}

Los datos de un túnel pueden ir directamente del dispositivo de entrada al dispositivo de salida, sin el servidor de Procy en
medio. Suele ser más rápido, y no cuenta como tráfico de tu organización. Elígelo en el formulario del túnel:

| Opción | Qué hace |
| --- | --- |
| **A través del servidor de Procy** | Como siempre. Funciona en cualquier red que permita a los dispositivos llegar a Procy. |
| **Directamente si es posible** | Directamente donde las dos redes lo permiten; si no, a través del servidor de Procy. |
| **Solo directamente** | Nunca a través del servidor de Procy. Donde las redes no lo permiten, se rechazan las conexiones. |

Ambos dispositivos necesitan el cliente de Procy 0.52.0, y también el servidor si lo alojas tú. No se configura nada en los
dispositivos. La primera conexión tarda un poco más mientras los dos se encuentran: con **Directamente si es posible**, 4 segundos
como máximo, y después pasa por el servidor. Si no hubo vía directa, el siguiente intento es a los 2 minutos. Una conexión abierta
sigue por la vía en la que empezó; cuando una directa se interrumpe, la aplicación tiene que volver a conectarse.

La página del túnel y el **Mapa** muestran cuántas de las conexiones abiertas son directas. Lo que deben permitir las redes, y cómo
comprobarlo, está en [conexiones directas](/docs/devices/direct-connections/).

## Líneas en rport.conf {#lines-in-rportconf}

Sáltate esta sección cuando la página del túnel en Procy no pida nada en los dispositivos. Un dispositivo necesita unas
pocas líneas para cada uno de sus túneles cuando:

* su cliente es anterior a la 0.46.0 y no se puede actualizar;
* su `rport.conf` tiene `[remote-commands] enabled = false` o `[connections] accept_from_server = false`. En ese caso no
  recibe túneles entre dispositivos de Procy, salvo que añadas `from_server = true` en `[doors]`;
* su `rport.conf` solo permite determinados comandos, con valores propios de `allow`, `deny` u `order` en
  `[remote-commands]`, y los scripts están desactivados. Entonces se aplica lo mismo;
* quieres fijar sus túneles en el archivo, para que Procy no pueda cambiarlos. Añade `from_server = false` en `[doors]`:

  ```toml
  [doors]
    from_server = false
  ```

Un dispositivo así solo usa los túneles que están a la vez en sus líneas y en Procy. El otro dispositivo del túnel no
necesita líneas por ello. La página del túnel muestra, ya rellenas, las líneas de cada dispositivo que las necesita.

Cuando un cliente se actualiza a la 0.46.0 o posterior y recibe sus túneles de Procy, puedes dejar sus líneas donde
están. Entonces manda lo que dice Procy, con dos excepciones: `sources` en las líneas sigue dejando entrar solo a esas
máquinas, y los destinos de `[[doors.exit]]` siguen permitidos aunque `tunnel_allowed` los excluya.

### Leer las claves de los dispositivos {#read-the-device-keys}

{{< anchor "3-read-both-device-keys" >}}

Cada dispositivo tiene su propia clave. Las líneas de Procy ya contienen la huella digital de la clave del otro
dispositivo. Compárala con la que muestra el otro dispositivo, para no tener que fiarte del servidor en esto.

En Linux:

```shell
sudo rport --print-device-key -c /etc/rport/rport.conf
```

En Windows, en PowerShell como administrador:

```powershell
& 'C:\Program Files\rport\rport.exe' --print-device-key -c 'C:\Program Files\rport\rport.conf'
```

Muestra una línea que empieza por `SHA256:`. La clave del dispositivo de **salida** va en el archivo del dispositivo de
**entrada** (`exit_key`), y la clave del dispositivo de **entrada** en el archivo del dispositivo de **salida**
(`entry_keys`).

Si todas las líneas empiezan por `#` y la clave es `SHA256:…`, Procy todavía no conoce la clave del otro dispositivo.
Pon ahí la clave mostrada y quita el primer `#` de cada línea, o conecta una vez el otro dispositivo con un cliente
0.33.0 o posterior y vuelve a copiar las líneas.

### Añadir las líneas {#add-the-lines}

{{< anchor "4-add-the-lines-on-each-device" >}}

Edita `/etc/rport/rport.conf` en Linux. En Windows, abre el archivo desde PowerShell como administrador:

```powershell
notepad 'C:\Program Files\rport\rport.conf'
```

En el dispositivo de **entrada**, añade al final del archivo:

```toml
[[doors.entry]]
  # túnel Almacén a ERP, hacia el dispositivo de salida erp-gateway
  listen = '192.0.2.20:11112'
  target = '127.0.0.1:11112'
  exit_key = 'SHA256:<key of erp-gateway>'
  sources = ['192.0.2.0/28']
```

En el dispositivo de **salida**:

```toml
[[doors.exit]]
  # túnel Almacén a ERP, desde el dispositivo de entrada warehouse-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of warehouse-gateway>']
```

Las líneas bastan: activan los túneles entre dispositivos para este cliente. Añade debajo las líneas de los demás
túneles.

Un valor incorrecto en estas líneas no detiene el cliente. En ese caso funciona sin ningún túnel entre dispositivos, y
el estado del túnel y el registro del cliente indican el error.

#### Clientes de la versión 0.33.0 {#clients-of-version-0330}

Un cliente 0.33.0 solo usa las líneas si tienen esta sección encima:

```toml
[doors]
  enabled = true
```

**`[doors]` solo puede aparecer una vez en el archivo.** Con una segunda, el cliente no puede leer el archivo y no
arranca, y el dispositivo sigue desconectado hasta que corrijas el archivo en el dispositivo. Las versiones posteriores
siguen funcionando con la sección. En ellas, `enabled = false` desactiva todos los túneles entre dispositivos en este
dispositivo, tenga las líneas que tenga el archivo.

### Reiniciar el cliente {#restart-the-client}

{{< anchor "6-restart-both-clients" >}}

En Linux con systemd:

```shell
sudo systemctl restart rport
```

En Windows, en PowerShell como administrador:

```powershell
Restart-Service rport
```

## Estado {#status}

Se muestra el primero que se aplica, con un detalle que indica el dispositivo o el ajuste.

| Estado | Qué hacer |
| --- | --- |
| `listening` | Nada. El dispositivo de entrada escucha y el dispositivo de salida lo deja entrar. Procy no prueba el destino. |
| `degraded` | Un túnel con [varios dispositivos](#failover-several-entry-or-exit-devices) funciona, pero al menos uno de sus dispositivos no. El detalle, y el estado de cada dispositivo, indican cuál. |
| `disabled` | El túnel está desactivado en Procy. Actívalo. |
| `entry_offline`, `exit_offline` | El dispositivo no está conectado a Procy. Consulta [el cliente no arranca](#the-client-doesnt-start). |
| `entry_needs_update`, `exit_needs_update` | Actualiza el cliente de ese dispositivo a la 0.33.0 o posterior. Si el servidor se está actualizando, espera. |
| `entry_no_key`, `exit_no_key` | El cliente no puede usar su `device.key`. Su registro dice por qué, por ejemplo que otros usuarios pueden leer el archivo. |
| `entry_not_configured`, `exit_not_configured` | El dispositivo no recibe el túnel de Procy, y a su `rport.conf` le faltan [las líneas](#lines-in-rportconf), no coinciden o un valor está mal. O `tunnel_allowed` en el dispositivo de salida no permite el destino. El detalle indica cuál. Actualiza el cliente o corrige el archivo, y después reinicia el cliente. |
| `address_in_use` | Otro programa del dispositivo de entrada usa el puerto. Detenlo o elige otro puerto. Consulta más abajo. |
| `error` | El dispositivo de entrada no puede escuchar. El detalle indica el motivo. Consulta más abajo. |

`listening` con un detalle: `sources` en el dispositivo de entrada deja pasar a menos máquinas que el túnel.

Si el destino es un nombre de host, el estado no comprueba `tunnel_allowed`. Las conexiones que esa lista no permite fallan
con `not_configured`.

En un detalle, los ajustes se cuentan desde 0: `doors.exit[1]` es el segundo `[[doors.exit]]`.

Después de liberar un puerto que estaba en uso, el cliente vuelve a intentarlo en menos de 5 minutos, o al instante si
desactivas y vuelves a activar el túnel en Procy.

Detalles de `error`:

* `permission denied`: un [puerto por debajo de 1024](#3-let-the-entry-device-listen) en Linux.
* `cannot assign requested address`: el dispositivo de entrada no tiene esa dirección IP.
* `hasn't answered for this tunnel yet`: espera un momento y vuelve a mirar.
* `couldn't ask the node of the entry device`: el servidor se está actualizando, o quien lo administra tiene que revisar su registro.

### El cliente no arranca {#the-client-doesnt-start}

El cliente no puede leer su `rport.conf`, por ejemplo porque una sección como `[doors]` aparece dos veces. Indica la línea o el ajuste.

En Linux con systemd:

```shell
sudo journalctl -u rport -n 20
```

En Windows, inicia el cliente a mano en PowerShell como administrador. Muestra el error y termina:

```powershell
& 'C:\Program Files\rport\rport.exe' -c 'C:\Program Files\rport\rport.conf'
```

Si sigue ejecutándose, el archivo es correcto: detenlo con Ctrl+C y ejecuta `Start-Service rport`.

## Cuando una conexión falla {#when-a-connection-fails}

La máquina de la LAN solo ve que la conexión se cierra o se rechaza. El motivo está en la [actividad de
túneles](/docs/remote-access/tunnel-activity/), explicado con palabras, y en los registros de ambos clientes. La API
devuelve los valores de esta tabla.

| Qué ve la máquina de la LAN | Motivo en la actividad de túneles | Qué ocurrió |
| --- | --- | --- |
| Conexión rechazada | ninguna entrada | El dispositivo de entrada no está conectado a Procy, o el túnel está desactivado o sin configurar. |
| Conexión cerrada | `source not allowed` | La dirección no es un origen permitido. Estas entradas aparecen en aproximadamente un minuto, agrupadas. |
| Conexión cerrada | `exit_offline` | El dispositivo de salida no está conectado. |
| Conexión cerrada | `exit_needs_update` | El cliente de salida es demasiado antiguo, o el servidor se estaba actualizando. El estado del túnel dice cuál. |
| Conexión cerrada | `exit_not_ready` | El dispositivo de salida no recibe túneles de Procy y no tiene líneas para ellos, los tiene desactivados o no puede usar su clave. El estado del túnel dice cuál. |
| Conexión cerrada | `unreachable` | El destino rechazó la conexión o no respondió en 10 segundos. |
| Conexión cerrada | `wrong_key` | La clave del dispositivo de salida no es la que espera el dispositivo de entrada: la de `exit_key` en sus líneas, o la de Procy. |
| Conexión cerrada | `exit_unknown` | El dispositivo de entrada pidió un dispositivo de salida que el túnel no tiene (o ya no tiene). |
| Conexión cerrada | `not_configured` | El dispositivo de salida no deja que el dispositivo de entrada llegue a este destino: `tunnel_allowed` lo excluye, o un dispositivo con líneas no tiene ningún `[[doors.exit]]` con este destino y la clave del dispositivo de entrada. |
| Conexión cerrada | `no_direct_connection` | El túnel va [solo directamente](#how-the-data-goes) y las dos redes no lo permiten. Consulta [conexiones directas](/docs/devices/direct-connections/#what-the-network-must-allow). |
| Conexión cerrada | `door limit: …` | El túnel alcanzó un [límite](#limits). |
| Conexión cerrada | `the organization's transfer limit` | La organización alcanzó su [tope de transferencia](/docs/hosted/billing-and-usage/). |

**El estado es `listening`, pero se rechaza una máquina:** su dirección debe estar permitida en Procy **y**, si el
dispositivo de entrada tiene líneas, en su `sources`. El estado indica la diferencia cuando `sources` es la lista más
restrictiva.

## Cambiar, desactivar o eliminar un túnel {#change-turn-off-or-delete-a-tunnel}

{{< anchor "change-turn-off-or-delete-a-door" >}}

Los cambios en Procy surten efecto en pocos segundos, sin reiniciar:

* **Desactivar un túnel, eliminarlo o cambiar su dirección, su destino o sus dispositivos** termina sus conexiones
  abiertas.
* **Quitar un origen permitido** termina las conexiones de ese origen.
* **En un dispositivo con [líneas](#lines-in-rportconf)**, cambia también las líneas y reinicia su cliente: para otra
  dirección u otro destino, y para un origen permitido nuevo si las líneas tienen `sources`. Quita las líneas de un
  túnel eliminado.
* **En Windows**, cambia la regla del cortafuegos del dispositivo de entrada para otro puerto o un origen permitido
  nuevo.
* **Mover un dispositivo a otra organización** no es posible mientras lo use un túnel entre dispositivos. Elimina primero esos túneles,
  o saca el dispositivo del [perfil de dispositivos](/docs/devices/device-profiles/#tunnels) del que vienen.

Los cambios quedan en el registro de auditoría como `client.door`, con los valores antiguos y nuevos. Eliminar un
dispositivo de Procy elimina los túneles entre dispositivos de los que es el único dispositivo de entrada o el único
dispositivo de salida. De un túnel que tiene otros dispositivos con su mismo papel, solo se quita; si era el primero, el
siguiente ocupa su lugar. El cuadro de diálogo enumera ambos casos antes de que confirmes, y el registro de auditoría
recoge cada cambio.

Con `purge_disconnected_clients` activado, un dispositivo que es dispositivo de entrada o de salida de un túnel nunca se
purga por estar desconectado más tiempo que `keep_disconnected_clients`: permanece en la lista de dispositivos hasta que
lo eliminas. Mientras está desconectado tanto tiempo, no cuenta para el límite de dispositivos de una organización en un
clúster de Postgres, y cuando vuelve a conectarse se admite como un dispositivo nuevo: una organización que está en su
límite de dispositivos lo rechaza. Tenlo en cuenta con un dispositivo de salida de reserva que esté apagado mucho
tiempo: deja sitio para él por debajo del límite, o elimina los dispositivos que ya no uses.

Un túnel que viene de un [perfil de dispositivos](/docs/devices/device-profiles/#tunnels) lo indica en su página. Cámbialo o
quítalo en el perfil.

## Conmutación por error: varios dispositivos de entrada o de salida {#failover-several-entry-or-exit-devices}

{{< hint type=important >}}
**Las conexiones nuevas continúan, las abiertas se cortan.** Cuando falla un dispositivo de un túnel, las conexiones
abiertas a través de él terminan. La aplicación de la máquina de la LAN tiene que volver a conectarse; su nueva conexión
pasa por un dispositivo que funciona. Procy nunca envía un byte dos veces: una conexión que pasa a otro dispositivo de
salida todavía no ha enviado nada.
{{< /hint >}}

Un túnel puede tener hasta 8 dispositivos de entrada y hasta 8 dispositivos de salida. Requiere la versión 0.36.0 o
posterior del cliente en todos los dispositivos, y del servidor si lo alojas tú. Un dispositivo de entrada más antiguo
sigue funcionando, pero solo a través del primer dispositivo de salida: en ese caso el estado del túnel es `degraded` y
lo indica.

### Varios dispositivos de salida {#several-exit-devices}

El dispositivo de entrada prueba los dispositivos de salida en el orden del túnel. Pasa al siguiente cuando un
dispositivo de salida no está conectado, rechaza la conexión, no puede llegar al destino o no responde en 12 segundos.
Un dispositivo de salida que ha fallado se prueba el último durante un tiempo (de 5 segundos a un minuto), para que las
conexiones nuevas no lo esperen cada vez. Mientras un dispositivo de salida deja una conexión sin responder durante más
de 3 segundos, las conexiones nuevas prueban primero los demás.

Medido en una prueba: cuando el primer dispositivo de salida se detiene, o su destino rechaza la conexión, las
conexiones nuevas no lo notan. Cuando su destino o su conexión con Procy quedan en silencio, las conexiones que ya lo
esperan tardan unos 10 segundos más, y las nuevas pasan al siguiente dispositivo de salida al cabo de 3 segundos. En
ninguno de los dos casos falló ninguna conexión.

Cuando todos fallan, una conexión nueva espera mientras la caída es reciente: el dispositivo de entrada lo vuelve a
intentar durante un máximo de 30 segundos. Un dispositivo de salida que lleva caído más tiempo que `reconnect_grace` (30
segundos) recibe un intento por conexión, y después la conexión se cierra al instante, como sin conmutación por error.
Como máximo esperan a la vez tantas conexiones de un túnel como su límite de conexiones abiertas (100); las demás se
rechazan al instante, y la actividad las muestra como rechazadas.

Para sacar un dispositivo de salida de un túnel, quítalo en Procy. Los dispositivos de entrada dejan de usarlo al
instante, aunque sus líneas todavía tengan su clave; quita la clave de allí más adelante.

En los ejemplos siguientes, una aplicación antigua de la LAN llega a una base de datos en el puerto 5432 a través de dos
dispositivos de salida situados en la sede de la base de datos. Añade ambos dispositivos de salida al túnel en Procy;
no hace falta nada más.

Solo en los dispositivos con [líneas](#lines-in-rportconf), cada dispositivo de salida necesita el destino y las claves
de **todos** los dispositivos de entrada, y cada dispositivo de entrada enumera las claves de todos los dispositivos de
salida: `exit_key` para el primero, `exit_keys` para los demás. Las líneas que Procy muestra para cada dispositivo ya
las incluyen.

```toml
[[doors.entry]]
  listen    = '192.0.2.20:5432'
  target    = '127.0.0.1:5432'
  exit_key  = 'SHA256:…'                # el primer dispositivo de salida
  exit_keys = ['SHA256:…']              # los demás, en orden
  sources   = ['192.0.2.0/28']
```

### Varios dispositivos de entrada {#several-entry-devices}

Las máquinas de la LAN se conectan a una dirección. Algo en la sede debe mover esa dirección a un dispositivo de entrada
que funcione. Procy no mueve direcciones; le indica a la herramienta que lo hace si el dispositivo de entrada está
listo:

```shell
rport --doors-health -c /etc/rport/rport.conf
```

Muestra `ok` y termina con 0 cuando el cliente está en ejecución, conectado a Procy y escuchando en las direcciones de
sus túneles; si no, escribe el motivo en la salida de error estándar y termina con 1. Durante 10 segundos después de que
se cierre su conexión con Procy, sigue terminando con 0 mientras el cliente conserva las direcciones: cuando Procy se
reinicia, todos los dispositivos de entrada la pierden a la vez, y la dirección no debería moverse.

Cuando un túnel tiene varios dispositivos de entrada, cada cliente escucha en la dirección en cuanto pasa al
dispositivo. Si un dispositivo de entrada tiene algún túnel con una dirección compartida así, solo esos túneles cuentan
para la comprobación. En un dispositivo con [líneas](#lines-in-rportconf), la entrada lo indica con
`shared_address = true`:

```toml
[[doors.entry]]
  listen         = '192.0.2.20:5432'   # la dirección compartida
  target         = '127.0.0.1:5432'
  exit_key       = 'SHA256:…'
  shared_address = true
```

#### Linux: keepalived {#linux-keepalived}

En dos dispositivos de entrada Linux con [keepalived](https://www.keepalived.org/), en la misma red que las máquinas de
la LAN, usa el mismo `/etc/keepalived/keepalived.conf` en ambos:

```text
global_defs {
  enable_script_security
  script_user root
}

vrrp_script procy_tunnels {
  script "/usr/local/bin/rport --doors-health -c /etc/rport/rport.conf"
  interval 2
  fall 2
  rise 2
  weight -50
}

vrrp_instance procy {
  state BACKUP
  interface eth0
  virtual_router_id 51
  priority 100
  advert_int 1
  virtual_ipaddress {
    192.0.2.20/24
  }
  track_script {
    procy_tunnels
  }
}
```

Usa las rutas, la interfaz y un `virtual_router_id` libre de tu red. `rport --doors-health` lee el directorio de datos
del cliente del `rport.conf` que indica `-c`. keepalived solo ejecuta la comprobación si el programa `rport` pertenece a
root y nadie más puede modificarlo, como lo deja el instalador.

Cómo se comporta, según lo medido en una prueba con esta configuración:

* El dispositivo que tiene la dirección y deja de funcionar pierde su prioridad, y el otro toma la dirección: las
  conexiones nuevas fallan durante 6 a 10 segundos cuando el cliente se detiene, unos 4 segundos cuando todo el
  dispositivo se bloquea o se apaga, y unos 20 segundos cuando su conexión con Procy deja de responder sin cerrarse (15
  segundos para notarlo y después el traspaso).
* Cuando vuelve a funcionar, no recupera la dirección: ambos tienen la misma prioridad, así que la dirección solo se
  mueve cuando falla el dispositivo que la tiene. Las conexiones abiertas no se cortan una segunda vez.
* La excepción es un dispositivo que se congeló por completo y continúa más tarde, como una máquina virtual en pausa:
  todavía cree que tiene la dirección. Si su propia dirección IP es la mayor de las dos, recupera la dirección
  compartida, y las conexiones abiertas vuelven a terminar.
* Cuando solo se congela el cliente y el dispositivo sigue funcionando, las conexiones nuevas se quedan colgadas hasta
  20 segundos antes de que se mueva la dirección.
* Cuando ambos dispositivos pierden Procy a la vez, por ejemplo mientras Procy se reinicia, la comprobación sigue siendo
  correcta durante 10 segundos, así que la dirección se queda donde está. Mientras tanto, las conexiones nuevas esperan
  y después continúan (hasta unos 8 segundos en la prueba, sin que fallara ninguna). Si Procy no está disponible durante
  más tiempo, ambos pierden prioridad, y la dirección pasa al que vuelva primero; las conexiones que esperaban en el
  otro dispositivo fallan.

#### Windows {#windows}

Nada de esto requiere SSH en Windows. Elige una de estas opciones:

* **Dos pequeños dispositivos de entrada Linux** (bastan máquinas virtuales) con keepalived como se ha descrito, junto a
  las máquinas Windows. Los dispositivos de salida pueden ser Windows.
* **Un clúster de conmutación por error de Windows**: añade el cliente de Procy (servicio `rport`) como rol de *Servicio
  genérico*, con un *punto de acceso cliente* que tenga la dirección compartida. El clúster mueve la dirección e inicia
  el servicio en el otro nodo. Añade ambos nodos al túnel como dispositivos de entrada.
* **Una aplicación que admite dos destinos**: da a cada dispositivo de entrada su propia dirección y su propio túnel, e
  introduce ambas direcciones en la aplicación.

### Reinicios y actualizaciones de Procy {#restarts-and-updates-of-procy}

Un cliente conserva las direcciones de sus túneles durante 30 segundos después de perder su conexión con Procy. Mientras
tanto acepta conexiones nuevas y las atiende en cuanto vuelve a estar conectado; las conexiones abiertas en ese momento
terminan. Define `reconnect_grace` en `[doors]` (de `0s` a `5m`; `0s` deja de escuchar al instante, como antes).

El cliente no lee nada de una conexión que retiene, así que no nota si la aplicación la abandona mientras tanto: esa
conexión sigue ocupando uno de los puestos del túnel para conexiones en espera y, cuando el cliente vuelve a estar
conectado, se establece a través de un dispositivo de salida como las demás, de modo que el destino puede ver una
conexión que termina al instante sin datos.

En un dispositivo de entrada de un túnel con varios dispositivos de salida o una dirección compartida, una conexión con
Procy por la que no llega nada durante 15 segundos se cierra, y el cliente se vuelve a conectar. Cualquier dato cuenta,
así que un enlace ocupado y lento no se corta. Los demás dispositivos mantienen la temporización `keep_alive` propia del
cliente.

## Límites {#limits}

| Límite | Valor |
| --- | --- |
| Conexiones abiertas por túnel | 100 |
| Conexiones nuevas por túnel | 20 por segundo, hasta 100 a la vez |
| Túneles por dispositivo de entrada | 50 |
| Tiempo para establecer una conexión | 30 segundos |
| Tiempo de inactividad | sin límite |

Puedes [cambiarlos](/docs/self-hosting/fine-tuning-the-server/#tunnels-between-devices) en tu propio servidor, salvo el tiempo de inactividad.

* **Una conexión abierta termina cuando cualquiera de los dos dispositivos pierde su conexión con Procy**, por ejemplo
  cuando se reinicia un cliente. En Procy alojado, cuenta con que ocurra al menos una vez al día. La aplicación tiene
  que volver a conectarse. Con [conmutación por error](#failover-several-entry-or-exit-devices), su nueva conexión
  funciona al instante.
* Un túnel tiene como máximo 8 dispositivos de entrada y 8 dispositivos de salida.
* Los bytes cuentan como tráfico de túneles del dispositivo de entrada que recibió la conexión, una vez por conexión. Los de
  las conexiones [directas](#how-the-data-goes) no cuentan.

## API {#api}

En la API, un túnel entre dispositivos es una *door* (puerta). Los administradores las gestionan. Los usuarios con el
permiso `tunnels` ven aquellas a cuyos dispositivos tienen acceso, a todos ellos. Los ejemplos usan un [token de
API](/docs/api-and-cli/api-authentication/):

```bash
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'

curl -s -u "$CREDS" -X POST "$PROCY/doors" -H 'Content-Type: application/json' --data-raw '{
  "name": "Warehouse to ERP",
  "entry_client_id": "warehouse-gateway",
  "listen": "192.0.2.20:11112",
  "sources": ["192.0.2.0/28"],
  "exit_client_id": "erp-gateway",
  "target": "127.0.0.1:11112"
}'
```

`entry_client_id` y `exit_client_id` son los ID de los dispositivos, no sus nombres. La respuesta tiene el `id` del
túnel, las líneas `entry_config` y `exit_config` para los dispositivos que las necesitan, ambas huellas digitales, y
`status` con `status_detail`. En `devices`, `from_server` indica para cada dispositivo si Procy le configura el túnel:
`on`, `off` (su `rport.conf` no lo permite) o `needs_update` (su cliente es anterior a la 0.46.0).

* `GET /doors` las enumera; `filter[client_id]` limita la lista a un dispositivo. `GET /doors/{id}` devuelve una.
* `PUT /doors/{id}` reemplaza el túnel **completo**, así que envía todos los campos. `"enabled": false` lo desactiva; sin `enabled`, el túnel se activa.
* `path` indica [el camino de los datos](#how-the-data-goes): `relay` (el predeterminado), `direct_first` o `direct`. Si falta en
  un `PUT`, se queda como está. `open_direct` en la respuesta es cuántas de las conexiones abiertas son directas.
* `DELETE /doors/{id}` lo elimina.
* Para la [conmutación por error](#failover-several-entry-or-exit-devices), envía `entry_client_ids` y `exit_client_ids`
  con todos los dispositivos, en orden, en lugar de `entry_client_id` y `exit_client_id`. La respuesta tiene ambas
  listas y `devices`, el estado y las líneas de cada dispositivo. Un `PUT` sin las listas conserva los demás
  dispositivos, siempre que el primero se mantenga.

En un servidor que tiene los túneles entre dispositivos
[desactivados](/docs/self-hosting/fine-tuning-the-server/#tunnels-between-devices), estas rutas responden `404`.
