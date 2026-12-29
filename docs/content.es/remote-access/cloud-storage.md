---
title: "Almacenamiento en la nube"
weight: 8
slug: cloud-storage
source_hash: 857f04d41eae580312cb3401fce77945e1f241e7a897bb1013985be8c9f17628
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** El almacenamiento en la nube es nuevo. Necesita la versión 0.44.0 o posterior del cliente de Procy en el
dispositivo, y del servidor de Procy si lo alojas tú mismo. Guarda una copia de seguridad de los archivos importantes y
[avísanos](https://github.com/pohcee/procy-server/issues) si algo falla.
{{< /hint >}}

El almacenamiento en la nube conecta un dispositivo con un bucket de tu propio Google Cloud Storage. Hace dos cosas:

* **Copias.** Copia una carpeta de un dispositivo, o una unidad compartida de su red, a un bucket. En un sentido, o en
  ambos sentidos con eliminaciones. Las copias se ejecutan de forma programada, y la primera puede ser muy grande.
* **Unidades en la nube.** Crea en el dispositivo una letra de unidad o una carpeta cuyo contenido es un bucket. Los
  programas del dispositivo abren y guardan archivos allí como en un disco local. Una caché en el disco del dispositivo
  hace que guardar sea rápido.

Ambas se configuran en el sitio web, en la pestaña **Archivos → Almacenamiento en la nube** del dispositivo. El trabajo lo hace el dispositivo. Para
dar las mismas copias y unidades en la nube a muchos dispositivos a la vez, usa un [perfil de dispositivos](/docs/devices/device-profiles/#cloud-storage).

Para copiar las copias de seguridad que un dispositivo ya hace, y conservar una por semana, consulta [copias de
seguridad](/docs/devices/backups/). Una copia mantiene una carpeta entera al día con el bucket; una copia de seguridad
copia solo la copia de seguridad más reciente de una carpeta, según una programación, y allí los dispositivos no pueden
borrar nada.

Para un único lugar de almacenamiento que compartan todos los sitios y todas las personas de la organización, y que las
personas también abren como unidad en su propio ordenador, consulta el [almacenamiento
compartido](/docs/remote-access/shared-storage/). Las copias y unidades en la nube también pueden ir a él.

## Adónde van tus archivos {#where-your-files-go}

```text
 site                                                         Google Cloud
┌───────────────────────────────────────────┐               ┌───────────────────┐
│ device: Procy client ── folder / NAS      │ ── HTTPS ───▶ │ your bucket       │
│           └─ cloud drive (Z:)             │ ◀── direct ──▶│                   │
└─────────────▲─────────────────────────────┘               └───────────────────┘
              │ settings, short-lived access, status
       ┌──────┴──────┐
       │ Procy       │  never receives file contents
       └─────────────┘
```

El contenido de los archivos va directamente entre tu dispositivo y tu bucket de Google Cloud Storage; los servidores de
Procy nunca lo reciben. Procy guarda el nombre del bucket, los ajustes, el estado que informa el dispositivo, las rutas
de archivo de los mensajes de error y, si lo eliges, la clave de la cuenta de servicio, cifrada.

Por eso, una primera copia grande avanza a la velocidad de la propia conexión a internet del sitio, y no cuenta para tu
transferencia de Procy. El bucket te lo factura Google.

## Nombres {#names}

| Nombre | Qué es |
| --- | --- |
| **Ubicación de almacenamiento** | un bucket, con una carpeta opcional dentro, y cómo acceden a él los dispositivos. Se configura una vez por organización |
| **Copia** | una carpeta o unidad compartida de un dispositivo, copiada de forma programada a una carpeta de una ubicación de almacenamiento |
| **Unidad en la nube** | una carpeta de una ubicación de almacenamiento que aparece como unidad o carpeta en un dispositivo |
| **Ubicación de solo añadir** | una ubicación de almacenamiento donde los dispositivos pueden añadir y leer archivos, pero nunca cambiarlos ni borrarlos. Las [copias de seguridad](/docs/devices/backups/) necesitan una |

## Configurar un bucket {#set-up-a-bucket}

Necesitas un proyecto de Google Cloud con facturación y el comando
[`gcloud`](https://cloud.google.com/sdk/docs/install). Procy no crea buckets. Los ejemplos usan el proyecto
`example-project` y el bucket `example-archive`.

### 1. Crear el bucket {#1-create-the-bucket}

```shell
gcloud storage buckets create gs://example-archive --project=example-project \
  --location=europe-west1 --uniform-bucket-level-access
```

Elige una ubicación cercana a tus dispositivos: el tráfico entre regiones, y hacia internet, cuesta más.

### 2. Conservar los archivos eliminados durante un tiempo {#2-keep-deleted-files-for-a-while}

Una copia en ambos sentidos, una copia con **Replicar** y una unidad en la nube eliminan archivos en el bucket cuando se
eliminan en el dispositivo. Asegúrate de que un error se pueda deshacer:

* La **eliminación temporal** (soft delete) conserva los archivos eliminados durante un número de días. Google la activa
  en los buckets nuevos, durante 7 días, salvo que tu organización lo haya cambiado. Para definirla tú mismo:

  ```shell
  gcloud storage buckets update gs://example-archive --soft-delete-duration=14d
  ```

* El **control de versiones de objetos** conserva además las versiones que tenía un archivo antes de ser reemplazado.
  Añade una regla de ciclo de vida que elimine las versiones antiguas pasado un tiempo, o se conservarán, y se
  facturarán, para siempre.

  ```shell
  gcloud storage buckets update gs://example-archive --versioning
  ```

**Comprobar acceso**, en el sitio web, muestra durante cuánto tiempo se pueden recuperar los archivos eliminados.

### 3. Dar acceso {#3-give-access}

Elige cómo acceden los dispositivos al bucket. No puedes combinar varias formas en una ubicación de almacenamiento, pero
puedes tener varias ubicaciones para el mismo bucket.

| Acceso | Procy guarda | El dispositivo recibe |
| --- | --- | --- |
| **Clave de cuenta de servicio** (el valor predeterminado) | la clave, cifrada en el [almacén seguro](/docs/automation/vault/) de la organización | solo tokens que duran una hora y solo sirven en este bucket y carpeta |
| **La cuenta de Google de Procy** | nada secreto: das acceso al bucket a la propia cuenta de Google de Procy | los mismos tokens cortos que con una clave |
| **El acceso propio del dispositivo** | nada secreto | nada de Procy: usa credenciales de Google que ya tiene |

**Con una clave de cuenta de servicio**, crea una cuenta de servicio, dale acceso al bucket y crea una clave:

```shell
gcloud iam service-accounts create procy-storage --project=example-project \
  --display-name="Procy cloud storage"

gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com \
  --role=roles/storage.objectUser

# Opcional: permite que Comprobar acceso lea el ajuste de eliminación temporal del bucket
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:procy-storage@example-project.iam.gserviceaccount.com \
  --role=roles/storage.legacyBucketReader

gcloud iam service-accounts keys create procy-storage.json \
  --iam-account=procy-storage@example-project.iam.gserviceaccount.com
```

Concede el rol en el bucket, no en el proyecto, para que la clave abra solo este bucket. Sube `procy-storage.json` en el
paso siguiente y luego elimina el archivo. Si tu organización no permite claves de cuentas de servicio, usa la cuenta
de Google de Procy o el acceso propio del dispositivo.

**Con la cuenta de Google de Procy**, no guardas ninguna clave. El sitio web solo muestra esta opción si el servidor la
ofrece. Muestra el correo de la cuenta y los comandos que hay que ejecutar, con tu bucket y tu organización ya puestos:

```shell
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:<Procy's account> --role=roles/storage.objectAdmin
gcloud storage buckets add-iam-policy-binding gs://example-archive \
  --member=serviceAccount:<Procy's account> --role=roles/storage.legacyBucketReader
gcloud storage buckets update gs://example-archive --update-labels=procy-organization=<organization id>
```

La cuenta de Procy es la misma para todas las organizaciones. Por eso el bucket debe llevar la etiqueta
`procy-organization=<organization id>`, que indica que pertenece a tu organización: ninguna otra organización puede usar
tu bucket a través de Procy. Procy lee la etiqueta antes de añadir la ubicación y antes de dar un acceso nuevo a un
dispositivo. Consulta [acceso sin clave](/docs/devices/backups/#access-without-a-key).

**Con el acceso propio del dispositivo**, el dispositivo usa, en este orden:

1. el archivo de clave de `google_credentials` de sus [ajustes `[storage]`](/docs/devices/cloud-storage/);
2. el archivo que indica la variable de entorno `GOOGLE_APPLICATION_CREDENTIALS` del cliente de Procy;
3. las credenciales predeterminadas de aplicación de gcloud (`gcloud auth application-default login`) de la cuenta con la que se ejecuta el cliente;
4. en una VM de Google Cloud, la cuenta de servicio de la VM. La VM necesita el ámbito de acceso a almacenamiento "Read Write" o "Full".

Concede a esa cuenta `roles/storage.objectUser` en el bucket, o `roles/storage.objectViewer` si solo descarga. Procy no
puede comprobar este acceso por ti: cada copia y unidad en la nube muestra lo que encontró el dispositivo.

{{< hint type=warning >}}
**El acceso propio del dispositivo presta su identidad de Google a tus administradores.** Los administradores de la
organización pueden configurar en el dispositivo una copia o una unidad en la nube para cualquier bucket al que llegue
la cuenta del dispositivo, no solo los que tenías en mente. Limítalo con `allowed_buckets` en los [ajustes
`[storage]`](/docs/devices/cloud-storage/#the-settings) del dispositivo, y da a la cuenta del dispositivo roles solo en
los buckets que necesita.
{{< /hint >}}

### 4. Añadir la ubicación de almacenamiento {#4-add-the-storage-location}

**Ajustes → Almacenamiento en la nube → Añadir ubicación**. Introduce:

* **Nombre**, como "Archivo".
* **Bucket**: su nombre, `example-archive`.
* **Carpeta en el bucket** (opcional): los dispositivos solo ven esta carpeta, como `procy/`. Déjala vacía para todo el bucket.
* **Acceso**: sube el archivo de clave, elige la cuenta de Google de Procy o elige el acceso propio del dispositivo.
* **Los dispositivos solo pueden añadir archivos** (opcional): consulta [ubicaciones de solo añadir](#add-only-locations).

La clave no se vuelve a mostrar nunca. Para reemplazarla, sube una nueva. Con una clave o con la cuenta de Google de
Procy, Procy comprueba entonces el acceso: lista la carpeta, escribe y elimina en ella un archivo de 1 byte
`.procy-check-…` y lee el ajuste de eliminación temporal del bucket. Muestra cuáles de estas operaciones funcionaron.
**Comprobar acceso**, en el menú de la ubicación, lo vuelve a hacer.

Cambiar el bucket o la carpeta de una ubicación, y eliminarla, se rechaza mientras haya copias o unidades en la nube que la usen. El mensaje las enumera.

**Una ubicación de almacenamiento es la frontera entre sitios.** Cada dispositivo con una copia o unidad en la nube en
una ubicación puede leer y escribir todo lo que hay bajo la carpeta de la ubicación, no solo la carpeta de su propia
copia: los tokens que crea Procy se limitan al bucket y la carpeta de la ubicación. Los dispositivos que solo descargan
o que solo tienen unidades de solo lectura en ella reciben acceso de solo lectura. Para mantener separados sitios o
departamentos, da a cada uno su propia ubicación, con su propia carpeta (o bucket), como `site-1/` y `site-2/`. En una
[ubicación de solo añadir](#add-only-locations), cada elemento llega solo a su propia carpeta.

### Ubicaciones de solo añadir {#add-only-locations}

Con **Los dispositivos solo pueden añadir archivos**, los dispositivos reciben un acceso que puede añadir y leer
archivos, pero nunca cambiarlos ni borrarlos. Un dispositivo comprometido no puede dañar lo que ya hay en el bucket.
Funciona con una clave y con la cuenta de Google de Procy, no con el acceso propio del dispositivo.

Las [copias de seguridad](/docs/devices/backups/) necesitan una ubicación así. Además de las copias de seguridad, solo
admite copias de subida con **Conservar**, copias de descarga y unidades en la nube de solo lectura. Las copias que
borran o cambian archivos en el bucket, y las unidades que escriben, no pueden usarla. **Comprobar acceso** también
intenta borrar su archivo de prueba con el acceso de un dispositivo: **Los dispositivos no pueden borrar archivos, como
debe ser** es el buen resultado.

En una ubicación de solo añadir, cada copia, unidad en la nube o copia de seguridad tiene acceso solo a su propia
carpeta, no a toda la ubicación. Así los dispositivos pueden compartir la ubicación sin leer las copias de seguridad de
los demás. Un elemento cuya carpeta es la raíz de la ubicación llega igualmente a toda la ubicación: da a cada uno su
propia carpeta.

Una ubicación de solo añadir no puede compartir su carpeta con otra ubicación de almacenamiento de la organización en el
mismo bucket: ni la misma carpeta, ni una dentro de ella, ni una que la contenga. El [almacenamiento
compartido](/docs/remote-access/shared-storage/) no puede estar en una ubicación de solo añadir.

## Copias {#copies}

Abre el dispositivo y su pestaña **Archivos → Almacenamiento en la nube**, y haz clic en **Añadir copia**.

| Ajuste | Opciones | Valor predeterminado |
| --- | --- | --- |
| **Desde** | una carpeta del dispositivo (`D:\Exports`, `/srv/exports`, `\\nas01\exports`), o una unidad compartida guardada y una carpeta dentro de ella | — |
| **Hacia** | una ubicación de almacenamiento, o el [almacenamiento compartido](/docs/remote-access/shared-storage/#copies-and-cloud-drives-on-devices), y una carpeta dentro de ella | `<device name>/<last part of the folder>/` (en el almacenamiento compartido, `devices/<device name>/<last part of the folder>/`), o una libre ([más abajo](#one-folder-one-writer)) |
| **Dirección** | **Subir** (dispositivo → bucket), **Descargar** (bucket → dispositivo), **En ambos sentidos** | Subir |
| **Eliminaciones** (en un sentido) | **Conservar**: lo borrado en origen sigue al otro lado. **Replicar**: se borra allí si lo copió esta copia | Conservar |
| **Si ambos lados cambiaron un archivo** | **Conservar ambos**, **Gana el más reciente**, **Gana el dispositivo**, **Gana el bucket** | Conservar ambos |
| **Comprobar cada** | de 1 minuto a 24 horas | 5 minutos |
| **Solo durante una franja diaria** | desde y hasta, en la hora local del dispositivo, como de 20:00 a 06:00 | siempre |
| **Límite de velocidad** | Mbit/s | sin límite |
| **Omitir archivos con el nombre** | un patrón por línea; `*` equivale a cualquier texto | `~$*`, `*.tmp`, `Thumbs.db`, `desktop.ini`, `.DS_Store` |
| **Detenerse y preguntar si una ejecución eliminaría más del** | un porcentaje de los archivos | 25 % |

Cada copia muestra su estado, su última ejecución, los archivos y bytes sincronizados, cuántos conflictos guardó y los
errores de su última ejecución (hasta 20 rutas). Su menú tiene **Ejecutar ahora**, **Pausa** y **Reanudar**, **Editar**
y **Eliminar**.

**Eliminar** detiene la copia. No elimina nada, ni en el bucket ni en el dispositivo. El dispositivo conserva el índice
de la copia durante 7 días, por si vuelve.

### Una carpeta, un escritor {#one-folder-one-writer}

En una ubicación de almacenamiento, dos copias o unidades en la nube no pueden usar la misma carpeta, ni una dentro de
la otra (`a/` y `a/b/`; la raíz de la ubicación contiene todas las carpetas), cuando al menos una de ellas escribe en el
bucket: una copia de subida o en ambos sentidos, o una unidad en la nube que no es de solo lectura. Se sobrescribirían y
eliminarían los archivos la una a la otra. Esto vale para todos los dispositivos de la organización. Las copias de
descarga y las unidades de solo lectura pueden compartir carpeta.

Añadir o editar una copia o unidad así se rechaza, con un mensaje que enumera las copias y unidades que lo impiden.
Elige otra carpeta. La carpeta predeterminada de una copia nueva evita las carpetas ocupadas: si `web-01/Exports/` está
ocupada, pasa a ser `web-01/Exports 2/`, luego `web-01/Exports 3/`. No puede evitar una unidad en la nube que escribe en
toda la ubicación, o en la carpeta del dispositivo (`web-01/`): da a esa unidad una carpeta propia, o acceso de solo
lectura.

### Dirección y eliminaciones {#direction-and-deletions}

* **Subir**: el bucket recibe lo que tiene el dispositivo. Un archivo cambiado en el bucket se reemplaza por la versión
  del dispositivo la próxima vez que Procy compara el bucket entero (consulta [copias grandes](#large-copies)). Los
  archivos que solo están en el bucket se conservan, salvo que se copiaran allí desde el dispositivo y después se
  eliminaran en él, con **Replicar**.
* **Descargar**: el dispositivo recibe lo que tiene el bucket. Lo mismo, en el otro sentido.
* **En ambos sentidos**: los cambios en cualquiera de los lados pasan al otro, también las eliminaciones. Es una
  sincronización bidireccional real, así que no tiene el ajuste Eliminaciones.

**Replicar** elimina en el destino solo los archivos que copió esta copia y que después se eliminaron en el origen. Los
archivos que nunca copió, como los que ya estaban antes en la carpeta del bucket o los que puso allí otra persona, nunca
se eliminan. Del mismo modo, una copia en ambos sentidos nunca elimina un archivo del que no tiene registro: un archivo
que solo está en un lado se copia al otro.

### En ambos sentidos: las reglas {#both-ways-the-rules}

Procy guarda, para cada archivo, el estado en el que ambos lados coincidieron por última vez. Una ejecución compara cada lado con él:

| Dispositivo | Bucket | Qué ocurre |
| --- | --- | --- |
| cambiado | sin cambios | se sube |
| sin cambios | cambiado | se descarga |
| cambiado | cambiado, con el mismo contenido | no se mueve nada |
| cambiado | cambiado | decide **Si ambos lados cambiaron un archivo** |
| nuevo | nuevo, distinto | decide **Si ambos lados cambiaron un archivo** |
| eliminado | sin cambios | se elimina en el bucket |
| sin cambios | eliminado | se elimina en el dispositivo |
| eliminado | cambiado | se descarga: un cambio gana a una eliminación |
| cambiado | eliminado | se sube |

Si ambos lados cambiaron un archivo:

| Opción | Qué ocurre |
| --- | --- |
| **Conservar ambos** | el archivo del dispositivo conserva su nombre en ambos lados; la versión del bucket se guarda a su lado (más abajo) |
| **Gana el más reciente** | se conserva en ambos lados la versión modificada en último lugar; la del dispositivo si las horas son iguales |
| **Gana el dispositivo** | se conserva en ambos lados la versión del dispositivo |
| **Gana el bucket** | se conserva en ambos lados la versión del bucket |

Con **Conservar ambos**, la versión del bucket se guarda en ambos lados como
`name (conflict, bucket, 2026-12-25 14.03).ext`. La hora es la hora local del dispositivo; se añaden `, 2`, `, 3`, etc.
cuando el nombre ya está ocupado.

**Gana el más reciente** compara las horas de modificación de los archivos, así que un dispositivo con el reloj mal elige al ganador equivocado.

Solo **Conservar ambos** conserva las dos versiones. Con las demás, la versión que pierde desaparece, salvo que el
bucket conserve las versiones eliminadas o antiguas (consulta el [paso 2](#2-keep-deleted-files-for-a-while)), o que el
dispositivo tenga una copia de seguridad.

### Retenido: una ejecución que eliminaría mucho {#held-a-run-that-would-delete-a-lot}

Una ejecución se detiene antes de cambiar nada, y la copia muestra **Retenido**, cuando:

| Motivo | Qué vio Procy |
| --- | --- |
| Falta la carpeta de origen | la carpeta no está, pero antes se copiaron archivos. Puede que se haya desconectado un disco o una unidad compartida |
| La carpeta de origen está vacía | está ahí y vacía, y la ejecución eliminaría archivos en el otro lado |
| La carpeta del bucket está vacía | está vacía, y la ejecución eliminaría archivos en el dispositivo |
| Un índice nuevo | el índice de la copia es nuevo o se reconstruyó (consulta [copias grandes](#large-copies)), y la ejecución eliminaría archivos |
| Demasiadas eliminaciones | la ejecución eliminaría más del porcentaje definido de los archivos de la copia |
| El almacenamiento de Procy está lleno | la copia sube al [almacenamiento compartido en el almacenamiento de Procy](/docs/remote-access/shared-storage/#the-size-limit-procy-storage), que ha superado su límite de tamaño. Vuelve a empezar sola en cuanto hay espacio; no hay **Continuar** |

Una carpeta de origen o del bucket vacía retiene una ejecución que eliminaría archivos, sea lo que sea lo que registre
el índice. La primera ejecución tras un índice nuevo o reconstruido nunca elimina nada sin **Continuar**. Una ejecución
que elimina 10 archivos o menos nunca se retiene por el porcentaje. Un porcentaje de 0 o 100 desactiva esa comprobación;
las demás siguen reteniendo.

Revisa lo que ha pasado. Si las eliminaciones son correctas, haz clic en **Continuar**: la ejecución sigue, esta vez.
**Cancelar y pausar** pausa la copia y no elimina nada. Si se trata de demasiadas eliminaciones, subir el porcentaje en
**Editar** permite que también siga la siguiente ejecución.

### La franja diaria {#the-daily-window}

Una ejecución solo empieza dentro de la franja. Los archivos que se están copiando cuando se cierra la franja se
terminan; el resto espera a la siguiente franja. **Ejecutar ahora** fuera de la franja también espera a ella. Sin
franja, la copia se ejecuta en cualquier momento.

### Copias grandes {#large-copies}

Las copias están hechas para carpetas con muchos archivos y para primeras copias de terabytes.

* **Nada se copia dos veces.** Un archivo con el mismo tamaño y contenido (CRC32C) en ambos lados nunca se transfiere.
  Así que, si el bucket ya tiene los archivos, por ejemplo de `gcloud storage rsync`, la primera ejecución solo los
  compara.
* **Las subidas interrumpidas continúan.** Los archivos de más de 8 MiB se suben por partes. Tras un reinicio del
  dispositivo o del cliente, o una conexión perdida, la subida continúa donde se detuvo, durante hasta seis días.
* **Los archivos sin cambios no se vuelven a leer.** El dispositivo guarda un índice de lo que copió. Un archivo cuyo
  tamaño y hora de modificación no han cambiado no se lee.
* **El bucket no se lista en cada ejecución.** Una copia de subida lista el bucket en su primera ejecución, luego una
  vez al día, tras una ejecución que no terminó limpiamente, y cuando el bucket rechazó una escritura porque algo cambió
  allí. Entretanto confía en su índice, así que una ejecución sobre un millón de archivos sin cambios no hace ninguna
  petición a Google. Las copias de descarga y en ambos sentidos listan el bucket en cada ejecución.
* **Los archivos que se están escribiendo esperan.** Un archivo cambiado en los últimos 10 segundos se deja para la siguiente ejecución.
* **Varios archivos a la vez.** 8 por defecto; el ajuste `max_parallel` del dispositivo lo cambia.
* **Contenido comprobado.** Cada subida lleva su CRC32C, así que Google rechaza un archivo que cambió por el camino. Las
  descargas se escriben en un archivo temporal `.procy-….tmp` junto al archivo, se comprueban y luego se renombran a su
  sitio. Nada del bucket que haya cambiado entretanto se sobrescribe: Procy vuelve a mirar en la siguiente ejecución.

El índice está en la carpeta de datos del dispositivo, `storage/copies/<copy id>`. Si se elimina, la siguiente ejecución
compara ambos lados por completo. Los archivos que ya son iguales no se vuelven a copiar, y esa ejecución no elimina
nada sin **Continuar**.

El uso de memoria no crece con el número de archivos. Un dispositivo de 32 bits puede copiar hasta unos 10 millones de archivos en una copia.

### Qué no se copia {#what-isnt-copied}

* **Los enlaces y los archivos especiales** (enlaces simbólicos, uniones de Windows, dispositivos y marcadores de
  posición de la nube que no se pueden leer) se dejan como están. Nunca se eliminan en ningún lado.
* **Los nombres que el otro lado no admite**, como `a:b.txt` en Windows, se omiten. Aparecen en los errores de la copia; nunca se cambian de nombre.
* **Los vínculos físicos y los permisos.** Un archivo con dos vínculos físicos se copia dos veces. Los archivos del
  bucket no tienen propietario ni permisos; los archivos que descarga el dispositivo reciben los valores predeterminados
  de la carpeta.
* **La hora de modificación se conserva**, en el `goog-reserved-file-mtime` del objeto, como hace `gcloud storage`.
* **Las carpetas vacías** se convierten en objetos `folder/` en el bucket, como las crea la consola de Google Cloud.
* **Los archivos omitidos** y los archivos temporales `.procy-*.tmp`.

### Una unidad compartida como origen {#a-shared-drive-as-the-source}

Una copia puede leer una unidad compartida que esté [guardada en la pestaña Unidades del
dispositivo](/docs/remote-access/drives/#save-a-shared-drive). El dispositivo recibe entonces la contraseña de la unidad
compartida para leerla. Va sellada para que solo este dispositivo pueda abrirla, solo se guarda en la memoria del
dispositivo y se descarta cuando se elimina la copia. El dispositivo lee el recurso compartido como lo hace la unidad:
firmado, cifrado cuando el servidor de archivos lo ofrece, nunca como invitado.

Si no quieres que el dispositivo reciba la contraseña, haz que el sistema operativo del dispositivo conecte el recurso
compartido y cópialo como carpeta: `\\nas01\exports`, o `/mnt/exports` en Linux. El cliente de Procy debe poder leerlo
con la cuenta con la que se ejecuta. En Windows es Local System, que accede a un recurso compartido con la propia cuenta
del equipo en un dominio.

## Unidades en la nube {#cloud-drives}

{{< hint type=note >}}
Las unidades en la nube funcionan en dispositivos Linux (amd64 y arm64) y Windows. Necesitan el programa `procy` junto
al cliente de Procy, que los instaladores colocan allí. Consulta [el lado del
dispositivo](/docs/devices/cloud-storage/#cloud-drives).
{{< /hint >}}

Abre el dispositivo y su pestaña **Archivos → Almacenamiento en la nube**, y haz clic en **Añadir unidad en la nube**.

| Ajuste | Opciones | Valor predeterminado |
| --- | --- | --- |
| **Ubicación de almacenamiento** | una ubicación de almacenamiento, o el almacenamiento compartido, y una carpeta dentro de ella | — |
| **Como letra de unidad** o **En una carpeta vacía** | Windows: `Z:` o carpeta vacía; Linux: carpeta vacía (`/mnt/archive`) | Windows: letra libre (abajo) |
| **Solo lectura** | sí o no | no |
| **Caché local**, **Como máximo** | cuánto del disco del dispositivo puede usar la caché, en GiB (1.024 MiB) | 10 GiB |
| **Dejar libre en el disco** | la caché deja libre en el disco al menos esta cantidad | 1 GiB |
| **Conservar los archivos sin usar durante** | los archivos que nadie ha abierto en este tiempo salen de la caché | 7 días |
| **Subir tras** | segundos que un archivo debe estar cerrado y sin cambios antes de subirse | 5 segundos |
| **Actualizar las listas de carpetas tras** | cuánto vale una lista de carpeta; los cambios de otros en el bucket aparecen pasado este tiempo | 60 segundos |
| **Para todos los usuarios del dispositivo** | activado: todas las cuentas del dispositivo la ven; desactivado: solo la del cliente de Procy | activado |

Si la carpeta no existe, se crea. En Windows, si no eliges nada, la unidad recibe la primera letra, de `Z:` hacia abajo,
que no tenga ninguna otra unidad en la nube del dispositivo. Procy no puede ver qué letras están ocupadas en el
dispositivo: elige una que no lo esté.

Cada unidad muestra si está montada (o por qué no), la caché que usa, los archivos pendientes de subir, los conflictos que guardó y sus últimos errores.

### Cómo se comporta {#how-it-behaves}

* **Lectura.** Los archivos se leen por partes, a medida que los programas las piden, y se guardan en la caché. Abrir un
  archivo de 10 GB para leer su primera página solo lee esa página.
* **Guardado.** Un archivo se guarda primero en la caché y se sube cuando lleva cerrado y sin cambios el tiempo de
  **Subir tras**. Los programas nunca esperan a la red.
* **Reinicios e interrupciones.** Los archivos que aún no se han subido se quedan en la caché, también cuando se
  reinicia el dispositivo o el cliente, y se suben cuando se vuelve a poder llegar al bucket. Los archivos que están en
  la caché se pueden seguir leyendo mientras no se puede llegar al bucket.
* **Cambiado por otra persona.** Si un archivo se cambió en el bucket después de que un programa del dispositivo lo
  leyera, el guardado no lo reemplaza: va a una copia a su lado con «conflict» en el nombre.
* **Carpetas.** Una carpeta es un nombre con el que empiezan los archivos que contiene, o un objeto `folder/`. Así, los
  buckets escritos por otros programas se ven bien. Cambiar el nombre de un archivo lo copia y elimina el antiguo.
  Cambiar el nombre de una carpeta cambia el de cada archivo que contiene, uno tras otro: durante un momento, otros ven
  algunos archivos con cada nombre.
* **Espacio.** La unidad muestra el espacio libre del disco de la caché. El bucket no tiene tamaño.
* **Quién la ve.** En Windows la unidad pertenece al servicio del cliente de Procy y todas las cuentas la ven, como una
  unidad de red. En Linux, **Para todos los usuarios** requiere `user_allow_other` en `/etc/fuse.conf`, o que el cliente
  se ejecute como root. Sin ello, solo la cuenta del cliente ve la unidad, y su estado lo indica. Los archivos aparecen
  como propiedad de la cuenta del cliente.

**Eliminar** espera hasta que se haya subido todo archivo pendiente, hasta 10 minutos, y luego quita la unidad. No se
elimina nada en el bucket. Los archivos que para entonces no se hayan podido subir se quedan en la carpeta de caché del
dispositivo.

### No sirve para todo {#not-for-everything}

No guardes esto en una unidad en la nube:

* bases de datos, discos de máquinas virtuales y archivos de datos de Outlook (`.pst`);
* archivos que varios programas o equipos escriben a la vez. Dos unidades en la nube sobre el mismo bucket no se bloquean archivos entre sí.

Cópialos en su lugar con la copia de seguridad del propio programa.

## La página Túneles {#the-tunnels-page}

La página **Túneles** también muestra las unidades y el almacenamiento en la nube:

* En el **mapa**, cada dispositivo muestra sus unidades conectadas, unidades en la nube y copias. Cada ubicación de
  almacenamiento es una nube a la derecha, con una línea hacia cada dispositivo que la usa. La línea se mueve mientras
  se copian o suben archivos, y es roja y discontinua cuando algo requiere atención. Haz clic en un dispositivo para ver
  sus unidades y copias, con botones para **Conectar unidad** y para abrir **Almacenamiento en la nube**.
* En la **lista**, elige **Unidades** para ver las unidades conectadas (quién las conectó, desde qué equipo), las
  unidades en la nube y las copias, por dispositivo. Cada una enlaza a su pestaña. También aparece el [almacenamiento
  compartido](/docs/remote-access/shared-storage/#open-drives) que las personas tienen abierto en sus ordenadores.

## Estados y solución de problemas {#states-and-troubleshooting}

### Estados de una copia {#states-of-a-copy}

| Estado | Significado |
| --- | --- |
| **Esperando al dispositivo** | el dispositivo aún no ha informado de la copia. Recibe los ajustes cuando está en línea |
| **En espera** | hasta la siguiente ejecución, o hasta que se abra la franja |
| **Analizando** | comparando el dispositivo con el bucket |
| **Copiando** | se están moviendo archivos; muestra cuántos y cuánto falta |
| **Al día** | la última ejecución terminó |
| **Retenido** | consulta [retenido](#held-a-run-that-would-delete-a-lot) |
| **En pausa** | alguien la pausó |
| **Error** | la ejecución falló; el mensaje dice por qué |
| **Rechazado** | el dispositivo no la aceptó; consulta más abajo |

### Estados de una unidad en la nube {#states-of-a-cloud-drive}

| Estado | Significado |
| --- | --- |
| **Montada** | en uso; indica cuántos archivos están pendientes de subir |
| **Montando** | iniciándose |
| **No montada** | el mensaje dice por qué |
| **Deteniendo** | subiendo lo pendiente antes de quitarse |

Cuando el dispositivo está sin conexión, ambas muestran su último informe, con su hora.

### Problemas frecuentes {#common-problems}

| Mensaje o síntoma | Qué hacer |
| --- | --- |
| "Actualiza el cliente de Procy en NAME a la versión 0.44.0 o posterior para usar el almacenamiento en la nube." | [Actualiza el cliente](/docs/devices/client-pairing/#updating-clients). Los clientes más antiguos siguen funcionando; simplemente no tienen almacenamiento en la nube |
| Rechazado: "No lo permite la configuración de este dispositivo" | no está en `allowed_paths` ni en `allowed_buckets`, es una carpeta protegida, o la recepción de archivos está desactivada. Consulta [el lado del dispositivo](/docs/devices/cloud-storage/#what-the-device-refuses) |
| Al guardar se indica que otra copia o unidad en la nube usa la misma carpeta | otra copia o unidad de la ubicación usa la misma carpeta, o una dentro o por encima de ella, y una de ellas escribe. Consulta [una carpeta, un escritor](#one-folder-one-writer) |
| Una copia de una unidad compartida se detuvo: contraseña incorrecta | espera a un cambio de contraseña, una edición de la copia o **Ejecutar ahora** |
| "NAME tiene el almacenamiento en la nube desactivado en su configuración" | `[storage] enabled = false` en su `rport.conf`, o un error en esa sección |
| Rechazado: unsupported | el dispositivo no puede ejecutar la unidad en la nube: no es Linux ni Windows, o no hay un `procy` válido junto al cliente |
| Rechazado por el servidor | ya no existe la ubicación o la unidad compartida, el almacén seguro está bloqueado o la clave no da token. El mensaje dice cuál |
| «El bucket aún no tiene la etiqueta de tu organización» | con la cuenta de Google de Procy: ejecuta el comando de etiqueta del sitio web y guarda de nuevo |
| Al guardar se indica que la ubicación de almacenamiento es de solo añadir | solo pueden usarla las copias de seguridad, las copias de subida con **Conservar**, las copias de descarga y las unidades de solo lectura. Consulta [ubicaciones de solo añadir](#add-only-locations) |
| 403 o "permission denied" de Google | la cuenta no tiene el rol en el bucket. **Comprobar acceso** muestra qué funciona |
| No puede escribir archivos | solo funcionan las copias de descarga y las unidades de solo lectura. Concede `roles/storage.objectUser`, no `objectViewer` |
| Retenido: falta la carpeta o está vacía | vuelve a conectar el disco o el recurso compartido. Pulsa **Continuar** solo si de verdad ahora está vacía |
| Algunos archivos aparecen como errores | nombres que el otro lado no admite, o archivos que estaban bloqueados. Los demás archivos se siguen copiando |
| Solo la cuenta del cliente ve la unidad (Linux) | añade `user_allow_other` a `/etc/fuse.conf` |

El registro del dispositivo tiene los detalles: consulta los [registros](/docs/devices/cloud-storage/#logs).

## Costes {#costs}

Google te factura el bucket: el almacenamiento, las operaciones (cada listado, lectura y escritura es una petición) y
los datos que salen de la red de Google o cruzan regiones. Subir datos a Google no tiene coste de transferencia;
descargarlos a un dispositivo sí. La eliminación temporal y las versiones antiguas se facturan como datos almacenados
mientras se conservan. Consulta los [precios de Google](https://cloud.google.com/storage/pricing).

Procy no transporta ninguno de los datos, así que el almacenamiento en la nube no cuesta nada en Procy y no cuenta para
tu [transferencia](/docs/hosted/billing-and-usage/).

Las copias mantienen bajo el número de peticiones a Google: una copia de subida lista el bucket una vez al día, no en
cada ejecución, y los archivos sin cambios no generan ninguna petición. Una copia de descarga o en ambos sentidos lista
su carpeta del bucket en cada ejecución, una petición por cada 1.000 archivos, así que elige un **Comprobar cada** más
largo para las copias grandes en ambos sentidos.

## Seguridad y privacidad {#security-and-privacy}

* **El contenido de los archivos va directamente entre tu dispositivo y tu bucket de Google Cloud Storage; los
  servidores de Procy nunca lo reciben.** Va cifrado con HTTPS por el camino.
* **La clave de la cuenta de servicio** se guarda cifrada en el almacén seguro de la organización y no se vuelve a
  mostrar nunca. Nunca va a un dispositivo. El servidor la usa para crear tokens que duran una hora y que Google limita
  al bucket y la carpeta de la ubicación: de solo lectura para las copias de descarga y las unidades de solo lectura.
* **La cuenta de Google de Procy** no necesita clave. Solo usa buckets que llevan la etiqueta de tu organización, y el
  servidor limita sus tokens al bucket y la carpeta de la ubicación, como con una clave.
* **Las ubicaciones de solo añadir** dan a los dispositivos tokens que pueden añadir y leer archivos, nunca cambiarlos
  ni borrarlos, y solo en la carpeta de su propio elemento.
* **La ubicación de almacenamiento es la frontera de seguridad.** Un dispositivo con cualquier copia o unidad en la nube
  en una ubicación puede leer y escribir todo lo que hay bajo la carpeta de la ubicación, no solo la carpeta de su
  propia copia o unidad (solo leer, si todo lo que tiene allí son copias de descarga y unidades de solo lectura). Usa
  una ubicación por sitio o carpeta para mantener los sitios separados.
* **El acceso propio del dispositivo** presta la identidad de Google del dispositivo a los administradores de la
  organización, para cualquier bucket al que llegue la cuenta del dispositivo. Limítalo con `allowed_buckets` en el
  dispositivo.
* **Secretos para un solo dispositivo.** Los tokens y las contraseñas de recursos compartidos se sellan con una clave
  que solo tiene el dispositivo (`storage.key` en su carpeta de datos). Los servidores de Procy que los transmiten no
  pueden abrirlos. El dispositivo los guarda solo en memoria.
* **El dispositivo también decide.** `[storage] enabled = false` en su `rport.conf` desactiva el almacenamiento en la
  nube (que está desactivado por defecto cuando los comandos remotos lo están), y `allowed_paths` y `allowed_buckets`
  limitan lo que puede configurar el sitio web. Las carpetas del sistema y las propias carpetas del cliente están
  siempre protegidas contra escritura. Consulta [el lado del dispositivo](/docs/devices/cloud-storage/).
* **Quién puede.** Todos los que pueden ver un dispositivo ven sus copias y unidades en la nube. Solo los
  administradores las añaden, cambian, ejecutan y eliminan. Solo los administradores con el permiso `vault` gestionan
  las ubicaciones de almacenamiento. Consulta los [permisos](/docs/hosted/permissions-model/#cloud-storage).
* **El registro de auditoría** recoge cada cambio en ubicaciones, copias y unidades, y cada **Ejecutar ahora**,
  **Pausa**, **Reanudar** y **Continuar**. Nunca recoge una clave, un token ni una contraseña.

Como con los comandos y los scripts, un administrador ya puede ejecutar cualquier cosa en un dispositivo. El
almacenamiento en la nube no cambia eso. Desactívalo en los dispositivos que nunca deban copiar archivos fuera.

## A través de la API {#through-the-api}

La API tiene todo lo que hace el sitio web. Consulta la [referencia de la API](/docs/api/) (*Cloud Storage*):

| Endpoint | Qué hace |
| --- | --- |
| `GET`, `POST /storage/locations`; `GET`, `PUT`, `DELETE /storage/locations/{id}` | ubicaciones de almacenamiento |
| `POST /storage/locations/{id}/check` | comprueba el acceso de una ubicación |
| `/backups` | [copias de seguridad](/docs/devices/backups/#through-the-api) |
| `GET /storage` | cada copia y unidad en la nube que puedes ver, con su estado |
| `GET /clients/{id}/storage` | las copias y unidades en la nube de un dispositivo, y si las admite |
| `GET`, `POST /clients/{id}/storage/copies`; `GET`, `PUT`, `DELETE …/copies/{copy_id}` | copias |
| `POST …/copies/{copy_id}/run`, `/pause`, `/resume`, `/continue` | Ejecutar ahora, Pausa, Reanudar, Continuar |
| `GET`, `POST /clients/{id}/storage/drives`; `GET`, `PUT`, `DELETE …/drives/{drive_id}` | unidades en la nube |

Una copia o unidad en la nube hacia el [almacenamiento compartido](/docs/remote-access/shared-storage/#through-the-api)
tiene el id de ubicación `shared`. `GET /storage/locations` no lo incluye.

```shell
curl -s -u 'you@example.com:<api-token>' -X POST \
  https://procy.sh/api/v1/clients/<client-id>/storage/copies/<copy-id>/run
```

## Desde la línea de comandos {#from-the-command-line}

[`procy`](/docs/api-and-cli/cli/#procy-storage) 1.15.0 o posterior:

```shell
procy storage locations          # las ubicaciones de almacenamiento y cómo acceden a ellas los dispositivos
procy storage list               # cada copia y unidad en la nube, con su estado
procy storage list file-server   # las de un dispositivo
procy storage run COPY           # inicia una copia ahora
procy storage pause COPY
procy storage resume COPY
procy storage continue COPY      # deja seguir una copia retenida
```

## Servidores autoalojados {#self-hosted-servers}

El almacenamiento en la nube está activado por defecto. El servidor necesita HTTPS saliente hacia Google para las
ubicaciones con clave. Consulta [almacenamiento en la nube](/docs/self-hosting/fine-tuning-the-server/#cloud-storage) en
los ajustes del servidor.

Si desactivas el almacenamiento en la nube en el servidor, o vuelves a un servidor anterior a 0.44, los dispositivos de
0.44 que se conectan a él detienen todas sus copias y unidades en la nube, también las que usan el acceso propio del
dispositivo. No se elimina nada: los índices de las copias y las cachés de las unidades se quedan en los dispositivos,
para cuando se vuelva a activar.
