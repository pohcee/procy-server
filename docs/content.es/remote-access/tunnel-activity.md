---
title: "Actividad de túneles"
weight: 60
slug: tunnel-activity
source_hash: a28cd848a9c943a9fa6ad485c114a73aeaa7ba0e3e85d589d59921babbbe9f87
---
{{< toc >}}

Un túnel a un dispositivo es un puerto público en el servidor, protegido solo por su ACL (las direcciones autorizadas a
usarlo). La actividad de túneles muestra quién usó tus túneles: cada intento de conexión, desde qué dirección, a qué
dispositivo y túnel, si la ACL lo dejó pasar, cuánto duró y cuántos datos transportó, y qué servidor lo atendió. También
muestra las conexiones que las personas establecen a través de su inicio de sesión con
[`procy`](/docs/remote-access/connecting-with-procy/): quién las estableció y si iban cifradas hasta el dispositivo. Se
aplica a Procy alojado y a los servidores autoalojados.

## Qué se registra {#what-is-recorded}

El servidor que mantiene un túnel registra cada intento de usarlo:

* **Túneles TCP**: una entrada por conexión.
* **Túneles UDP**: una entrada por flujo, es decir, los datagramas de una dirección de origen. Un flujo termina tras 2 minutos sin datagramas.
* **Túneles a través del navegador** (RDP, VNC y HTTP a través del proxy de túneles): una entrada por conexión al proxy, con la dirección real del navegador.
* **Conexiones a través de procy** (`procy forward`, `procy connect` y los comandos basados en ellos): una entrada por
  conexión, con el protocolo `connect`, el nombre de usuario de la persona, sin puerto público y sin túnel.
* **Conexiones a través de [túneles entre dispositivos](/docs/remote-access/tunnels-between-devices/)** (beta): una
  entrada por conexión, con el protocolo `door`. El dispositivo es el dispositivo de entrada, `tunnel_id` es el id del
  túnel, `remote` indica el destino y el dispositivo de salida, y `source_ip` es la máquina de la red del dispositivo de
  entrada. `encryption` `device` significa cifrada desde el dispositivo de entrada hasta el dispositivo de salida.
* **Las [conexiones directas](/docs/devices/direct-connections/)** (beta) entre dispositivos y de `procy` son entradas como las
  demás, y la interfaz web muestra **Directo** en lugar del servidor. El servidor puso en contacto a los dos extremos, pero no
  transportó los datos, y los bytes no cuentan como tráfico de tu organización. Las conexiones desde páginas web a un programa
  de un dispositivo no se registran aquí.
* **Los intentos denegados** se agrupan: todos los intentos de una dirección en un túnel dentro de un minuto forman una
  entrada, con el número de intentos. Un escaneo de puertos no puede inundar el registro.

Cada entrada tiene:

| Campo | Significado |
| --- | --- |
| `id` | el id de la entrada |
| `client_id`, `client_name` | el dispositivo (`client_name` está vacío cuando no se conoce) |
| `tunnel_id`, `scheme`, `protocol` | el túnel, su servicio (ssh, rdp, ...) y `tcp`, `udp`, `proxy`, `connect` o `door` |
| `local_port`, `remote` | el puerto público del túnel en el servidor (0 para `connect` y `door`) y su destino en el lado del dispositivo |
| `username` | quién lo abrió a través de un inicio de sesión (`procy`, un terminal en el navegador, una unidad); vacío para un puerto público |
| `encryption` | `device`: cifrada hasta el dispositivo; `server`: legible en el servidor; vacío para un puerto público |
| `path` | `direct`: los datos fueron [directamente entre los dos extremos](/docs/devices/direct-connections/); vacío: a través del servidor |
| `node_id` | el servidor que la transportó (en un clúster) |
| `source_ip`, `source_port` | de dónde vino la conexión (el puerto es 0 para las denegaciones agrupadas) |
| `status`, `reason`, `attempts` | el resultado y, para una denegación o un fallo, el motivo |
| `started_at`, `ended_at` | cuándo empezó y cuándo terminó (`null` mientras está abierta) |
| `bytes_to_device`, `bytes_to_user` | lo que transportó en cada sentido; en las conexiones directas, según lo que indican los dos extremos |
| `state` | `active`, `closed` o `lost` |
| `source_familiar` | si desde esa dirección se inició sesión en tu organización recientemente |

### Resultados {#outcomes}

* `allowed`: la ACL dejó pasar la conexión. Puede seguir abierta.
* `denied`: la ACL del túnel rechazó la dirección. En un túnel entre dispositivos, la dirección no es un origen permitido, o se alcanzó un límite.
* `failed`: la conexión se permitió, pero el servidor no pudo llegar al destino del túnel a través del dispositivo. En
  un túnel entre dispositivos, consulta [cuando una conexión
  falla](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails).

### Estados {#states}

