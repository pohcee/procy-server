---
title: "Etiquetas y rótulos de los dispositivos"
weight: 40
slug: attributes
source_hash: bc1548440a0db43a45b53070c983a003550cd85e9b8a78477580df53f636cd19
---
{{< toc >}}

Las etiquetas y los rótulos describen tus dispositivos para que puedas encontrarlos, filtrarlos y agruparlos. Esta página muestra cómo definirlos en la
interfaz web, en el dispositivo y a través de la API. Se aplica a Procy alojado y a los servidores autoalojados.

- Las **etiquetas** son palabras sueltas: `["win", "server", "vm"]`.
- Los **rótulos** son pares clave-valor: `{"country": "France", "city": "Lille", "datacenter": "OVH"}`.

Procy guarda las etiquetas y los rótulos de un dispositivo en el servidor. El archivo de atributos de un dispositivo nuevo los define la primera vez que se conecta;
a partir de ahí los cambias en el sitio web o a través de la API, esté el dispositivo en línea o no. Úsalos en las reglas de los
[grupos de dispositivos](/docs/devices/client-groups/), por ejemplo para dar a un equipo acceso a todos los dispositivos con la etiqueta
`workstation`. Consulta [Quién puede acceder a un dispositivo](/docs/devices/who-can-reach-a-device/).

## En la interfaz web {#in-the-web-interface}

Abre el dispositivo, ve a la pestaña **Inventario** y elige **Editar** en la tarjeta **Etiquetas y rótulos**. Ahí puedes añadir, cambiar
y quitar etiquetas y rótulos, también mientras el dispositivo está sin conexión.

El cambio surte efecto de inmediato, por ejemplo en los grupos de dispositivos en los que está el dispositivo. Cuando el dispositivo está en línea, Procy
también escribe el cambio en su archivo de atributos. Esto se hace en la medida de lo posible: si falla, el cambio en el servidor se mantiene.

## En el dispositivo {#on-the-device}

El archivo de atributos de un dispositivo nuevo define sus primeras etiquetas y rótulos. Es un archivo JSON indicado con `attributes_file_path`
en la sección `[client]` de `rport.conf`. El instalador usa `/var/lib/rport/client_attributes.json` en Linux y
`C:\Program Files\rport\client_attributes.json` en Windows, y escribe la ciudad y el país del dispositivo como rótulos cuando
puede averiguarlos.

```toml
[client]
  attributes_file_path = "/var/lib/rport/client_attributes.json"
```

```json
{
  "tags": ["win", "server", "vm"],
  "labels": {
    "country": "France",
    "city": "Lille",
    "datacenter": "OVH"
  }
}
```

Sin archivo de atributos puedes definir las primeras etiquetas, pero no rótulos, con `tags = ['win', 'server']` en la sección `[client]`
de `rport.conf`. `attributes_file_path` tiene prioridad cuando se definen ambos.

{{< hint type=important title="Solo en la primera conexión" >}}
Procy lee las etiquetas y los rótulos que informa un dispositivo solo la primera vez que lo ve. Después, editar el
archivo de atributos o `tags =` en el dispositivo no los cambia, tampoco tras un reinicio. Cámbialos en el sitio web o
a través de la API. Como el dispositivo no puede cambiarlos, es seguro usar etiquetas y rótulos en grupos de dispositivos que dan acceso
o que [requieren aprobación](/docs/remote-access/access-requests/).
{{< /hint >}}

Un dispositivo que se elimina en el servidor y vuelve a conectarse cuenta como nuevo: su archivo vuelve a definir sus etiquetas y rótulos. Procy
mantiene el archivo cerca de los valores del servidor escribiendo en él los cambios mientras el dispositivo está en línea.

## A través de la API {#through-the-api}

Envía las nuevas etiquetas y rótulos completos a `PUT /api/v1/clients/{client_id}/attributes`. No se admiten actualizaciones
parciales:

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/clients/web-01/attributes \
  -H 'Content-Type: application/json' \
  --data-raw '{"tags": ["linux", "web"], "labels": {"city": "Lille"}}'
```

`GET /api/v1/clients/{client_id}/attributes` los devuelve. Ambos funcionan esté el dispositivo en línea o no. El servidor
guarda el cambio y luego lo envía al dispositivo si está conectado.

## Filtrado {#filtering}

Filtra la lista de dispositivos por etiquetas y rótulos con `filter[tags]` y `filter[labels]`. Los rótulos se comparan como
`key: value`. `*` funciona como comodín:

```text
GET /api/v1/clients?filter[tags]=server
GET /api/v1/clients?filter[tags]=ser*
GET /api/v1/clients?filter[tags]=and(Linux,Datacenter 4)
GET /api/v1/clients?filter[labels]=city: Cologne
GET /api/v1/clients?filter[labels]=*: Cologne
```

Codifica los espacios en la URL como `%20`. `GET /api/v1/client-tags` enumera todas las etiquetas con los dispositivos que las tienen. Consulta la
[referencia de la API](/docs/api/) para ver todos los filtros.
