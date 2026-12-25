---
title: "Túneles bajo demanda"
weight: 20
slug: on-demand-tunnels
source_hash: 1feeebd4cc87b42d984cfe49fba34134f5d6378566bb04cf905243437ee89c60
---
{{< toc >}}

Procy abre [túneles a un dispositivo](/docs/remote-access/managing-tunnels/) solo cuando pides uno y los cierra cuando
están inactivos. Esta página explica cómo funciona y qué necesita para ello un servidor autoalojado. En Procy alojado
funciona desde el primer momento: instala el cliente y [crea un túnel](/docs/remote-access/managing-tunnels/).

![Túneles bajo demanda: el cliente se conecta hacia fuera y espera; pides un túnel a través de la API; el servidor abre
un puerto y se lo comunica al cliente por la conexión existente; te conectas a ese puerto y llegas al puerto 22 del
cliente](/docs/images/procy-on-demand-tunnel.svg)

## Cómo funciona {#how-it-works}

1. El cliente se conecta hacia fuera con el servidor y mantiene abierta esa única conexión. Todavía no hay ningún puerto
   abierto para él en el servidor, ni nada abierto en la red del cliente.
2. Pides un túnel en la interfaz web o a través de la API.
3. El servidor abre un puerto de su rango de túneles y le indica al cliente, por la conexión existente, a qué puerto del
   dispositivo (o de un host al que el dispositivo puede llegar) debe reenviar.
4. Te conectas al puerto del servidor. Solo pasan las direcciones de la lista de acceso del túnel.
5. Cuando el túnel ha estado inactivo durante su tiempo de espera (5 minutos de forma predeterminada), o termina su
   duración fija, el servidor lo cierra y el puerto vuelve a quedar libre.

En comparación con los túneles que el cliente abre al arrancar (`remotes` en `rport.conf`), los túneles bajo demanda no
dejan nada expuesto mientras nadie trabaja en un dispositivo, y eliges cada vez quién puede conectarse.

Cada túnel a un dispositivo es un puerto público, por lo que sigue la configuración de [puertos
públicos](/docs/remote-access/managing-tunnels/#public-ports-in-your-organization) de tu organización. Con los puertos
desactivados, el servidor no abre ninguno y responde `ERR_CODE_PUBLIC_PORTS_OFF`. Si se exige una lista de IP, cada
túnel necesita una lista, y ninguna entrada puede ser más amplia que /8 en IPv4 o /32 en IPv6
(`ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED`, `ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE`). Al cambiar la lista de un túnel se
cierran las conexiones abiertas desde direcciones que ya no permite.
[`procy forward`](/docs/remote-access/connecting-with-procy/) llega a los puertos TCP de un dispositivo sin un puerto
público; UDP necesita uno.

## Qué necesita un servidor autoalojado {#what-a-self-hosted-server-needs}

**Solo autoalojado.**

* **La API.** Los túneles se piden a través de la API, por lo que `[api] address` debe estar definido en `rportd.conf`
  (la interfaz web usa la misma API). Consulta el [inicio rápido](/docs/self-hosting/quick-start/) y [la interfaz
  web](/docs/self-hosting/web-ui/).
* **Un rango de puertos de túneles** en el que se pueda llegar a los clientes desde donde trabajas. `used_ports` en
  `[server]` define el rango (de forma predeterminada `20000-30000`), y `excluded_ports` quita puertos de él (de forma
  predeterminada `1-1024`). Abre ese rango en el cortafuegos del servidor para las direcciones desde las que te
  conectas.
* **Un host de túneles**, si la API está detrás de un proxy inverso que no puede pasar TCP sin procesar. Define en
  `[server] tunnel_host` un nombre que llegue directamente a `rportd`; los enlaces y los comandos de conexión de los
  túneles lo usarán entonces.

```toml
[server]
  used_ports = ['20000-30000']
  excluded_ports = ['1-1024']
  #tunnel_host = "tunnels.procy.example.com"
```

Comprueba el servidor con `curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/status | jq`. La respuesta tiene
un objeto `capabilities` que enumera las funciones que ofrece este servidor, por ejemplo `"port_tunnels": true` y
`"http_proxy_tunnels": false`. La interfaz web oculta lo que no está disponible.

## Conectar un cliente sin túnel {#connect-a-client-without-a-tunnel}

Un cliente instalado con el instalador de Procy se conecta sin túneles y espera. Si configuras un cliente a mano, deja
`remotes` sin definir en `rport.conf`, o inícialo sin argumento de túnel:

```shell
rport --auth client1:<CLIENT_PASSWORD> --fingerprint <FINGERPRINT> procy.example.com:8080
```

El cliente aparece como conectado, sin túneles. Abre uno cuando lo necesites, como se describe en [gestionar túneles](/docs/remote-access/managing-tunnels/).

## Ejecutar la API en un puerto privilegiado {#running-the-api-on-a-privileged-port}

**Solo autoalojado.** `rportd` se ejecuta con un usuario sin privilegios, y conviene que siga así. Los usuarios sin
privilegios no pueden abrir puertos por debajo de 1024, pero puedes dar al binario `rportd` la capacidad de hacerlo:

```shell
sudo setcap CAP_NET_BIND_SERVICE=+eip /usr/local/bin/rportd
```

Ahora puedes usar `0.0.0.0:443` como dirección de la API. Vuelve a ejecutar el comando cada vez que cambie el binario
`rportd`, por ejemplo después de cada actualización.
