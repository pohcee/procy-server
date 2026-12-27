---
title: "Una aplicación a través de un túnel"
weight: 12
slug: tcp-tunnel
source_hash: 920143868859ff3254341fb024a5c63e91cc9180a95c4e74da52a4be3defcecb
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Los túneles entre dispositivos son nuevos. Prueba primero con datos inventados.
{{< /hint >}}

Este ejemplo conecta los terminales de un almacén con el servidor de una aplicación de gestión más antigua, un ERP,
situado en otra sede, a través de un [túnel entre dispositivos](/docs/remote-access/tunnels-between-devices/). Los
terminales solo reciben una nueva dirección para el servidor. Los mismos pasos sirven para cualquier aplicación que se
comunique con su servidor por TCP: un programa y su base de datos, una máquina y su controlador, una aplicación y su
servidor de licencias. Esta página explica a qué prestar atención con una aplicación así; la página general contiene los
pasos de configuración.

Un túnel transporta cualquier protocolo TCP sin modificarlo. Ni la aplicación ni su servidor necesitan saber nada de
Procy, y Procy no necesita conocer su protocolo.

Los servidores de Procy retransmiten este tráfico cifrado y no ven su contenido. Procy no cifra las otras dos partes del
recorrido: de los terminales al dispositivo de entrada, y del dispositivo de salida al servidor. Muchos protocolos
antiguos no van cifrados en esos tramos.

{{< hint type=important >}}
**Datos sensibles en Procy alojado:** revisa las normas que se aplican a tus datos antes de enviar ninguno.
{{< /hint >}}

## Dónde colocar los dos dispositivos {#where-to-put-the-two-devices}

* **Dispositivo de salida: el propio servidor de la aplicación**, con el destino `127.0.0.1:11112` (usa el puerto de tu
  servidor). Así, el tramo sin cifrar se queda en ese servidor.
* **Dispositivo de entrada: en el mismo switch o VLAN que los terminales.** Los terminales no ejecutan el cliente de
  Procy, así que lo hace un pequeño equipo junto a ellos.

## Cuántos túneles necesitas {#how-many-tunnels-you-need}

{{< anchor "how-many-doors-you-need" >}}

Un túnel va en un solo sentido: no se pueden abrir conexiones desde su destino de vuelta hacia las máquinas de la LAN.

| Qué hace la aplicación | Túneles |
| --- | --- |
| Los terminales abren todas las conexiones con el servidor | uno, de los terminales al servidor |
| El servidor también abre conexiones hacia el almacén, por ejemplo para imprimir etiquetas | dos: un segundo túnel lleva de vuelta |

Un protocolo que acuerda puertos nuevos mientras funciona y luego se conecta a ellos necesita un túnel para cada uno de
esos puertos. Muchas aplicaciones permiten fijar esos puertos en números concretos.

## Configurar el camino hacia el servidor {#set-up-the-way-to-the-server}

1. [Configura un túnel entre dispositivos](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices):

   | Ajuste | Ejemplo |
   | --- | --- |
   | Dispositivo de entrada, escucha en | `warehouse-gateway`, `192.0.2.20:11112` |
   | Orígenes permitidos | los terminales, `192.0.2.0/28` |
   | Dispositivo de salida | `erp-gateway` |
   | Destino | `127.0.0.1:11112` |

2. En los terminales, cambia el **host** del servidor a `192.0.2.20` y su **puerto** a `11112`. Todo lo demás, como los
   nombres de usuario y la configuración propia de la aplicación, pasa sin cambios.
3. En el servidor, comprueba si distingue a sus clientes por su dirección IP, por ejemplo en una lista de permitidos o
   en una licencia por dirección. Ahora ve la **dirección del dispositivo de salida** para todos los terminales, o
   `127.0.0.1` cuando el dispositivo de salida es el propio servidor. Cambia la configuración del servidor si hace
   falta. Varios terminales detrás de un mismo túnel tienen todos esta dirección, y solo se distinguen por lo que
   envían.
4. Ejecuta la prueba de conexión propia de la aplicación y después trabaja con datos inventados.

Para probar solo el puerto desde una máquina Windows que esté entre los orígenes permitidos:

```powershell
Test-NetConnection 192.0.2.20 -Port 11112
```

Esto demuestra que el dispositivo de entrada responde, no que lo haga el servidor. Busca la conexión en la [actividad de
túneles](/docs/remote-access/tunnel-activity/): `allowed` significa que el dispositivo de salida llegó al servidor.

## Añadir el camino de vuelta {#add-the-way-back}

Crea un segundo túnel en el sentido contrario, aquí para que el servidor imprima en una impresora de etiquetas del
almacén. Ahora el dispositivo de entrada es el que está junto al servidor:

| Ajuste | Ejemplo |
| --- | --- |
| Dispositivo de entrada, escucha en | `erp-gateway`, `127.0.0.1:11113` |
| Orígenes permitidos | `127.0.0.1` |
| Dispositivo de salida | `warehouse-gateway` |
| Destino | la impresora de etiquetas, `192.0.2.40:515` |

`127.0.0.1` es correcto cuando `erp-gateway` es el propio servidor. Si no, escucha en la dirección LAN de ese dispositivo y permite la dirección del servidor.

En el servidor, configura como host de la impresora `127.0.0.1` y como puerto `11113`. También aquí, Procy no cifra el
tramo del dispositivo de salida `warehouse-gateway` a la impresora.

Ahora cada dispositivo es el dispositivo de entrada de un túnel y el de salida del otro. Comprueba en Procy que los dos
túneles están en `listening`. Un dispositivo con un cliente más antiguo necesita [líneas en su
`rport.conf`](/docs/remote-access/tunnels-between-devices/#lines-in-rportconf) para ambos; las páginas de los túneles
las muestran.

## Qué esperar {#what-to-expect}

* **Una conexión abierta termina cuando uno de los dos dispositivos se vuelve a conectar a Procy.** En Procy alojado,
  cuenta con que ocurra al menos una vez al día. Que el trabajo interrumpido se vuelva a enviar depende de la
  aplicación, así que comprueba que se vuelve a conectar y que lo que envía llega completo.
* **Todavía no hay conmutación por error.** No hagas de un túnel la única vía para el trabajo urgente.
* **Un cortafuegos en el dispositivo de entrada** tiene que dejar entrar a los terminales, solo en el puerto del túnel.
  Consulta [Dejar que el dispositivo de entrada
  escuche](/docs/remote-access/tunnels-between-devices/#3-let-the-entry-device-listen). El dispositivo de salida no
  necesita ningún puerto abierto.
* **Un puerto por debajo de 1024 en un dispositivo de entrada Linux**, por ejemplo cuando los terminales solo pueden
  usar el puerto estándar del protocolo, requiere [un paso
  más](/docs/remote-access/tunnels-between-devices/#3-let-the-entry-device-listen). O deja que el túnel escuche en un
  puerto más alto: su puerto no tiene por qué ser el del servidor.

Cuando una conexión falla, consulta [cuando una conexión
falla](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails). Si la conexión aparece como `allowed` en
la [actividad de túneles](/docs/remote-access/tunnel-activity/) pero el servidor rechaza la aplicación, revisa la
configuración del servidor para la dirección del remitente.
