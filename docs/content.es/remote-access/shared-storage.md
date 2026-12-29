---
title: "Almacenamiento compartido"
weight: 8
slug: shared-storage
source_hash: 58a97f9edd53cecd1b15f7df0e499346ae9a67e9ffbb61eb2b6ba6f691d385fe
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** El almacenamiento compartido es nuevo. Las personas lo abren con `procy` 1.16.0 o posterior. Si alojas Procy
tú mismo, necesita el servidor 0.45.0 o posterior. Guarda una copia de seguridad de los archivos importantes y
[avísanos](https://github.com/pohcee/procy-server/issues) si algo falla.
{{< /hint >}}

El almacenamiento compartido es un único lugar de almacenamiento para toda la organización. Los dispositivos de cada
sitio copian carpetas en él, y las personas lo abren como unidad en su propio ordenador, en lugar de conectar una unidad
en cada dispositivo. Los archivos de muchos sitios acaban en un solo lugar, siguen accesibles mientras un sitio está sin
conexión y son una copia fuera del sitio.

* **Los dispositivos** copian carpetas en él, cada uno en su propia carpeta, con las
  [copias](/docs/remote-access/cloud-storage/#copies) del almacenamiento en la nube. Un dispositivo también puede
  tenerlo como [unidad en la nube](/docs/remote-access/cloud-storage/#cloud-drives).
* **Las personas** lo abren como unidad en su ordenador Windows o Linux con [`procy mount shared`](#open-it-as-a-drive).
  Lo que pueden leer y cambiar lo definen sus grupos de usuarios.

Lo configura un administrador en **Ajustes → Almacenamiento en la nube → Almacenamiento compartido**. Está desactivado
hasta que un administrador lo activa. Una organización tiene un solo almacenamiento compartido.

## Adónde van tus archivos {#where-your-files-go}

```text
 sites                                     Google Cloud
┌──────────────────────────┐              ┌──────────────────────────┐
│ device ── folder / NAS   │ ── HTTPS ──▶ │ shared storage           │
└──────────────────────────┘              │ (your bucket, or         │
┌──────────────────────────┐              │  Procy storage)          │
│ your computer:           │ ◀─ direct ─▶ │                          │
│ procy mount shared (S:)  │              └──────────────────────────┘
└──────────▲───────────────┘
           │ settings, short-lived access
    ┌──────┴──────┐
    │ Procy       │  never receives file contents
    └─────────────┘
```

Los archivos van directamente entre los dispositivos o los ordenadores de las personas y Google Cloud Storage; los
servidores de Procy nunca los reciben. El servidor guarda los ajustes y las reglas, y entrega un acceso de corta
duración que Google limita a las carpetas correctas. Procy no cifra los archivos; Google los cifra en reposo. Son
archivos normales que otros programas y servicios en la nube pueden leer.

## Tu propio bucket o el almacenamiento de Procy {#your-own-bucket-or-procy-storage}

El almacenamiento compartido se guarda en uno de dos lugares:

| Lugar | Qué es | Quién paga |
| --- | --- | --- |
| **Tu propio bucket** | una de tus [ubicaciones de almacenamiento](/docs/remote-access/cloud-storage/#set-up-a-bucket) que usa una clave de cuenta de servicio, y opcionalmente una carpeta dentro | tú pagas a Google y mantienes el control |
| **Almacenamiento de Procy** | una carpeta en un bucket que gestionan los operadores del servidor, con un límite de tamaño, para organizaciones sin su propio Google Cloud | medido ([abajo](#usage-and-costs)) |

**Tu propio bucket**: no se pueden usar ubicaciones con el acceso propio del dispositivo: los ordenadores de las
personas no lo tienen. La carpeta no puede ser una que ya usen las copias o las unidades en la nube de la ubicación, ni
una que esté dentro o alrededor de ella, y ninguna otra ubicación de almacenamiento puede usarla en el mismo bucket.

La cuenta de servicio de la ubicación también necesita dos cosas en Google Cloud, para que el acceso de las personas
deje de funcionar a los 15 minutos:

* el rol **Creador de tokens de cuenta de servicio** (`roles/iam.serviceAccountTokenCreator`) sobre sí misma;
* la **API IAM Service Account Credentials** (`iamcredentials.googleapis.com`) activada en su proyecto.

```shell
gcloud iam service-accounts add-iam-policy-binding procy-storage@example-project.iam.gserviceaccount.com \
  --project=example-project --role=roles/iam.serviceAccountTokenCreator \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com
gcloud services enable iamcredentials.googleapis.com --project=example-project
```

Sin ellas, las personas no pueden abrir la unidad: el mensaje indica qué falta, y los administradores lo ven en los
ajustes durante 30 minutos. Las copias y las unidades en la nube de los dispositivos no las necesitan.

Mientras el almacenamiento compartido esté en una ubicación de almacenamiento, esa ubicación no se puede eliminar, y no
se pueden cambiar su bucket, su carpeta ni su acceso.

**El almacenamiento de Procy** se ofrece cuando el servidor lo tiene (en procy.sh, sí). Los operadores de Procy pueden
leer los archivos del almacenamiento de Procy. Consulta [privacidad](#security-and-privacy).

### Solicitar el almacenamiento de Procy {#asking-for-procy-storage}

El almacenamiento de Procy les cuesta a los operadores de Procy por organización, así que en procy.sh, y en otros
servidores con [operadores de la plataforma](/docs/self-hosting/multi-tenancy/#operator-enabled-features), ellos lo
activan para cada organización. Hasta que lo hagan, el ajuste muestra **Lo activan los operadores de Procy** y
**Solicitarlo**:

1. Activa el interruptor (abajo) para ver **Dónde se guarda** y haz clic en **Solicitarlo**. En **Mensaje** puedes escribir para qué lo necesitas.
2. Haz clic en **Enviar solicitud**. Los operadores reciben un correo. Tú y los demás administradores reciben su respuesta por correo.
3. Mientras la solicitud está abierta, el ajuste muestra cuándo se solicitó, y **Retirar**.

Si los operadores lo activan, puedes elegirlo. Si lo rechazan, se muestra su respuesta, con **Volver a solicitar**. Solo
los administradores pueden solicitarlo. Mientras tanto puedes usar tu propio bucket.

## Activarlo {#turn-it-on}

**Ajustes → Almacenamiento en la nube → Almacenamiento compartido**. Solo los administradores pueden cambiarlo; los
demás ven los ajustes, en solo lectura, con su propio acceso y sus propias unidades abiertas.

1. Activa el interruptor (**El almacenamiento compartido está activado**).
2. **Nombre**: lo que las personas ven como nombre de la unidad. Por defecto: "Shared storage".
3. **Dónde se guarda**: **Almacenamiento de Procy**, o **Tu propio bucket** con una **Ubicación de almacenamiento** y,
   opcionalmente, una **Carpeta en la ubicación** como `shared/`.
4. Haz clic en **Guardar**.
5. Añade reglas en **Quién puede usar el almacenamiento compartido** (abajo). Hasta entonces, solo los administradores
   pueden usarlo.

## Quién puede usar el almacenamiento compartido {#who-can-use-shared-storage}

El acceso se da a [grupos de usuarios](/docs/hosted/users/), con reglas de carpeta. Cada regla tiene:

| Campo | Qué es |
| --- | --- |
| **Grupo de usuarios** | el grupo al que se aplica la regla |
| **Carpeta** | una carpeta del almacenamiento compartido, como `reports/`; vacía para **Todo**. Una regla cubre las carpetas que contiene |
| **Acceso** | **Solo lectura** o **Lectura y escritura** |

Haz clic en **Añadir regla**, rellénala y haz clic en **Guardar reglas**.

* **Los administradores** siempre pueden leer y escribir todo. Los demás necesitan una regla para uno de sus grupos de usuarios. Sin ella, no tienen acceso.
* **Una persona en varios grupos** recibe cada carpeta una vez, con el acceso más amplio que le dé cualquiera de sus
  grupos. Por ejemplo, con `staff` en **Solo lectura** sobre **Todo** y `finance` en **Lectura y escritura** sobre
  `reports/`, una persona de ambos grupos puede cambiar archivos en `reports/` y solo leer todo lo demás.
* **Las carpetas que alguien no puede ver no se muestran** en su unidad.
* **Como máximo 10 carpetas por persona.** Google limita cada acceso a 10 carpetas, así que se rechazan las reglas que
  darían a alguien más de 10 carpetas, una vez combinadas. El mensaje nombra a la persona: une reglas o da una carpeta
  más amplia. Una carpeta no cuenta si está dentro de otra de sus carpetas que ya da el mismo acceso o uno más amplio.
* Un grupo puede tener una regla por carpeta, y hay como máximo 200 reglas.
* Una regla para un grupo que aún no existe se aplica en cuanto exista.

**Los cambios se aplican en 15 minutos como máximo**, también en las unidades abiertas: una regla nueva, una regla
quitada, una persona quitada de un grupo o de la organización.

## Abrirlo como unidad {#open-it-as-a-drive}

{{< hint type=note >}}
`procy mount shared` funciona en Linux (amd64 y arm64) y Windows, igual que
[`procy mount`](/docs/api-and-cli/cli/#procy-mount). Necesita `procy` 1.16.0 o posterior. En Windows no necesita SSH,
solo el controlador de unidades WinFsp, que añade el [instalador para Windows](/docs/api-and-cli/cli/#procy-mount) de
`procy`. En macOS indica que no se puede montar allí.
{{< /hint >}}

Inicia sesión con [`procy login`](/docs/api-and-cli/cli/) y luego:

```shell
procy mount shared S:                     # Windows: como letra de unidad
procy mount shared ~/shared               # Linux: en una carpeta vacía
procy mount shared S: --read-only         # no cambiar nada, ni siquiera donde puedes
procy mount shared S: --cache-size 20GB   # guardar más de lo que lees en este ordenador
procy mount                               # tus unidades, y cómo montar el almacenamiento compartido si puedes
procy unmount shared
```

| Opción | Qué hace |
| --- | --- |
| `--read-only` | la unidad es de solo lectura, permitan lo que permitan tus reglas |
| `--cache-size SIZE` | cuánto de lo que solo se leyó se guarda en este ordenador, como `20GB`. Por defecto: 10 GiB |
| `--at-login` | lo vuelve a montar cada vez que inicias sesión en este ordenador |

`procy mount` sin argumentos lista tus unidades y, si el almacenamiento compartido se puede montar aquí y no está montado, cómo hacerlo.

La unidad funciona como una [unidad en la nube](/docs/remote-access/cloud-storage/#how-it-behaves):

* **Guardar.** Un archivo se guarda primero en tu ordenador, y en el almacenamiento compartido unos segundos después de
  guardarlo. Los programas nunca esperan a la red.
* **Leer.** Los archivos se leen por partes, a medida que los programas las piden, y se guardan en una caché de tu ordenador.
* **Cambiado por otra persona.** Si un archivo se cambió en el almacenamiento compartido después de que lo abrieras, tu
  guardado no lo reemplaza: va a una copia junto a él con "conflict" en el nombre.
* **Carpetas de solo lectura.** En una carpeta que solo puedes leer, los programas no pueden guardar: el sistema indica
  que la carpeta es de solo lectura. Un guardado que esperaba para subirse cuando tu acceso se redujo se queda en tu
  ordenador, y `procy mounts` lo muestra con "Read only: your access to shared storage lets you read this folder, not
  change it."
* **Cortes.** Los archivos que aún no están guardados en el almacenamiento compartido se quedan en tu ordenador, también
  tras un reinicio, y se guardan cuando se pueda volver a acceder a él.

No guardes en ella bases de datos, discos de máquinas virtuales ni archivos que varias personas escriben a la vez: dos
unidades no bloquean archivos entre sí. Consulta [no sirve para
todo](/docs/remote-access/cloud-storage/#not-for-everything).

### El acceso se comprueba cada 15 minutos {#access-is-checked-every-15-minutes}

Tu ordenador obtiene del servidor de Procy un acceso que Google limita a tus carpetas: de solo lectura donde solo puedes
leer. `procy` pide un acceso nuevo al menos cada 15 minutos. Así, cuando se quita una regla o un administrador te
desconecta, se aplica en 15 minutos como máximo:

* **Menos acceso:** guardar en una carpeta que ya no puedes cambiar falla como de solo lectura, y las carpetas que ya no puedes ver desaparecen.
* **Sin acceso:** la unidad dice "You have no access to shared storage" y se detiene.
* **Más de 10 carpetas:** cuando tus grupos cambian de forma que recibirías más de 10 carpetas, la unidad no obtiene más
  acceso hasta que un administrador corrija las reglas.
* **Desactivado, o no se puede usar:** la unidad dice "Shared storage can't be used:" y el motivo del servidor, y se detiene.
* **Desconectado por un administrador:** la unidad dice "An administrator ended this session of shared storage." y se desmonta.
* **Movido a otro lugar por un administrador:** la unidad dice "An administrator moved shared storage to another place. Mount it again: procy mount shared".

En cada caso, lo que guardaste y aún no se pudo guardar en el almacenamiento compartido se queda en tu ordenador, en la
carpeta de `procy` para la unidad. `procy` indica cuántos archivos y dónde, y los guarda cuando vuelves a montar el
almacenamiento compartido. No se descarta nada sin avisar.

## Unidades abiertas {#open-drives}

El sitio web muestra quién tiene abierto el almacenamiento compartido:

* **Ajustes → Almacenamiento en la nube → Almacenamiento compartido**, en **Unidades abiertas**: quién, en qué
  ordenador, y si es de solo lectura o no. Los administradores ven las de todos; los demás ven **Tus unidades
  abiertas**.
* **Túneles**, en la lista bajo **Unidades**: cada unidad abierta es una fila **Almacenamiento compartido** con el
  ordenador de la persona, **Abierto en un ordenador** o **Abierto en un ordenador, solo lectura**. En el mapa, el
  almacenamiento compartido es la nube de los dispositivos que copian en él o lo tienen como unidad en la nube; las
  unidades en los ordenadores de las personas solo están en la lista.

Los administradores pueden **Desconectar** una unidad. La unidad se cierra en 15 minutos como máximo; los archivos que
aún no se guardaron se quedan en ese ordenador. Una unidad de la que no se sabe nada durante 30 minutos (puede que su
ordenador esté en reposo o apagado) aparece como **Sin noticias desde hace un rato**. Sigue en la lista hasta 7 días,
porque su ordenador puede volver con ella, así que los administradores pueden desconectarla mientras tanto.

## Copias y unidades en la nube en dispositivos {#copies-and-cloud-drives-on-devices}

Los dispositivos copian en el almacenamiento compartido con las copias del almacenamiento en la nube. Abre el
dispositivo, su pestaña **Archivos → Almacenamiento en la nube**, haz clic en **Añadir copia** y elige el almacenamiento compartido
(tiene el nombre que le diste) en **Hacia**. Su carpeta es por defecto
`devices/<device name>/<last part of the folder>/`, así que cada dispositivo copia en su propia carpeta. Funcionan todas
las direcciones: Subir, Descargar y En ambos sentidos. Un dispositivo también puede tener el almacenamiento compartido,
o una carpeta dentro de él, como **unidad en la nube**.

* **Solo los administradores** añaden copias y unidades en la nube, como para cualquier ubicación de almacenamiento.
  Ellos leen y escriben todo el almacenamiento compartido, así que no hace falta ninguna regla.
* **Un dispositivo solo accede a las carpetas de sus propias copias y unidades en la nube** en el almacenamiento
  compartido, no al resto. Esto es más estricto que en tus otras ubicaciones de almacenamiento, donde un dispositivo
  accede a toda la ubicación.
* **Como máximo 10 carpetas por acceso.** Un dispositivo recibe un acceso para las carpetas que solo lee y otro para las
  carpetas en las que escribe. Si uno de ellos tuviera más de 10 carpetas, cubre en su lugar la carpeta que las contiene
  todas, como `devices/<nombre del dispositivo>/`.
* **Siguen al almacenamiento compartido.** Las copias y las unidades apuntan al almacenamiento compartido, no a un
  bucket: cuando un administrador lo mueve, usan el nuevo lugar.
* Los dispositivos necesitan el cliente de Procy 0.44.0 o posterior, como para el almacenamiento en la nube. Un
  dispositivo con `allowed_buckets` en sus [ajustes](/docs/devices/cloud-storage/#the-settings) debe permitir el bucket
  del almacenamiento compartido.

## El límite de tamaño (almacenamiento de Procy) {#the-size-limit-procy-storage}

En el almacenamiento de Procy, cada organización tiene un límite de tamaño: 10 GB salvo que los operadores fijen otro.
**Ajustes → Almacenamiento en la nube → Almacenamiento compartido** muestra cuánto se ha usado.

* **Los administradores reciben un correo** cuando se ha usado el 80 % y cuando está lleno.
* **Cuando está lleno**, las personas y los dispositivos aún pueden leer, y eliminar archivos para liberar espacio, pero
  no se puede escribir nada nuevo hasta que se eliminen archivos o los operadores suban el límite. Los guardados nuevos
  en una unidad fallan, como en un disco lleno. Los guardados que ya esperaban se quedan en el ordenador, `procy mounts`
  los muestra con "Shared storage is full", y se guardan cuando vuelve a haber espacio. Las copias que suben esperan con
  "El almacenamiento de Procy está lleno, así que esta copia espera" para los archivos nuevos y modificados, siguen
  transmitiendo las eliminaciones y vuelven a empezar solas en cuanto hay espacio. Las copias de descarga siguen.
* **El límite es flexible.** Los archivos van directamente a Google, así que Procy solo sabe después cuánto se escribió.
  Lo que las unidades en los ordenadores de las personas, y las copias y unidades en la nube de los dispositivos,
  informan haber escrito cuenta para el límite de inmediato, en minutos; el recuento horario de la carpeta lo corrige
  después. Por eso una organización puede superar algo su límite antes de que se detenga la escritura.
* Solo cuentan los archivos que están; los archivos eliminados que aún se pueden restaurar no cuentan.

Las escrituras nuevas las rechazan procy 1.16.1 y posteriores y los clientes de Procy 0.45.0 y posteriores, que siguen
eliminando. Los más antiguos tienen acceso de solo lectura mientras está lleno: tampoco pueden eliminar, y sus copias
que suben muestran errores hasta que haya espacio.

Tu propio bucket no tiene límite en Procy, y Procy no lo cuenta: Google te lo factura.

## Restaurar archivos eliminados {#restore-deleted-files}

Un archivo que se eliminó o se sobrescribió se puede restaurar mientras el bucket lo conserve. En el almacenamiento de
Procy son 7 días (en un servidor autoalojado, el tiempo que fijen sus operadores). En tu propio bucket es el tiempo que
indique su ajuste de [eliminación temporal](/docs/remote-access/cloud-storage/#2-keep-deleted-files-for-a-while).

Administradores: **Ajustes → Almacenamiento en la nube → Almacenamiento compartido → Eliminados recientemente**,
**Mostrar archivos eliminados**. Introduce una **Carpeta** para ver solo esa carpeta. Cada archivo muestra su tamaño,
cuándo se eliminó y cuántos días más se puede restaurar. Haz clic en **Restaurar**: el archivo vuelve con su nombre. Un
archivo que ahora tiene ese nombre nunca se reemplaza: la restauración se rechaza con "A file with this name exists now:
rename or delete it first." Lo mismo pasa cuando restauras un archivo que ya se restauró.

En tu propio bucket, la clave de la ubicación necesita los permisos `storage.objects.list` y `storage.objects.restore`.
El rol `roles/storage.objectUser` de [configurar un bucket](/docs/remote-access/cloud-storage/#3-give-access) tiene
ambos.

## Cambiar dónde se guarda {#change-where-it-lives}

Elige otro lugar y haz clic en **Guardar**. **¿Mover el almacenamiento compartido?** explica qué ocurre:

* **No se mueve ningún archivo.** El nuevo lugar empieza vacío, salvo que ya contenga archivos. Copia tú mismo los archivos si los necesitas allí.
* **Las copias** vuelven a empezar en el nuevo lugar, como copias nuevas. Las copias **Replicar** y **En ambos
  sentidos** se detienen y preguntan antes de eliminar nada (quedan
  [retenidas](/docs/remote-access/cloud-storage/#held-a-run-that-would-delete-a-lot) con un índice nuevo).
* **Las unidades en la nube de los dispositivos** usan el nuevo lugar desde su próximo acceso.
* **Las unidades abiertas en los ordenadores de las personas** se detienen en 15 minutos como máximo y piden volver a montarse.
* **Al dejar el almacenamiento de Procy**, sus archivos se eliminan a los 30 días, salvo que vuelvas a elegir el almacenamiento de Procy antes.

Haz clic en **Moverlo** para continuar.

## Desactivarlo {#turn-it-off}

Desactiva el interruptor y haz clic en **Guardar**. Las unidades y copias pierden el acceso. Los archivos de tu propio
bucket se quedan. En el almacenamiento de Procy, **¿Desactivar el almacenamiento compartido?** pregunta primero: sus
archivos se eliminan a los 30 días, salvo que lo vuelvas a activar antes.

Los ajustes muestran la fecha en que se eliminan los archivos del almacenamiento de Procy, también cuando la carpeta está
vacía. Una carpeta nunca se elimina mientras la organización usa el almacenamiento de Procy: mientras el almacenamiento
compartido está activado en él y los operadores de Procy lo tienen activado para la organización. Si la eliminación no
se puede programar en el momento en que trasladas o desactivas el almacenamiento compartido, tu cambio se guarda igual,
y la eliminación se programa en menos de una hora.

## Cuando se elimina la organización {#when-the-organization-is-deleted}

Cuando la organización se [elimina](/docs/hosted/organizations/#delete-your-organization), sus archivos del
almacenamiento de Procy se eliminan 30 días después. Procy nunca vacía tu propio bucket: sus archivos siguen siendo
tuyos.

Los operadores también pueden desactivar el almacenamiento de Procy para una organización. Los administradores reciben
un correo, las personas y los dispositivos ya no pueden acceder a los archivos, y los archivos se eliminan a los 30
días, salvo que el almacenamiento de Procy se vuelva a activar antes.

## Seguridad y privacidad {#security-and-privacy}

* **El contenido de los archivos va directamente entre los dispositivos o los ordenadores de las personas y Google Cloud
  Storage; los servidores de Procy nunca lo reciben.** Va cifrado con HTTPS por el camino.
* **Google limita el acceso.** Los ordenadores de las personas y los dispositivos obtienen tokens de acceso que Google
  limita a las carpetas que pueden usar, y a la lectura donde solo pueden leer. Los tokens de las personas dejan de
  funcionar a los 15 minutos, también si se copian fuera del ordenador, así que una regla quitada o una desconexión se
  aplica en 15 minutos como máximo. Los tokens de los dispositivos duran hasta una hora, como para sus otras copias; el
  servidor les envía otros nuevos.
* **Almacenamiento de Procy.** Los archivos del almacenamiento de Procy se guardan en Google Cloud Storage en Estados
  Unidos, Procy no los cifra (Google los cifra en reposo), los operadores de Procy pueden leerlos, nunca se usan para
  nada más, se pueden restaurar durante 7 días tras eliminarlos, y se eliminan 30 días después de que tu organización se
  elimine o desactive el almacenamiento de Procy. Mover el almacenamiento compartido fuera del almacenamiento de Procy
  cuenta como desactivarlo. Procy cuenta cuánto guarda y descarga cada organización a partir de los propios registros de
  acceso del bucket. En un servidor autoalojado, el bucket está donde lo pongan sus operadores. Cuando el
  almacenamiento de Procy falla, las personas, los dispositivos y los administradores reciben un mensaje general, como
  "Procy storage can't make your token at the moment; try again shortly". Los detalles, que pueden nombrar la cuenta de
  los operadores o llevar el mensaje de Google, van solo al registro del servidor.
* **Tu propio bucket.** Su clave se guarda cifrada en el [almacén seguro](/docs/automation/vault/) de la organización y
  nunca va a un dispositivo ni a un ordenador. Procy nunca elimina tus archivos en él, tampoco cuando se desactiva el
  almacenamiento compartido o se elimina la organización.
* **Quién puede.** Los administradores configuran el almacenamiento compartido, sus reglas y sus copias, restauran
  archivos y desconectan unidades. Los demás obtienen solo lo que dan las reglas de sus grupos. Consulta
  [permisos](/docs/hosted/permissions-model/#shared-storage).
* **El registro de auditoría** contiene cada cambio de los ajustes y las reglas, cada unidad abierta, cerrada o
  desconectada, cada restauración, y cuándo se programó, canceló y realizó la eliminación del almacenamiento de Procy.
  Nunca contiene un token ni una clave.

## Uso y costes {#usage-and-costs}

En el almacenamiento de Procy, Procy mide por organización el máximo guardado en un día, los bytes descargados y las
solicitudes. Están en la [página Uso](/docs/hosted/billing-and-usage/#the-usage-page). Tu propio bucket no se cuenta:
Google te lo factura, como para el [almacenamiento en la nube](/docs/remote-access/cloud-storage/#costs). El
almacenamiento compartido no pasa datos por Procy, así que no cuenta para tu transferencia.

## A través de la API {#through-the-api}

Consulta la [referencia de la API](/docs/api/) (*Shared Storage* y *Features*):

| Endpoint | Qué hace |
| --- | --- |
| `GET`, `PUT /shared-storage` | los ajustes; `GET` también indica qué puede hacer quien llama |
| `GET`, `PUT /shared-storage/rules` | las reglas |
| `GET`, `POST /shared-storage/sessions`; `PUT`, `DELETE /shared-storage/sessions/{id}` | unidades abiertas; el `DELETE` de un administrador desconecta una |
| `POST /shared-storage/token` | acceso de corta duración para una unidad abierta (lo que usa `procy`) |
| `GET /shared-storage/deleted`; `POST /shared-storage/deleted/restore` | archivos eliminados recientemente, y restaurar uno |
| `GET /features`; `POST`, `DELETE /features/{key}/requests` | funciones que activan los operadores, y solicitar una |

Las copias y unidades en la nube hacia el almacenamiento compartido usan el id de ubicación `shared` en la [API del
almacenamiento en la nube](/docs/remote-access/cloud-storage/#through-the-api).

## Servidores autoalojados {#self-hosted-servers}

El almacenamiento compartido en los propios buckets de tus organizaciones necesita el [almacenamiento en la
nube](/docs/self-hosting/fine-tuning-the-server/#cloud-storage), y el servidor debe llegar a
`iamcredentials.googleapis.com`. Para ofrecer el almacenamiento de Procy, gestionas un bucket para él: consulta
[almacenamiento de Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage). Define su `procy_token_account`,
para que los tokens de las personas dejen de funcionar a los 15 minutos. En un servidor con operadores de la plataforma,
ellos activan el almacenamiento de Procy por organización; consulta [funciones que activa el
operador](/docs/self-hosting/multi-tenancy/#operator-enabled-features). Un servidor sin operadores lo ofrece a todas las
organizaciones.
