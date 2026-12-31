---
title: "Ajuste fino del servidor"
weight: 110
slug: fine-tuning-the-server
source_hash: 206e4e39099d0489a783f5d95ddea898e4f5030d3c42a496ef00332037e96784
---
{{< toc >}}

Ajustes de un servidor autoalojado: cuántos clientes se vuelven a conectar a la vez tras un reinicio
(`max_concurrent_ssh_handshakes`), cuánto pueden permitir sus organizaciones en cuanto a [puertos
públicos](#public-ports), los [túneles entre dispositivos](#tunnels-between-devices) y el [almacenamiento en la
nube](#cloud-storage).

## Reconexión de clientes {#reconnecting-clients}

Ajusta un servidor con muchos clientes para que todos se vuelvan a conectar rápidamente tras un reinicio. El ajuste es
`max_concurrent_ssh_handshakes` en la sección `[server]` de `rportd.conf`.

### Qué hace {#what-it-does}

Cuando el servidor vuelve tras una caída, todos los clientes intentan volver a conectarse a la vez (la «estampida»).
Cada conexión empieza con un handshake SSH, que consume tiempo de CPU. Si se ejecutan demasiados handshakes a la vez,
todos se ralentizan, agotan su tiempo de espera y vuelven a empezar.

`max_concurrent_ssh_handshakes` limita cuántos handshakes se ejecutan a la vez; los demás esperan en una cola. El valor
predeterminado es la mitad del número de núcleos de CPU (como mínimo 1). `rportd` registra una advertencia si lo defines
por encima del doble del número de núcleos.

```text
[server]
  ## De forma predeterminada, la mitad del número de núcleos de CPU.
  #max_concurrent_ssh_handshakes = 4
```

### Preguntas {#questions}

#### ¿Puedo quitar el límite? {#can-i-remove-the-limit}

No. Sin un límite, el servidor se sobrecarga justo cuando más necesita sus recursos: durante las reconexiones masivas.

#### ¿Qué pasa si lo subo? {#what-happens-if-i-raise-it}

Se ejecutan más handshakes a la vez. Eso solo ayuda si el servidor tiene CPU suficiente para terminarlos antes de que
los clientes agoten su tiempo de espera. En una máquina con 2 núcleos lentos, 100 handshakes compiten por el tiempo de
CPU, todos agotan su tiempo de espera y ningún cliente llega a conectarse. En una máquina con 256 núcleos, 100 sería un
valor conservador.

#### ¿Qué pasa si lo pongo demasiado bajo? {#what-happens-if-i-set-it-too-low}

Los clientes hacen cola y esperan más, y las esperas largas se convierten en tiempos de espera agotados en el lado del
cliente. Los clientes reintentan con una espera creciente (hasta su `max_retry_interval`), así que cada tiempo de espera
agotado retrasa el siguiente intento y se tarda más en que todos los clientes vuelvan.

#### ¿Cómo debo ajustarlo? {#how-should-i-tune-it}

* **Empieza con el valor predeterminado.** La CPU suele ser el límite, y la mitad del número de núcleos ha dado los resultados más estables.
* **Dimensiona el servidor** para el pico tras una caída: CPU, memoria y red.
* **Mide** el uso de CPU, el ancho de banda y cuánto se tarda en que vuelvan todos los clientes tras un reinicio, y ajusta en pasos pequeños.

### Otras recomendaciones {#further-recommendations}

* **Planifica las caídas.** Haz que los reinicios sean breves y evita las horas de más actividad.
* **Supervisa** la CPU, el ancho de banda y la proporción de conexiones correctas, sobre todo justo después de un reinicio.
* **Prueba** las avalanchas de reconexiones en un entorno de pruebas antes de cambiar el valor en producción.
* **Reparte la carga.** Con [varios nodos sobre Postgres](/docs/self-hosting/postgres/#run-several-nodes) y llamadas
  entre nodos, cualquier número de nodos acepta clientes, y el ajuste se aplica a cada uno.

## Puertos públicos {#public-ports}

Cada organización elige si tiene puertos públicos: **Desactivados**, **Con una lista de IP** o **Abiertos a todos**
(consulta [organizaciones](/docs/hosted/organizations/#public-ports)). Un servidor con una sola organización, sobre
SQLite, tiene el mismo ajuste en su página Organización. En `rportd.conf` defines lo máximo que puede elegir una
organización y con qué empieza una nueva:

```toml
[public_ports]
  ## Lo máximo que puede elegir una organización: "open" (predeterminado), "list" u "off".
  #max = "open"
  ## Con qué empieza una organización nueva: "open" (predeterminado), "list" u "off". Como máximo, max.
  #new_organizations = "open"
```

* **`max`** limita lo que puede elegir una organización. Una organización obtiene lo menor entre su propia elección y
  `max`. Su propia elección se conserva, así que volver a subir `max` se la devuelve; hasta entonces, la página
  Organización indica que el servidor permite menos, y no se pueden elegir las opciones superiores. Una elección por
  encima de `max` se rechaza con `ERR_CODE_PUBLIC_PORTS_ABOVE_MAX`.
* **`new_organizations`** es con lo que empieza una organización cuando se crea: con `rportd org add`, el registro o la
  consola del operador, y la organización `default` de una base de datos SQLite nueva. Por ahora es `open`. `rportd` no
  arranca con un valor que no conoce, ni con `new_organizations` por encima de `max`.
* **Actualizar no cambia nada.** Todas las organizaciones que existían antes de que llegara este ajuste tienen Abiertos
  a todos, en SQLite y en Postgres, hasta que sus administradores lo cambien.
* **Bajar `max` cierra lo que ya no permite.** Al arrancar, después de que vuelvan sus dispositivos, cada servidor
  cierra los túneles que el ajuste de su organización y `max` ya no permiten, con sus conexiones abiertas. Los túneles
  propios de un dispositivo (`remotes`) y los túneles que recupera al volver a conectarse se comprueban al abrirse.

En un clúster, define el mismo `max` en todos los nodos: cada nodo comprueba los túneles de los dispositivos que
mantiene. Un cambio en el ajuste de una organización llega a todos los nodos en segundos. Mientras un nodo ejecuta una
versión anterior, bajar el ajuste se rechaza con `ERR_CODE_PUBLIC_PORTS_NODES_UPDATING` ("Try again when the update is
finished."); subirlo funciona.

Si un nodo no puede leer el ajuste de una organización, por ejemplo mientras Postgres está caído, no abre ningún puerto
público nuevo para ella (`ERR_CODE_PUBLIC_PORTS_UNKNOWN`) ni cierra ninguno abierto. Los dispositivos siguen
conectándose.

## Túneles entre dispositivos {#tunnels-between-devices}

{{< anchor "local-doors" >}}

Los [túneles entre dispositivos](/docs/remote-access/tunnels-between-devices/) (beta, desde la versión 0.33.0) permiten
que una máquina de una red llegue a un servicio situado detrás de otro dispositivo. Desde la versión 0.34.0 están
activados; antes necesitaban `enabled = true`. `rportd.conf` los llama doors. Para desactivarlos, define esto y reinicia
`rportd`:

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

* Todos deben ser mayores que 0. Con `enabled = true` en el archivo, `rportd` no arranca en caso contrario. Sin él, los
  túneles entre dispositivos quedan entonces desactivados, y el registro indica el motivo.
* Los límites se aplican a cada túnel, no al servidor entero.
* Estar activados no abre nada por sí solo. Un administrador debe crear cada túnel.
* Los túneles entre dispositivos no usan ningún puerto en el servidor.
* Desactivados, el servidor rechaza sus conexiones y la API `/doors` responde `404`. Los túneles que creaste se conservan.

En un clúster, usa los mismos ajustes en todos los nodos.

## Conexiones directas {#direct-connections}

Para las [conexiones directas](/docs/devices/direct-connections/) (desde la versión 0.52.0), indica servidores STUN en `[direct]`;
este servidor puede ser uno de ellos. Consulta [en tu propio servidor](/docs/devices/direct-connections/#on-your-own-server).

## Almacenamiento en la nube {#cloud-storage}

El [almacenamiento en la nube](/docs/remote-access/cloud-storage/) (beta, desde la versión 0.44.0) está activado por
defecto. El contenido de los archivos va directamente entre los dispositivos y Google; el servidor guarda los ajustes,
envía a cada dispositivo tokens de corta duración y muestra lo que informan los dispositivos. `rportd.conf` llama a la
sección `[cloud_storage]`, porque `[storage]` es donde el servidor guarda sus propios datos. Para desactivarlo, define
esto y reinicia `rportd`:

```toml
[cloud_storage]
  enabled = false
```

Los demás ajustes, con sus valores predeterminados:

```toml
[cloud_storage]
  ## El tiempo máximo que un dispositivo puede usar un token antes de tener que pedir uno nuevo: de 10 minutos a 1 hora
  #token_lifetime = '1h'
  ## Cada cuánto se vuelven a enviar sus ajustes, con tokens nuevos, a cada dispositivo con copias o unidades en la nube.
  ## Debe ser menor que token_lifetime.
  #push_interval = '30m'
  ## Cuánto tiempo se conserva el último estado de una copia o unidad en la nube de la que no se ha sabido nada
  #status_retention = '720h'
```

* **Desactivado**, la API `/storage` y `/clients/{id}/storage` responde `404`, los dispositivos no reciben nada y el
  sitio web oculta el almacenamiento en la nube. Las ubicaciones, las copias y las unidades se conservan. Los
  dispositivos de la 0.44 detienen todas sus copias y unidades en la nube cuando se conectan al servidor reiniciado,
  también las que usan el acceso propio del dispositivo a Google. No se elimina nada: los dispositivos conservan los
  índices de las copias y las cachés de las unidades, y vuelven a empezar cuando se activa de nuevo.
* **Acceso saliente.** Para las ubicaciones de almacenamiento con una clave de cuenta de servicio, el servidor inicia
  sesión en `oauth2.googleapis.com` y limita cada token en `sts.googleapis.com`. **Comprobar acceso** también se conecta
  a `storage.googleapis.com`. Para los tokens de las personas del [almacenamiento
  compartido](/docs/remote-access/shared-storage/), también se conecta a `iamcredentials.googleapis.com`. Todo por TCP
  443; el servidor usa la variable de entorno `HTTPS_PROXY` si está definida. Las ubicaciones con el acceso propio del
  dispositivo no necesitan nada de esto.
* **El almacén seguro.** Las claves se guardan en el [almacén seguro](/docs/automation/vault/) de la organización. Debe
  estar desbloqueado para añadir o reemplazar una clave, y para crear tokens.
* **Postgres.** `rportd migrate` añade las tablas del almacenamiento en la nube (migración 2600) y concede al rol de
  dispositivos las dos funciones con las que los procesos de dispositivos guardan lo que informan los dispositivos.
  Hasta que se conceden, los procesos de dispositivos no guardan ningún estado, y los dispositivos reciben sus ajustes
  solo de los procesos de API. Los nodos de la 0.43 junto a los de la 0.44 no necesitan nada, y la 0.43 funciona sobre
  la base de datos de la 0.44 (los dispositivos que se conectan a la 0.43 detienen sus copias y unidades en la nube,
  como cuando el almacenamiento en la nube está desactivado). Consulta
  [Postgres](/docs/self-hosting/postgres/#upgrades).
* **Un clúster.** Usa los mismos ajustes `[cloud_storage]` en todos los nodos. Solo los procesos de API, que tienen el
  almacén seguro, crean tokens; los procesos de dispositivos los transmiten sellados y no pueden leerlos.

Los dispositivos necesitan la versión 0.44.0 o posterior del cliente. Los clientes más antiguos no reciben nada nuevo y no notan ninguna diferencia.

### Almacenamiento de Procy {#procy-storage}

El [almacenamiento compartido](/docs/remote-access/shared-storage/) se guarda en el propio bucket de una organización,
que no necesita nada más, o en el **almacenamiento de Procy**: un bucket que tú, como operador del servidor, gestionas
para organizaciones sin cuenta propia de Google Cloud. Cada organización recibe en él una carpeta, con un límite de
tamaño. Los archivos van directamente entre los dispositivos o los ordenadores de las personas y Google, con tokens de
corta duración que el servidor limita a la carpeta de la organización (y, para las personas, a las carpetas que les dan
sus reglas). Servidor 0.45.0 y posteriores; sin `procy_bucket`, no se ofrece el almacenamiento de Procy.

```toml
[cloud_storage]
  ## El bucket del almacenamiento de Procy. Predeterminado: '' (no se ofrece)
  #procy_bucket = 'example-procy-storage'
  ## La carpeta de las carpetas de las organizaciones: cada una recibe <procy_prefix><organization id>/.
  ## Predeterminado: 'orgs/'
  #procy_prefix = 'orgs/'
  ## El límite de tamaño de una organización salvo que un operador defina otro (GB = 10^9 bytes, GiB = 2^30).
  ## Predeterminado: '10GB'
  #procy_default_limit = '10GB'
  ## El bucket en el que Google escribe los registros de uso de procy_bucket, para las descargas y solicitudes
  ## de cada organización. Predeterminado: '' (solo se cuentan los bytes guardados)
  #procy_usage_logs_bucket = 'example-procy-storage-logs'
  ## Un archivo de credenciales de Google de una cuenta que puede gestionar procy_bucket. Predeterminado: ''
  ## (las credenciales predeterminadas de aplicación: en Google Cloud, la cuenta de servicio de la máquina)
  #procy_credentials = ''
  ## La cuenta de servicio a partir de la que se crean los tokens de las personas, para que un token copiado fuera de
  ## un ordenador deje de funcionar a los 15 minutos. Predeterminado: '' (los tokens de las personas se crean a partir
  ## del propio token del servidor y funcionan hasta una hora)
  #procy_token_account = 'procy-storage-tokens@example-project.iam.gserviceaccount.com'
```

Configura los buckets una vez, con el comando [`gcloud`](https://cloud.google.com/sdk/docs/install). Los ejemplos usan
el proyecto `example-project` y los buckets de arriba:

```shell
# El bucket: privado, con los archivos eliminados y sobrescritos conservados 7 días
# (los administradores los restauran desde el sitio web)
gcloud storage buckets create gs://example-procy-storage --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention --soft-delete-duration=7d

# Los registros de uso: Google los escribe cada hora; elimínalos a los 30 días
# (el servidor recuerda lo que leyó durante 40)
gcloud storage buckets create gs://example-procy-storage-logs --project=example-project \
  --location=us-central1 --uniform-bucket-level-access --public-access-prevention
gcloud storage buckets update gs://example-procy-storage-logs --clear-soft-delete \
  --lifecycle-file=logs-lifecycle.json   # {"rule": [{"action": {"type": "Delete"}, "condition": {"age": 30}}]}
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=group:cloud-storage-analytics@google.com --role=roles/storage.objectCreator
gcloud storage buckets update gs://example-procy-storage \
  --log-bucket=gs://example-procy-storage-logs --log-object-prefix=example-procy-storage

# La cuenta del servidor (aquí la cuenta de servicio de los nodos) gestiona los archivos y lee los registros
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage-logs \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com --role=roles/storage.objectViewer
```

Desactiva el control de versiones de objetos: la eliminación temporal ya conserva lo que se sobrescribió. No añadas
ninguna regla de ciclo de vida que elimine archivos del bucket: el servidor elimina él mismo la carpeta de una
organización cuando toca. Una regla que cancela las subidas multiparte incompletas al cabo de unos días no es problema.

Los tokens de las personas se crean a partir de un token de 15 minutos de `procy_token_account` y luego se limitan a
sus carpetas. Así, un token copiado fuera de un ordenador deja de funcionar a los 15 minutos. La cuenta necesita
`roles/storage.objectAdmin` sobre el bucket, y la cuenta del servidor (la de `procy_credentials`) necesita el rol
Creador de tokens de cuenta de servicio sobre ella. Puede ser la propia cuenta del servidor; entonces necesita el rol
sobre sí misma. La API IAM Service Account Credentials debe estar activada en el proyecto de la cuenta:

```shell
# La cuenta a partir de la que se crean los tokens de las personas (procy_token_account)
gcloud iam service-accounts create procy-storage-tokens --project=example-project
gcloud storage buckets add-iam-policy-binding gs://example-procy-storage \
  --member=serviceAccount:procy-storage-tokens@example-project.iam.gserviceaccount.com --role=roles/storage.objectAdmin
gcloud iam service-accounts add-iam-policy-binding procy-storage-tokens@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

Sin `procy_token_account`, los tokens de las personas se crean a partir del propio token del servidor, y funcionan
hasta una hora después de crearse; el servidor lo indica al arrancar. Si el servidor no puede crear los tokens de la
cuenta, las personas no pueden abrir el almacenamiento compartido en el almacenamiento de Procy, y el servidor registra
el motivo.

Las organizaciones nunca ven tu cuenta ni el mensaje de Google. Un fallo del almacenamiento de Procy (crear tokens,
listar o restaurar archivos eliminados) les responde 503 `shared_storage_unavailable` en términos generales, y un
problema de un dispositivo con él también se indica en términos generales; la causa solo está en el registro del
servidor.

* **Quién lo recibe.** En un servidor con [operadores de la
  plataforma](/docs/self-hosting/multi-tenancy/#operator-enabled-features), un operador activa el almacenamiento de
  Procy para cada organización, y puede fijar su límite; las organizaciones pueden solicitarlo. En un servidor sin
  operadores, cualquier organización puede elegirlo.
* **El límite es flexible.** El servidor cuenta la carpeta de cada organización cada hora. Entre medias, lo que `procy`
  y las copias y unidades en la nube de los dispositivos informan haber escrito cuenta para el límite de inmediato, así
  que deja de dar acceso de escritura unos minutos después de que una organización lo supere, y con seguridad en una
  hora. Donde los dispositivos se conectan a un [proceso de dispositivos](/docs/self-hosting/postgres/#node-roles)
  aparte, lo que suben solo cuenta en el recuento horario. Los administradores reciben un correo al 80 % y al 100 %. Solo
  cuentan los archivos activos: Google te factura los archivos con eliminación temporal, pero no cuentan para el límite.
* **Uso.** El recuento horario, y las descargas y solicitudes leídas de los registros de uso, son las métricas
  `shared_storage_bytes`, `shared_storage_download_bytes` y `shared_storage_requests` de la [medición del
  uso](/docs/self-hosting/payment-provider/), en las páginas de uso y en las estimaciones de costes. Sin
  `procy_usage_logs_bucket`, solo se cuentan los bytes guardados.
* **Eliminación.** La carpeta de una organización se elimina 30 días después de que la organización se elimine,
  desactive el almacenamiento de Procy o traslade el almacenamiento compartido fuera de él, o de que un operador le
  desactive el almacenamiento de Procy; volver a elegirlo antes lo cancela. También se programa una carpeta vacía,
  porque los tokens entregados antes aún pueden escribir en ella. Una carpeta nunca se elimina mientras la organización
  usa el almacenamiento de Procy: tu interruptor está activado para ella, y su almacenamiento compartido está activado
  en el almacenamiento de Procy. La tarea horaria lo sigue: programa la eliminación de una carpeta que tiene archivos y
  que nadie usa, y cancela la de una carpeta en uso. Por eso, un cambio de una organización que deja el almacenamiento
  de Procy funciona aunque la eliminación no se pueda programar en ese momento; la tarea horaria lo recupera. Cada paso
  queda en el registro de auditoría.
* **Tareas.** El recuento, la lectura de los registros y la eliminación se ejecutan en un solo nodo del clúster a la vez.
* **Acceso saliente.** El servidor crea tokens con `sts.googleapis.com` y `iamcredentials.googleapis.com`, inicia sesión
  en `oauth2.googleapis.com` (o en el servidor de metadatos en Google Cloud, donde la VM necesita el ámbito de acceso
  `cloud-platform`; IAM lo sigue limitando) y lista, restaura y elimina en `storage.googleapis.com`, por TCP 443. Los
  ordenadores de las personas y los dispositivos llegan a `storage.googleapis.com` por sí mismos.
* **Costes.** Google te factura lo que se guarda (también los archivos con eliminación temporal, durante 7 días), las
  solicitudes y los datos descargados a internet. Consulta los [precios de
  Google](https://cloud.google.com/storage/pricing).
* **Privacidad.** Puedes leer los archivos del almacenamiento de Procy, y Procy no los cifra. Díselo a tus
  organizaciones, como hace procy.sh en su [política de privacidad](https://procy.sh/privacy).

### Ubicaciones sin clave {#locations-without-a-key}

Las organizaciones pueden dar acceso a una ubicación de almacenamiento con **La cuenta de Google de Procy** en lugar de
con una clave propia (consulta [copias de seguridad](/docs/devices/backups/#access-without-a-key)). Esa cuenta es una
cuenta de servicio tuya, del operador. Servidor 0.50.0 y posteriores; sin `customer_account`, la opción no se ofrece, y
las ubicaciones de ese tipo que ya existen no reciben tokens.

```toml
[cloud_storage]
  ## The service account of storage locations without a key. Default: '' (not offered)
  #customer_account = 'procy-customers@example-project.iam.gserviceaccount.com'
```

Configúralo una vez:

```shell
# The account that organizations give access to their buckets
gcloud iam service-accounts create procy-customers --project=example-project \
  --display-name="Procy for customers"

# The server's account (of procy_credentials, here the nodes' service account) makes its tokens
gcloud iam service-accounts add-iam-policy-binding procy-customers@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-node@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

* **No des a la cuenta ningún rol propio.** Las organizaciones le dan roles en sus propios buckets: Storage Object Admin,
  y Storage Legacy Bucket Reader para leer las etiquetas del bucket. Nunca le des acceso a un bucket tuyo. De todos
  modos, el servidor rechaza `procy_bucket`, `procy_usage_logs_bucket` y el bucket de las grabaciones de escritorio.
* **La etiqueta.** Antes de añadir una ubicación así, y antes de cada token nuevo, el servidor lee con la cuenta la
  etiqueta `procy-organization` del bucket. Solo usa el bucket si la etiqueta es el id de la organización. Así, una
  organización no puede indicar el bucket de otra, aunque la cuenta sea la misma para todas.
* **Tokens.** El servidor crea los tokens de la cuenta con `procy_credentials` (o con las credenciales predeterminadas de
  aplicación) y los limita al bucket y la carpeta de la ubicación, como con una clave. Los dispositivos ven una ubicación
  así como una con clave: los clientes no necesitan nada nuevo para ella.
* **Acceso saliente.** `iamcredentials.googleapis.com`, `sts.googleapis.com` y `storage.googleapis.com`, por TCP 443.
* **Un clúster.** Pon el mismo `customer_account` en todos los nodos.

Las [copias de seguridad](/docs/devices/backups/) también envían un correo a los administradores de la organización
cuando dejan de llegar. Los correos salen por [`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp).
