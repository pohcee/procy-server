---
title: "Ajuste fino del servidor"
weight: 110
slug: fine-tuning-the-server
source_hash: 53b0a1681366b3ea1fbebcdafc9800dcaa6c483b8cf106c96b6841eff9885bdc
---
{{< toc >}}

Ajustes de un servidor autoalojado: cuántos clientes se vuelven a conectar a la vez tras un reinicio (`max_concurrent_ssh_handshakes`), cuánto pueden permitir sus organizaciones en cuanto a [puertos públicos](#public-ports), y los [túneles entre dispositivos](#tunnels-between-devices).

## Reconexión de clientes {#reconnecting-clients}

Ajusta un servidor con muchos clientes para que todos se vuelvan a conectar rápidamente tras un reinicio. El ajuste es `max_concurrent_ssh_handshakes` en la sección `[server]` de `rportd.conf`.

### Qué hace {#what-it-does}

Cuando el servidor vuelve tras una caída, todos los clientes intentan volver a conectarse a la vez (la «estampida»). Cada conexión empieza con un handshake SSH, que consume tiempo de CPU. Si se ejecutan demasiados handshakes a la vez, todos se ralentizan, agotan su tiempo de espera y vuelven a empezar.

`max_concurrent_ssh_handshakes` limita cuántos handshakes se ejecutan a la vez; los demás esperan en una cola. El valor predeterminado es la mitad del número de núcleos de CPU (como mínimo 1). `rportd` registra una advertencia si lo defines por encima del doble del número de núcleos.

```text
[server]
  ## De forma predeterminada, la mitad del número de núcleos de CPU.
  #max_concurrent_ssh_handshakes = 4
```

### Preguntas {#questions}

#### ¿Puedo quitar el límite? {#can-i-remove-the-limit}

No. Sin un límite, el servidor se sobrecarga justo cuando más necesita sus recursos: durante las reconexiones masivas.

#### ¿Qué pasa si lo subo? {#what-happens-if-i-raise-it}

Se ejecutan más handshakes a la vez. Eso solo ayuda si el servidor tiene CPU suficiente para terminarlos antes de que los clientes agoten su tiempo de espera. En una máquina con 2 núcleos lentos, 100 handshakes compiten por el tiempo de CPU, todos agotan su tiempo de espera y ningún cliente llega a conectarse. En una máquina con 256 núcleos, 100 sería un valor conservador.

#### ¿Qué pasa si lo pongo demasiado bajo? {#what-happens-if-i-set-it-too-low}

Los clientes hacen cola y esperan más, y las esperas largas se convierten en tiempos de espera agotados en el lado del cliente. Los clientes reintentan con una espera creciente (hasta su `max_retry_interval`), así que cada tiempo de espera agotado retrasa el siguiente intento y se tarda más en que todos los clientes vuelvan.

#### ¿Cómo debo ajustarlo? {#how-should-i-tune-it}

* **Empieza con el valor predeterminado.** La CPU suele ser el límite, y la mitad del número de núcleos ha dado los resultados más estables.
* **Dimensiona el servidor** para el pico tras una caída: CPU, memoria y red.
* **Mide** el uso de CPU, el ancho de banda y cuánto se tarda en que vuelvan todos los clientes tras un reinicio, y ajusta en pasos pequeños.

### Otras recomendaciones {#further-recommendations}

* **Planifica las caídas.** Haz que los reinicios sean breves y evita las horas de más actividad.
* **Supervisa** la CPU, el ancho de banda y la proporción de conexiones correctas, sobre todo justo después de un reinicio.
* **Prueba** las avalanchas de reconexiones en un entorno de pruebas antes de cambiar el valor en producción.
* **Reparte la carga.** Con [varios nodos sobre Postgres](/docs/self-hosting/postgres/#run-several-nodes) y llamadas entre nodos, cualquier número de nodos acepta clientes, y el ajuste se aplica a cada uno.

## Puertos públicos {#public-ports}

Cada organización elige si tiene puertos públicos: **Desactivados**, **Con una lista de IP** o **Abiertos a todos** (consulta [organizaciones](/docs/hosted/organizations/#public-ports)). Un servidor con una sola organización, sobre SQLite, tiene el mismo ajuste en su página Organización. En `rportd.conf` defines lo máximo que puede elegir una organización y con qué empieza una nueva:

```toml
[public_ports]
  ## Lo máximo que puede elegir una organización: "open" (predeterminado), "list" u "off".
  #max = "open"
  ## Con qué empieza una organización nueva: "open" (predeterminado), "list" u "off". Como máximo, max.
  #new_organizations = "open"
```

* **`max`** limita lo que puede elegir una organización. Una organización obtiene lo menor entre su propia elección y `max`. Su propia elección se conserva, así que volver a subir `max` se la devuelve; hasta entonces, la página Organización indica que el servidor permite menos, y no se pueden elegir las opciones superiores. Una elección por encima de `max` se rechaza con `ERR_CODE_PUBLIC_PORTS_ABOVE_MAX`.
* **`new_organizations`** es con lo que empieza una organización cuando se crea: con `rportd org add`, el registro o la consola del operador, y la organización `default` de una base de datos SQLite nueva. Por ahora es `open`. `rportd` no arranca con un valor que no conoce, ni con `new_organizations` por encima de `max`.
* **Actualizar no cambia nada.** Todas las organizaciones que existían antes de que llegara este ajuste tienen Abiertos a todos, en SQLite y en Postgres, hasta que sus administradores lo cambien.
* **Bajar `max` cierra lo que ya no permite.** Al arrancar, después de que vuelvan sus dispositivos, cada servidor cierra los túneles que el ajuste de su organización y `max` ya no permiten, con sus conexiones abiertas. Los túneles propios de un dispositivo (`remotes`) y los túneles que recupera al volver a conectarse se comprueban al abrirse.

En un clúster, define el mismo `max` en todos los nodos: cada nodo comprueba los túneles de los dispositivos que mantiene. Un cambio en el ajuste de una organización llega a todos los nodos en segundos. Mientras un nodo ejecuta una versión anterior, bajar el ajuste se rechaza con `ERR_CODE_PUBLIC_PORTS_NODES_UPDATING` ("Try again when the update is finished."); subirlo funciona.

Si un nodo no puede leer el ajuste de una organización, por ejemplo mientras Postgres está caído, no abre ningún puerto público nuevo para ella (`ERR_CODE_PUBLIC_PORTS_UNKNOWN`) ni cierra ninguno abierto. Los dispositivos siguen conectándose.

## Túneles entre dispositivos {#tunnels-between-devices}

{{< anchor "local-doors" >}}

Los [túneles entre dispositivos](/docs/remote-access/tunnels-between-devices/) (beta, desde la versión 0.33.0) permiten que una máquina de una red llegue a un servicio situado detrás de otro dispositivo. Desde la versión 0.34.0 están activados; antes necesitaban `enabled = true`. `rportd.conf` los llama doors. Para desactivarlos, define esto y reinicia `rportd`:

```toml
[doors]
  enabled = false
```

Los demás ajustes son sus límites. Estos son los valores predeterminados:

```toml
[doors]
  ## Cuántas conexiones puede tener abiertas a la vez un túnel
  #max_connections = 100
  ## Cuántas conexiones nuevas acepta un túnel por segundo, y en una ráfaga
  #new_per_second = 20
  #burst = 100
  ## Cuántos túneles puede tener un dispositivo de entrada
  #max_per_client = 50
  ## El tiempo máximo para establecer una conexión
  #setup_timeout = '30s'
```

* Todos deben ser mayores que 0. Con `enabled = true` en el archivo, `rportd` no arranca en caso contrario. Sin él, los túneles entre dispositivos quedan entonces desactivados, y el registro indica el motivo.
* Los límites se aplican a cada túnel, no al servidor entero.
* Estar activados no abre nada por sí solo. Un administrador debe crear cada túnel, y además debe figurar en el `rport.conf` de sus dos dispositivos.
* Los túneles entre dispositivos no usan ningún puerto en el servidor.
* Desactivados, el servidor rechaza sus conexiones y la API `/doors` responde `404`. Los túneles que creaste se conservan.

En un clúster, usa los mismos ajustes en todos los nodos.
