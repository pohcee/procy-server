---
title: "Copias de seguridad"
weight: 28
slug: backups
source_hash: b6bbd8e75295c19c91f6e26fe42422209d664dcb503723a1f6e1e8e314cda001
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** Las copias de seguridad necesitan la versión 0.50.0 o posterior del cliente de Procy en el dispositivo, y del
servidor de Procy si lo alojas tú.
{{< /hint >}}

Muchos dispositivos ya hacen copias de seguridad: por ejemplo, un programa del dispositivo escribe una en una carpeta
cada noche. **Copias de seguridad** de Procy copia la más reciente de esas copias a un bucket de tu propio Google Cloud
Storage, según una programación. Por defecto conserva una copia por semana, borra las más antiguas y envía un correo a
los administradores cuando las copias dejan de llegar.

Procy copia las copias de seguridad. No las hace: el dispositivo, o un programa en él, tiene que seguir escribiéndolas
en la carpeta.

Las copias de seguridad se basan en el [almacenamiento en la nube](/docs/remote-access/cloud-storage/). El contenido de
los archivos va directamente del dispositivo a Google; los servidores de Procy nunca lo reciben. Google te factura el
bucket.

## Copias y copias de seguridad {#copies-and-backups}

| | Copia | Copia de seguridad |
| --- | --- | --- |
| Qué copia | una carpeta entera, al día con el bucket | solo la copia de seguridad más reciente de una carpeta, cuando está terminada |
| Cuándo | cada pocos minutos, o dentro de una franja diaria | cuando lo indica una [programación](#when-it-runs), o con **Ejecutar ahora** |
| Qué puede hacer el dispositivo en el bucket | añadir, cambiar y borrar archivos, salvo que la ubicación sea de solo añadir | solo añadir y leer archivos |
| Archivos antiguos | se conservan, o se borran con **Replicar** | Procy conserva una por semana, o las últimas, y borra el resto |
| Alertas | ninguna | un correo cuando no llegó ninguna copia a tiempo |

## Nombres {#names}

| Nombre | Qué es |
| --- | --- |
| **Copia de seguridad** | el ajuste: qué dispositivo y carpeta, qué ubicación de almacenamiento, qué se conserva y cuándo se ejecuta |
| **Una copia de seguridad que hizo el dispositivo** | una carpeta o un archivo en la carpeta del dispositivo, como `nightly_2026-12-28`. Se copia entera |
| **Ubicación de almacenamiento de solo añadir** | una [ubicación de almacenamiento](/docs/remote-access/cloud-storage/#names) donde los dispositivos pueden añadir y leer archivos, pero nunca cambiarlos ni borrarlos |

## Configurarlas {#set-it-up}

Necesitas un proyecto de Google Cloud con facturación y el comando
[`gcloud`](https://cloud.google.com/sdk/docs/install). Los ejemplos usan el proyecto `example-project` y el bucket
`example-backups`.

### 1. Crear el bucket {#1-create-the-bucket}

```shell
gcloud storage buckets create gs://example-backups --project=example-project \
  --location=europe-west1 --uniform-bucket-level-access --public-access-prevention
```

Usa un bucket solo para las copias de seguridad. Elige una ubicación cerca de tus dispositivos.

### 2. Conservar los archivos borrados durante 7 días {#2-keep-deleted-files-for-7-days}

Activa la **eliminación temporal** durante 7 días, para que una copia que Procy borró se pueda recuperar durante una
semana:

```shell
gcloud storage buckets update gs://example-backups --soft-delete-duration=7d
```

Google la activa en los buckets nuevos, durante 7 días, salvo que tu organización lo haya cambiado. **Comprobar acceso**,
en el sitio web, muestra durante cuánto tiempo se pueden recuperar los archivos borrados. Los archivos con eliminación
temporal se facturan como datos guardados mientras se conservan.

### 3. Dar acceso a Procy {#3-give-procy-access}

Un administrador con el permiso `vault` añade la ubicación de almacenamiento en **Ajustes → Almacenamiento en la nube →
Añadir ubicación**. Las copias de seguridad necesitan una ubicación con **Los dispositivos solo pueden añadir archivos**
activado. En **Acceso**, elige una de estas opciones:

* **La cuenta de Google de Procy**: sin clave que guardar. Das acceso a tu bucket a la propia cuenta de Google de Procy
  (consulta [acceso sin clave](#access-without-a-key)). El sitio web solo muestra esta opción si el servidor la ofrece.
* **Clave de cuenta de servicio**: como en las copias, consulta [dar
  acceso](/docs/remote-access/cloud-storage/#3-give-access). La cuenta de la clave necesita `roles/storage.objectUser` en
  el bucket. Procy la usa para borrar las copias antiguas.

**El acceso propio del dispositivo** no sirve para las copias de seguridad, porque Procy no puede limitar lo que el
dispositivo hace con él.

Después marca **Los dispositivos solo pueden añadir archivos** y guarda. Procy comprueba el acceso y muestra qué
funcionó (consulta [ubicaciones de solo añadir](#add-only-locations)).

### 4. Añadir la copia de seguridad {#4-add-the-backup}

Abre **Copias de seguridad** en el menú y haz clic en **Añadir copia de seguridad**. También puedes hacer clic en
**Añadir copia de seguridad** en la pestaña **Archivos → Almacenamiento en la nube** de un dispositivo.

| Ajuste | Qué es | Valor predeterminado |
| --- | --- | --- |
| **Nombre** | como «Copias nocturnas» | ninguno |
| **Dispositivo** | el dispositivo que hace las copias de seguridad. No se puede cambiar después | ninguno |
| **Carpeta** | donde el dispositivo guarda sus copias de seguridad, como `D:\Backups` o `/srv/backups` | ninguno |
| **Qué elementos son copias de seguridad** | un patrón; consulta [qué elementos son copias de seguridad](#which-entries-are-backups) | `*` |
| **Ubicación de almacenamiento** | una ubicación de solo añadir | ninguno |
| **Carpeta en la ubicación** | dónde van las copias de seguridad en el bucket | `<device name>/<backup name>/` |
| **Qué se conserva** | **Una por semana, de las últimas** N **semanas**, y **Además las últimas** N **copias** | una por semana, de las últimas 4 |
| **Cuándo se ejecuta** | **Estos días**, **Todos los días**, **Cron**, **Solo «Ejecutar ahora»**; **A las**, **Zona horaria** | domingo, 03:00, tu zona |
| **Enviar un correo a los administradores si no llegó ninguna copia en** | horas; 0 desactiva las alertas | 192 horas |
| **Terminada tras no cambiar durante** (en **Avanzado**) | consulta [cuándo está terminada una copia de seguridad](#when-a-backup-is-finished) | 10 minutos |
| **Límite de velocidad** (en **Avanzado**) | Mbit/s | sin límite |
| **Omitir archivos con el nombre** (en **Avanzado**) | un patrón por línea; `*` equivale a cualquier carácter | ninguno |

El formulario guarda la copia de seguridad y, salvo que hayas elegido **Solo «Ejecutar ahora»**, una
[programación](/docs/automation/schedules/) de tipo **Copia de seguridad** que la ejecuta.

### 5. La primera ejecución {#5-the-first-run}

Haz clic en **Ejecutar ahora** en el menú de la copia de seguridad, o espera a la programación. La página de la copia
muestra la ejecución: **Esperando para empezar**, **En ejecución**, **Comprobando el bucket** y, al final, **Guardada**.
En **Copias de seguridad en el bucket** ves la copia que llegó, con su tamaño y cómo se conserva.

## Acceso sin clave {#access-without-a-key}

Con **La cuenta de Google de Procy**, Procy no guarda ninguna clave tuya. El sitio web muestra el correo de la cuenta y
los comandos que hay que ejecutar, con tu bucket y tu organización ya puestos. Ejecútalos en Google Cloud Shell, o donde
`gcloud` tenga sesión iniciada en tu proyecto:

```shell
# 1. Access to its files and labels
gcloud storage buckets add-iam-policy-binding gs://example-backups \
  --member=serviceAccount:<Procy's account> --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-backups \
  --member=serviceAccount:<Procy's account> --role=roles/storage.legacyBucketReader

# 2. The label of your organization
gcloud storage buckets update gs://example-backups --update-labels=procy-organization=<organization id>
```

* **Storage Object Admin** permite a Procy listar los archivos, dar a los dispositivos acceso para añadir archivos y
  borrar las copias antiguas.
* **Storage Legacy Bucket Reader** permite a Procy leer las etiquetas del bucket y su ajuste de eliminación temporal.
* **La etiqueta** `procy-organization=<organization id>` indica que el bucket pertenece a tu organización. La cuenta de
  Procy es la misma para todas las organizaciones. Sin la etiqueta, cualquiera que conozca el nombre de tu bucket podría
  intentar usarlo a través de Procy. Procy lee la etiqueta antes de añadir la ubicación, y otra vez antes de dar un
  acceso nuevo a un dispositivo. Si falta la etiqueta o indica otra organización, Procy no usa el bucket.

Concede los roles en el bucket, no en el proyecto, para que la cuenta de Procy llegue solo a este bucket. Para quitar el
acceso a Procy, elimina las dos asignaciones de roles.

## Ubicaciones de solo añadir {#add-only-locations}

En una ubicación con **Los dispositivos solo pueden añadir archivos**, los dispositivos reciben un acceso que puede
añadir y leer archivos, pero nunca cambiarlos ni borrarlos. Así, un dispositivo comprometido, o un programa en él que
falla, no puede borrar ni sobrescribir las copias de seguridad que ya están en el bucket.

Las copias antiguas las borra el servidor de Procy, con el acceso propio de la ubicación, nunca un dispositivo. El
acceso del servidor nunca se envía a un dispositivo.

Cada copia de seguridad, copia o unidad en la nube de una ubicación de solo añadir tiene acceso solo a su propia
carpeta. Así varios dispositivos pueden compartir una ubicación, y ninguno puede leer las copias de seguridad de otro
dispositivo ni añadir nada a ellas. Un elemento con la carpeta vacía (la raíz de la ubicación) llega igualmente a toda
la ubicación: da a cada uno su propia carpeta.

Una ubicación de solo añadir necesita su propia carpeta en el bucket. Otra ubicación de almacenamiento de la
organización en el mismo bucket no puede tener la misma carpeta, una dentro de ella ni una que la contenga, sea de solo
añadir o no. El almacenamiento compartido no puede estar en una ubicación de solo añadir.

**Comprobar acceso** en una ubicación de solo añadir comprueba, además de la lectura y la escritura:

* **Los dispositivos no pueden borrar archivos, como debe ser**: Procy intentó borrar su archivo de prueba con el acceso
  de un dispositivo, y Google lo rechazó. Ese es el buen resultado.
* **Procy puede borrar las copias antiguas**: el acceso propio de la ubicación puede borrar. Si no puede, las copias
  antiguas se quedan en el bucket.
* **El bucket tiene la etiqueta de esta organización** (solo con la cuenta de Google de Procy).

Además de las copias de seguridad, una ubicación de solo añadir solo admite copias de subida con **Conservar**, copias de
descarga y unidades en la nube de solo lectura.

## Qué elementos son copias de seguridad {#which-entries-are-backups}

**Qué elementos son copias de seguridad** es un patrón para los elementos de **Carpeta**. Cada carpeta o archivo que
coincide es una copia de seguridad. Cada ejecución copia solo la más reciente, cuando está terminada. Las más antiguas
nunca se copian.

* `*` toma todos los elementos de la carpeta. Sirve para un programa que escribe cada copia de seguridad como un archivo
  o una carpeta propia, como `D:\Backups\2026-12-28.zip`.
* `*/nightly_*` toma los elementos cuyo nombre empieza por `nightly_`, una carpeta más abajo. Con la carpeta
  `/srv/backups`, son `/srv/backups/web/nightly_2026-12-28` y `/srv/backups/mail/nightly_2026-12-28`, pero no
  `/srv/backups/web/weekly_2026-12-27`.

Un patrón tiene hasta 4 partes, separadas por `/`. En cada parte, `*` equivale a cualquier carácter y `?` a un solo
carácter. Los enlaces nunca se toman, y los archivos de **Omitir archivos con el nombre** se dejan fuera. El formulario
muestra una ruta de ejemplo debajo del campo.

Para encontrar la copia de seguridad más reciente, el dispositivo mira las fechas de modificación de sus archivos. Un
archivo con fecha de más de 5 minutos en el futuro no cuenta, porque su fecha viene de un reloj equivocado. Si todas las
copias tienen fecha en el futuro, la ejecución falla con un mensaje sobre el reloj del dispositivo.

## Cuándo está terminada una copia de seguridad {#when-a-backup-is-finished}

Una copia de seguridad está terminada cuando nada en ella cambió durante **Terminada tras no cambiar durante**, 10
minutos por defecto: no se añadió ni quitó ningún archivo, y ninguno cambió de tamaño ni de fecha. Una copia que todavía
se está escribiendo espera hasta entonces. Si tus copias tardan y se pausan mientras se escriben, pon un tiempo más
largo.

Si una copia de seguridad cambia mientras se sube, la ejecución falla, y la siguiente lo vuelve a intentar.

Después de la subida, el servidor de Procy lista él mismo los archivos de la copia en el bucket y compara su número y
tamaño con lo que subió el dispositivo. Solo si coinciden la copia cuenta como completa. Si Procy no puede comprobarlo
por un motivo pasajero, como un error de Google, lo vuelve a intentar cada 2 minutos, durante 24 horas como máximo. Una
diferencia real hace fallar la ejecución en el acto.

## Cuándo se ejecuta {#when-it-runs}

Una copia de seguridad solo se ejecuta cuando lo indica una programación de tipo **Copia de seguridad**, o cuando alguien
hace clic en **Ejecutar ahora**. Nunca se ejecuta sola.

En el formulario, **Cuándo se ejecuta** ofrece:

* **Estos días**: a una hora en los días que elijas, como los martes, jueves y sábados a las 04:30.
* **Todos los días**: a una hora cada día.
* **Cron**: una [expresión cron](/docs/automation/schedules/#cron-expressions).
* **Solo «Ejecutar ahora»**: sin programación.

**Zona horaria** es por defecto tu propia zona horaria, o la hora del servidor. Las horas siguen el horario de verano de
esa zona. Ejecuta la copia de seguridad una hora o más después de que el dispositivo suela terminar de hacer su copia.

También puedes crear la programación en la página **Programaciones**: **Nueva programación** y luego **Copia de
seguridad** en **Qué ejecutar**. Allí escribes la zona horaria en la expresión cron, como
`CRON_TZ=America/Chicago 30 4 * * 2,4,6` (consulta [zonas horarias](/docs/automation/schedules/#time-zones)). Una
programación puede ejecutar una sola copia de seguridad, o la copia de seguridad de un perfil de dispositivos en todos
los dispositivos del perfil. Cada ejecución queda en el historial de ejecuciones de la programación.

Si la ejecución anterior sigue en curso cuando la programación vuelve a dispararse, esa ejecución de la programación se
omite. La ejecución omitida cuenta como fallida en cuanto la ejecución en curso se pidió hace más tiempo que el indicado
en **Enviar un correo a los administradores si no llegó ninguna copia en**, o 24 horas si las alertas están
desactivadas.

## Dispositivos sin conexión y subidas interrumpidas {#offline-devices-and-interrupted-uploads}

* **El dispositivo no tiene conexión** cuando toca la ejecución: la ejecución empieza cuando el dispositivo se conecta.
  La copia de seguridad muestra **Esperando al dispositivo**.
* **La conexión se corta** durante la subida, o se reinicia el dispositivo o el cliente: los archivos grandes siguen
  donde se quedaron. Procy lo vuelve a intentar cada 5 minutos hasta que la copia está completa.
* **Nada nuevo**: si una ejecución anterior ya copió la copia más reciente, la ejecución termina como **Nada nuevo**.
* **Un archivo en el bucket con otro contenido**: si un archivo de la copia ya está en el bucket con un contenido
  distinto, la ejecución falla. Procy nunca lo reemplaza.

## Qué se conserva {#what-is-kept}

**Qué se conserva** decide cuáles de las copias completas se quedan en el bucket. Procy se guía por la hora a la que
cada copia llegó completa al bucket, no por las fechas del dispositivo: esa hora decide cuál es la copia más reciente y
a qué semana pertenece.

* **Una por semana, de las últimas** tantas **semanas**: la copia más reciente de cada semana, para ese número de las
  semanas más recientes que tienen una copia, incluida esta. Las semanas empiezan el lunes, en UTC. El valor
  predeterminado es una por semana, de las últimas 4 semanas.
* **Además las últimas** tantas **copias**: las más recientes, sea de la semana que sea. Con 0 semanas, pon aquí 1 o
  más.

Una copia puede contar para ambas cosas. La copia más reciente siempre se conserva. Si la programación se ejecuta más de
una vez por semana, la copia más nueva reemplaza a la anterior de esa semana cuando está completa.

Procy borra el resto justo después de que una copia nueva esté completa, y solo entonces. Así, cuando las copias dejan
de llegar, no se borra nada.

* **Solo lo que copió Procy.** Procy solo borra las copias que copió él mismo, en la carpeta propia de la copia de
  seguridad. Los demás archivos del bucket nunca se tocan.
* **Eliminar una copia de seguridad, o cambiar su ubicación o su carpeta,** no borra nada en el bucket.
* **Un borrado que falla** se vuelve a intentar. Cada borrado queda en el registro de auditoría.

### Más pequeña de lo habitual {#smaller-than-usual}

Si la copia más reciente tiene menos de la mitad del tamaño de la copia más grande conservada desde la última aceptada,
la copia de seguridad muestra **Más pequeña de lo habitual**, y los administradores reciben un correo. Así se detecta
también una copia que se encoge un poco en cada ejecución. Procy conserva la copia nueva, pero no borra nada hasta que
llegue una copia del tamaño habitual.

Comprueba que el dispositivo la hizo bien, por ejemplo que no faltaba nada. Si está bien, haz clic en **Aceptar** en la
página de la copia de seguridad: Procy vuelve a conservar y borrar las copias como siempre.

## Alertas {#alerts}

Los correos van a los administradores de la organización, en su idioma, una vez cada vez:

* **Con retraso**: no llegó ninguna copia completa durante **Enviar un correo a los administradores si no llegó ninguna
  copia en**. Se cuenta desde la última copia completa o, antes de la primera, desde que se añadió o reanudó la copia de
  seguridad.
* **Más pequeña de lo habitual**: consulta [más arriba](#smaller-than-usual).
* **Vuelven a llegar**: las copias completas vuelven a llegar después de un retraso.

El formulario sugiere el mayor tiempo entre dos ejecuciones de la programación, más un día: 192 horas para una
programación semanal. Una copia de seguridad en pausa no envía correos.

## Restaurar una copia de seguridad {#restore-a-backup}

Procy no restaura copias de seguridad. Descarga una copia del bucket con `gcloud`, o en la consola de Google Cloud.

En la página de la copia de seguridad, **Copias de seguridad en el bucket** enumera cada copia y su nombre. En el bucket,
está en la carpeta de la ubicación, luego en la carpeta de la copia de seguridad y luego con su nombre:

```shell
gcloud storage ls gs://example-backups/web-01/Nightly/
gcloud storage cp --recursive gs://example-backups/web-01/Nightly/nightly_2026-12-28 ./restore/
```

Una copia que Procy borró en los últimos 7 días se puede recuperar con la eliminación temporal:

```shell
gcloud storage ls --soft-deleted gs://example-backups/web-01/Nightly/**
gcloud storage restore gs://example-backups/web-01/Nightly/nightly_2026-12-14/** --async
```

{{< hint type=important >}}
**Prueba a restaurar.** Una copia de seguridad solo vale lo que vale su restauración. De vez en cuando, descarga una
copia en otra máquina y comprueba que el programa que la hizo puede leerla.
{{< /hint >}}

## Estados {#states}

| Estado | Significado |
| --- | --- |
| **Al día** | llegó la última copia |
| **En ejecución** | buscando la copia más reciente y subiéndola |
| **Esperando al dispositivo** | la ejecución empieza cuando el dispositivo esté en línea |
| **Con retraso** | no llegó ninguna copia completa a tiempo. ¿El dispositivo sigue haciendo copias en la carpeta? |
| **Error** | la última ejecución falló; el mensaje dice por qué |
| **Más pequeña de lo habitual** | consulta [más pequeña de lo habitual](#smaller-than-usual) |
| **En pausa** | las programaciones la omiten y no se envían alertas hasta que se reanude |
| **Necesita actualizar el cliente** | el cliente de Procy del dispositivo es anterior a 0.50.0 |
| **Nunca se ejecutó** | todavía no llegó ninguna copia |

El menú de la copia de seguridad tiene **Ejecutar ahora**, **Pausa** y **Reanudar**, **Editar** y **Eliminar**.
**Eliminar** deja de copiar. Las copias ya copiadas se quedan en el bucket. Una copia de seguridad que ejecuta una
programación no se puede eliminar hasta que la programación se elimine o se cambie.

**Ejecutar ahora** no es posible mientras la copia de seguridad está en pausa. **Pausa** termina una ejecución en curso,
como fallida.

## Copias de seguridad en perfiles de dispositivos {#backups-in-device-profiles}

Un [perfil de dispositivos](/docs/devices/device-profiles/#backups) puede dar una copia de seguridad a cada uno de sus
dispositivos. Después, añade para ella una programación de tipo **Copia de seguridad** en la página **Programaciones**:
se ejecuta en todos los dispositivos del perfil.

## Solución de problemas {#troubleshooting}

| Mensaje o síntoma | Qué hacer |
| --- | --- |
| «El bucket aún no tiene la etiqueta de tu organización» (`bucket_not_marked`) | ejecuta el comando de la etiqueta que muestra el sitio web y guarda otra vez |
| La copia de seguridad del dispositivo dice que el bucket no está marcado como de esta organización | la etiqueta se quitó más tarde. Vuelve a ponerla |
| «Este servidor no ofrece la cuenta de Google de Procy para las ubicaciones de almacenamiento.» | usa una clave de cuenta de servicio, o consulta [los ajustes del servidor](/docs/self-hosting/fine-tuning-the-server/#locations-without-a-key) |
| No hay ubicación que elegir | hace falta una ubicación con **Los dispositivos solo pueden añadir archivos** activado. Actívalo, o añade una |
| "… is in the bucket with other content; it isn't replaced" | ya hay un archivo con ese nombre en esa carpeta. Elige otra **Carpeta en la ubicación** |
| "nothing in … matches …" | ningún elemento coincide con **Qué elementos son copias de seguridad**. Compara carpeta y patrón con el ejemplo del formulario |
| "every set is dated in the future …" | el reloj del dispositivo, o las fechas de los archivos de la copia, están mal. Pon el reloj en hora |
| "the newest set, …, has no files" | el elemento más reciente es una carpeta vacía. Comprueba que las copias de seguridad del dispositivo funcionan |
| **Necesita actualizar el cliente** | [actualiza el cliente](/docs/devices/client-pairing/#updating-clients) a 0.50.0 o posterior. Hasta entonces, la copia de seguridad se guarda pero no se ejecuta |
| **Con retraso** | comprueba que el dispositivo sigue escribiendo copias en la carpeta y que la programación se ejecuta |
| **Más pequeña de lo habitual** | comprueba la copia más reciente y luego haz clic en **Aceptar**, o espera a una copia del tamaño habitual |
| «Procy no puede borrar archivos: las copias antiguas se quedarán» | da a la cuenta de Procy Storage Object Admin (con clave: Storage Object User) |
| Rechazado: «No lo permite la configuración de este dispositivo» | la carpeta o el bucket no están permitidos en los [ajustes `[storage]`](/docs/devices/cloud-storage/#what-the-device-refuses) del dispositivo |

El registro del dispositivo tiene los detalles: consulta [registros](/docs/devices/cloud-storage/#logs).

## Quién puede {#who-may}

Todos los que pueden ver un dispositivo ven sus copias de seguridad. Solo los administradores las añaden, cambian,
ejecutan, pausan, aceptan y eliminan, y crean programaciones de tipo **Copia de seguridad**. Consulta
[permisos](/docs/hosted/permissions-model/#cloud-storage).

## A través de la API {#through-the-api}

Consulta la [referencia de la API](/docs/api/) (*Cloud Storage*):

| Endpoint | Qué hace |
| --- | --- |
| `GET`, `POST /backups`; `GET`, `PUT`, `DELETE /backups/{id}` | copias de seguridad |
| `POST /backups/{id}/run`, `/pause`, `/resume`, `/accept` | Ejecutar ahora, Pausa, Reanudar, Aceptar |
| `GET /backups/{id}/runs` | las últimas 100 ejecuciones, la más reciente primero |
| `GET /backups/{id}/sets` | las copias que copió Procy, la más reciente primero |
| `POST /schedules` con `"type": "backup"` | una programación que ejecuta una copia de seguridad |

```shell
curl -s -u 'you@example.com:<api-token>' -X POST https://procy.sh/api/v1/backups/<backup-id>/run
```