* `active`: la conexión está abierta, y el servidor que la mantiene lleva funcionando desde que empezó.
* `closed`: la conexión terminó. Los intentos denegados y fallidos siempre están cerrados: no mantienen nada abierto.
* `lost`: nunca se informó del final de la conexión, y el servidor que la mantenía se reinició o desapareció desde
  entonces. En ese momento la conexión se cortó.

### Por qué terminó una conexión {#why-a-connection-ended}

Una conexión que terminó el propio Procy, cuando estaba permitida y abierta, tiene un `reason`:

* `public_ports`, mostrado como **Cerrada: se restringieron los puertos públicos**: un administrador restringió los
  [puertos públicos](/docs/hosted/organizations/#public-ports) de la organización y el túnel dejó de estar permitido. El
  túnel se cerró con todas sus conexiones.
* `acl_changed`, mostrado como **Terminada: ya no está en la lista de IP del túnel**: se cambió la lista de IP del túnel
  y ya no permite la dirección de la conexión. Las conexiones desde direcciones que siguen en la lista continúan.

### Orígenes conocidos {#familiar-sources}

Una dirección es **conocida** cuando alguien inició sesión desde ella en la API o la interfaz web de tu organización en
los últimos 30 días. Una conexión desde una dirección desconocida no es incorrecta por sí misma (por ejemplo, un
administrador de dispositivos que trabaja desde una red nueva), pero merece un vistazo, sobre todo cuando el túnel no
tiene ACL. Los servidores autoalojados sin Postgres no pueden saberlo, e indican `null`.

### Persona y cifrado {#person-and-encryption}

Una conexión a través de `procy` hacia un dispositivo con un cliente de Procy reciente va cifrada desde el equipo de la
persona hasta el dispositivo, y tiene `encryption` `device`. La interfaz web la muestra como **Cifrado hasta el
dispositivo**. Una conexión hacia un dispositivo con un cliente más antiguo, un terminal en el navegador o una unidad
tiene `encryption` `server`, mostrado como **Legible en el servidor**. Las conexiones a un puerto público no tienen
definido ninguno de los dos campos. Los servidores anteriores a esta versión no envían los dos campos; sus entradas se
ven como antes.

## Conservación {#retention}

Las entradas se conservan 30 días, como los eventos de conexión de los dispositivos, y después se eliminan.

## Privacidad {#privacy}

Solo se registran direcciones, puertos, nombres de usuario, recuentos y tiempos. No se lee ni se guarda nada de lo que pasa por un túnel.

## En la interfaz web {#in-the-web-interface}

Los usuarios con el permiso de **registro de auditoría** encuentran **Actividad de túneles** en el menú, en **Túneles**. Muestra las últimas 24 horas (conexiones, intentos denegados, fallos, conexiones activas ahora y
orígenes desconocidos), las conexiones por servidor y la lista de conexiones con filtros por dispositivo, túnel,
resultado, estado, servidor, origen y persona. Una conexión a través de `procy` muestra la persona en lugar del puerto
público, y si iba cifrada hasta el dispositivo. Los orígenes desconocidos y las denegaciones se destacan.

La página **Túneles** y la lista de túneles de cada dispositivo marcan los túneles sin ACL como **Abierto a cualquier
dirección**. Asigna una ACL a esos túneles (consulta [gestionar túneles](/docs/remote-access/managing-tunnels/)), salvo
que de verdad deban ser accesibles desde cualquier lugar.

## API {#api}

Ambas rutas requieren el permiso del registro de auditoría y devuelven solo las conexiones de tu organización.
`GET /api/v1/status` indica `"tunnel_activity": true` en sus `capabilities` allí donde el servidor las ofrece.

### Listar conexiones {#list-connections}

`GET /api/v1/tunnel-activity`, de la más reciente a la más antigua, acepta:

* `filter[client_id]`, `filter[tunnel_id]`, `filter[node_id]`, `filter[source_ip]`, `filter[username]`: coincidencias exactas;
* `filter[status]`: una lista separada por comas de `allowed`, `denied` y `failed`;
* `filter[state]`: `active`, `closed` o `lost`;
* `filter[since]`, `filter[until]`: horas en formato RFC 3339 (el inicio de la conexión);
* `page[limit]` (de forma predeterminada 50, como máximo 500) y `page[offset]`.

```bash
curl -s -u "$CREDS" "$PROCY/tunnel-activity?filter[status]=denied&page[limit]=20"
```

```json
{
  "data": [
    {
      "id": "8c1f...", "client_id": "a1b2c3", "client_name": "Office router", "tunnel_id": "1", "node_id": "node-1",
      "protocol": "tcp", "scheme": "ssh", "local_port": 20005, "remote": "127.0.0.1:22",
      "source_ip": "203.0.113.7", "source_port": 0, "status": "denied", "reason": "", "attempts": 12,
      "started_at": "2026-11-28T10:00:00Z", "ended_at": "2026-11-28T10:01:00Z", "state": "closed",
      "bytes_to_device": 0, "bytes_to_user": 0, "source_familiar": false, "username": "", "encryption": ""
    }
  ],
  "meta": {"count": 1}
}
```

### Resumen {#summary}

`GET /api/v1/tunnel-activity/summary?hours=24` (de 1 a 720, de forma predeterminada 24) cuenta las conexiones que
empezaron en el periodo y las que están activas ahora:

```json
{
  "data": {
    "since": "2026-11-27T10:00:00Z", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1, "active": 2,
    "distinct_sources": 6, "unfamiliar_sources": 1,
    "by_node": [{"node_id": "node-1", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1}]
  }
}
```

`denied` cuenta entradas y `denied_attempts` los intentos que contienen. `unfamiliar_sources` cuenta las direcciones de
las conexiones permitidas que no eran conocidas (`null` donde el servidor no puede saberlo).

Los parámetros no válidos (un estado o resultado desconocido, una hora que no está en RFC 3339, un límite o un periodo
fuera de rango) se responden con `400 Bad Request`.

## Comprobaciones del operador {#operator-checks}

Los operadores de la plataforma de un clúster encuentran **Tunnel security** (seguridad de túneles) en la consola del
operador. Lee la actividad de todas las organizaciones: totales, por organización y por servidor, y dos comprobaciones
de aislamiento.

* **Orígenes entre organizaciones**: conexiones permitidas a los túneles de una organización desde una dirección que, en
  el periodo, inició sesión en otras organizaciones (o en la consola del operador) y nunca en esa organización. Puede
  ser inofensivo (un consultor que trabaja para varias organizaciones, una red de oficina compartida), pero así es como
  se vería que una organización usa el túnel de otra.
* **Túneles abiertos**: túneles sin ACL en dispositivos conectados. Cualquiera en internet que encuentre el puerto puede intentar usarlos.

**Public-port use** (uso de puertos públicos) enumera, por organización, los puertos públicos abiertos para túneles: con
qué frecuencia se abrió y se usó cada uno, y cuándo por última vez
(`GET /api/v1/operator/port-use?org=&since=&limit=&offset=`). Las organizaciones no lo ven.

La vista general del operador enumera las dos comprobaciones de aislamiento cuando no son cero. El detalle de un
servidor muestra sus conexiones de túneles recientes, y el detalle de una organización, su actividad de túneles.

La API del operador ofrece lo mismo:

* `GET /api/v1/operator/tunnel-activity` acepta `org`, `node`, `client_id`, `status` (una lista separada por comas),
  `state`, `source_ip`, `username`, `limit` (de forma predeterminada 50, como máximo 500) y `offset`. Cada entrada es
  como la anterior, con `org` y `org_name`.
* `GET /api/v1/operator/tunnel-activity/summary?days=7` (de 1 a 30): totales, organizaciones (con actividad o túneles
  abiertos), servidores, `cross_org_signals` y `open_tunnels`.
* `GET /api/v1/operator/tunnel-activity/cross-org?days=30` (de 1 a 30): una entrada por organización y dirección, con
  las conexiones, su primera y última hora, los túneles y dispositivos usados, y las otras organizaciones (`other_orgs`;
  los operadores aparecen como "Operators").
* `GET /api/v1/operator/tunnel-activity/open-tunnels`: los túneles abiertos con su organización, dispositivo, servidor, puerto público y destino.

Una dirección cuenta como de una organización cuando uno de sus miembros usó la API desde ella: una sesión de API (que
se conserva hasta que caduca) o un inicio de sesión correcto con contraseña u OIDC en el registro de auditoría de la
organización. Los inicios de sesión de los últimos 30 días cuentan incluso después de que su sesión haya desaparecido;
los tokens de API usados sin sesión no cuentan.

## Actualizar un clúster {#upgrading-a-cluster}

Los procesos de dispositivos registran su actividad de túneles a través de la función de base de datos
`ingest_tunnel_connections`. Ejecuta `rportd migrate --grant-to <application role> --grant-device-to <device role>`
después de instalar esta versión, como en cada versión, para que el rol de dispositivos pueda llamarla. Un proceso de
dispositivos cuyo rol no tenga el permiso igualmente arranca: registra una advertencia una vez y guarda su actividad de
túneles en su bandeja de salida hasta que se le conceda el permiso.

Un proceso de dispositivos de una versión anterior se niega a arrancar mientras su rol pueda ejecutar
`ingest_tunnel_connections` (no permite ninguna función SECURITY DEFINER que no conozca). Actualiza los procesos de
dispositivos antes de conceder el permiso y, para revertir uno, retíralo primero:
`REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>`.

Para revertir un proceso de dispositivos a una versión anterior a esta, retira primero el permiso, porque un proceso de
dispositivos se niega a arrancar cuando su rol puede ejecutar una función de base de datos que no conoce:

```sql
REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>;
```
