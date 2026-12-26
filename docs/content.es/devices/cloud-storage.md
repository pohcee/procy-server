---
title: "Almacenamiento en la nube en un dispositivo"
weight: 27
slug: cloud-storage
source_hash: be75e65db2c7f6292dedda55292d2fb237caecb409eb9d6a1a36c5fea1bfd265
---
{{< toc >}}

{{< hint type=note >}}
**Beta.** El almacenamiento en la nube necesita la versión 0.44.0 o posterior del cliente de Procy.
{{< /hint >}}

El [almacenamiento en la nube](/docs/remote-access/cloud-storage/) copia carpetas de un dispositivo a un bucket de
Google Cloud Storage y crea unidades en la nube en él. Se configura en el sitio web, pero el trabajo lo hace el
dispositivo, y su `rport.conf` decide qué puede configurar el sitio web. Esta página trata del lado del dispositivo.

Las copias y unidades en la nube hacia el [almacenamiento compartido](/docs/remote-access/shared-storage/) de la
organización funcionan igual en el dispositivo: para él, el almacenamiento compartido es una ubicación de almacenamiento
más, con el id `shared`.

## Los ajustes {#the-settings}

El almacenamiento en la nube está en los clientes desde la 0.44.0. Lo configura la sección `[storage]` de `rport.conf`. Estos son los valores predeterminados:

```toml
[storage]
  ## Activado cuando [remote-commands] lo está (su valor predeterminado); con los comandos remotos desactivados,
  ## desactivado salvo que se ponga true
  #enabled = true
  ## Solo estas carpetas (con todo lo que contienen) se pueden copiar o usar para unidades en la nube. Sin definir: cualquiera.
  #allowed_paths = []
  ## Solo se pueden usar estos buckets, exactamente con este nombre. Sin definir: cualquiera.
  #allowed_buckets = []
  ## Un archivo de clave de Google, para ubicaciones de almacenamiento con el acceso propio del dispositivo
  #google_credentials = ''
  ## El programa procy que ejecuta las unidades en la nube, si no está junto a rport
  #procy_path = ''
  ## Archivos que una copia transfiere a la vez, de 1 a 64
  #max_parallel = 8
```

Reinicia el cliente tras un cambio. La sección solo puede aparecer una vez en el archivo; en Linux y Windows los
instaladores la colocan antes de `[file-reception]`.

| Ajuste | Qué hace |
| --- | --- |
| `enabled` | `false` lo desactiva: el sitio web no puede configurar nada aquí. Sin definir: activado, salvo con `[remote-commands] enabled = false` |
| `allowed_paths` | carpetas que pueden usar copias y unidades en la nube, con su contenido; `\\host\share` para recursos compartidos; `Z:`, una letra |
| `allowed_buckets` | los nombres de bucket que se pueden usar. Defínelo en los dispositivos que usan su propio acceso a Google (más abajo) |
| `google_credentials` | una ruta absoluta a un archivo de clave de Google, para [el acceso propio del dispositivo](/docs/remote-access/cloud-storage/#3-give-access). Al servidor solo se le informa de la ruta, nunca del archivo |
| `procy_path` | una ruta absoluta a `procy`, si no está junto al cliente |
| `max_parallel` | cuántos archivos transfiere una copia a la vez |

Con los comandos remotos desactivados, el almacenamiento en la nube también lo está, salvo que se defina `enabled = true`.

Con [el acceso propio del dispositivo](/docs/remote-access/cloud-storage/#3-give-access), los administradores de la
organización pueden usar cualquier bucket al que llegue la cuenta de Google del dispositivo. Indica los buckets en
`allowed_buckets`.

Con `allowed_buckets` definido, una copia o unidad en la nube hacia el [almacenamiento
compartido](/docs/remote-access/shared-storage/) se rechaza salvo que el bucket del almacenamiento compartido también
esté en la lista. El rechazo indica el bucket. En el almacenamiento compartido, los dispositivos solo llegan a las
carpetas de sus propias copias y unidades, con tokens del servidor, nunca con su propio acceso a Google. Un dispositivo
recibe un token para las carpetas que solo lee y otro para las carpetas en las que escribe. Si uno de ellos tuviera más
de 10 carpetas, cubre en su lugar la carpeta que las contiene todas, como `devices/<nombre del dispositivo>/`.

Un error en la sección, como una ruta relativa, desactiva el almacenamiento en la nube. Por lo demás, el cliente se
inicia y funciona como siempre, y su registro indica qué está mal.

### Permitir solo algunas carpetas {#allow-only-some-folders}

```toml
[storage]
  allowed_paths = ['D:\Exports', '\\nas01\exports', 'Z:']
  allowed_buckets = ['example-archive']
```

```toml
[storage]
  allowed_paths = ['/srv/exports', '/mnt/archive']
```

Con estos ajustes, una copia de `D:\Exports\2026` está permitida, una copia de `D:\Finance` no, y una unidad en la nube
solo puede usar la letra `Z:`. Una ruta se comprueba después de seguir los enlaces simbólicos y los `..`.

### Qué rechaza el dispositivo {#what-the-device-refuses}

El dispositivo comprueba cada copia y unidad en la nube que le envía el servidor. Las que rechaza aparecen como **Rechazado** en el sitio web, con el motivo:

| Rechazo | Por qué |
| --- | --- |
| **config**: "No lo permite la configuración de este dispositivo" | no está en `allowed_paths` ni en `allowed_buckets`, o está vetado (más abajo) |
| **disabled** | `[storage] enabled = false`, o la sección tiene un error |
| **unsupported** | una unidad en la nube en un dispositivo que no puede ejecutarla (consulta [unidades en la nube](#cloud-drives)) |
| **invalid** | un ajuste que el dispositivo no puede usar, como una franja mal formada |

Diga lo que diga `allowed_paths`, el dispositivo también rechaza:

* cualquier carpeta que sea, o contenga, la carpeta de datos del cliente, que guarda sus claves;
* como carpeta de la que lee una copia, una que sea o contenga la carpeta de datos del cliente o su archivo de configuración;
* una ruta que pase por una unión de Windows u otro punto de montaje;
* con `[file-reception] enabled = false`: las copias de descarga y en ambos sentidos, y las unidades en la nube que no
  son de solo lectura. El dispositivo no recibe entonces nada del almacenamiento en la nube, igual que no recibe
  archivos que se le envían;
* como carpeta en la que escribe una copia (copias de descarga y en ambos sentidos) o carpeta de una unidad en la nube:
  la raíz de un disco, como `C:\` o `/`, una carpeta protegida contra escritura (más abajo) y una carpeta que sea, esté
  dentro de o contenga una carpeta `protected` de [`[file-reception]`](/docs/automation/file-reception/).

Las carpetas protegidas contra escritura existen siempre, diga lo que diga `[file-reception]`:

| Sistema | Carpetas |
| --- | --- |
| Linux, Unix | `/etc`, `/boot`, `/bin`, `/sbin`, `/lib`, `/lib32`, `/lib64`, `/usr`, `/root`, `/var/spool/cron`, `/var/lib/rport` |
| Windows | la carpeta de Windows, `Program Files`, `Program Files (x86)`, `ProgramData\Microsoft\Windows\Start Menu` |

Y en todos los sistemas: la carpeta de datos del cliente, la carpeta de su archivo de configuración y, en Windows, la carpeta de instalación del cliente.

## Qué necesita el dispositivo {#what-the-device-needs}

Las **copias** funcionan en todos los sistemas en los que se ejecuta el cliente. El dispositivo necesita HTTPS hacia
`storage.googleapis.com` y, con su propio acceso, hacia `oauth2.googleapis.com` (consulta los [requisitos de
red](/docs/hosted/network-requirements/#cloud-storage)). Las copias usan el ajuste `proxy` de `[client]` del cliente o,
si no, el proxy del sistema.

El **almacenamiento compartido en el almacenamiento de Procy** tiene un límite de tamaño. Mientras está lleno, un
cliente 0.45.0 o posterior retiene sus copias que suben y las vuelve a iniciar solo en cuanto hay espacio. Los clientes
más antiguos reciben entonces acceso de solo lectura, y sus copias que suben muestran errores hasta que hay espacio.

Una copia de una unidad compartida guardada en Procy lee el recurso compartido por sí misma, por SMB, puerto 445, desde
el dispositivo. Si el servidor de archivos rechaza la contraseña guardada, el dispositivo deja de intentarlo, para que
la cuenta no se bloquee, hasta que se cambie la contraseña de la unidad compartida en Procy, se edite la copia o alguien
haga clic en **Ejecutar ahora**.

### Unidades en la nube {#cloud-drives}

Las unidades en la nube necesitan Linux en amd64 o arm64, o Windows, y el programa `procy` junto al cliente. Los
instaladores de Linux y Windows lo colocan allí (consulta [procy en un dispositivo](/docs/devices/procy-on-a-device/)).
El cliente inicia un `procy storage drive` por cada unidad en la nube, y lo vuelve a iniciar si se detiene.

* **Linux**: FUSE 3, el paquete `fuse3`. Los contenedores a menudo no tienen `/dev/fuse`, y entonces no se puede montar
  nada. El cliente se ejecuta como el usuario `rport`, así que la unidad es del usuario `rport`. Para una unidad que
  vean todas las cuentas, añade `user_allow_other` a `/etc/fuse.conf`. La carpeta de la unidad debe estar vacía, o ser
  una que el usuario `rport` pueda crear.
* **Windows**: el controlador WinFsp, que añade el instalador. La unidad pertenece al servicio del cliente (Local
  System), así que todas las cuentas del dispositivo la ven, como una unidad de red.

Cuando falta `procy` o es demasiado antiguo, la pestaña Almacenamiento en la nube del dispositivo lo indica, y las
copias siguen funcionando. Compruébalo en el dispositivo con:

```shell
procy storage capabilities
```

## Dónde guarda las cosas el dispositivo {#where-the-device-keeps-things}

En la carpeta de datos del cliente (`/var/lib/rport` en Linux, `C:\Program Files\rport\data` en Windows con el instalador):

| Ruta | Qué es |
| --- | --- |
| `storage.key` | la clave de secretos del dispositivo, creada al primer inicio (solo la lee el cliente). Sella los tokens y contraseñas |
| `storage/copies/<copy id>/` | el índice de cada copia: en qué coincidieron ambos lados por última vez, y las subidas en curso |
| `storage/drives/<drive id>/` | la caché de cada unidad en la nube, con los archivos que aún no se han subido |

* **No copies `storage.key` a otro dispositivo.** El cliente nunca la reemplaza por sí solo. Si se pierde, el cliente
  crea una nueva en el siguiente inicio, y el servidor envía secretos nuevos.
* **Eliminar el índice de una copia** hace que la siguiente ejecución compare ambos lados por completo. No se vuelve a
  copiar nada que sea igual en ambos lados, y esa ejecución no elimina nada sin **Continuar** en el sitio web.
* **El índice de una copia eliminada** se conserva durante 7 días, por si la copia vuelve.
* **La caché de una unidad en la nube** se quita con la unidad una vez que todo se ha subido. Si algo no se pudo subir, la caché se queda.

El dispositivo no guarda ninguna lista de sus copias y unidades. Tras un reinicio del cliente, vuelven a empezar cuando
el servidor las envía, justo después de que el cliente se conecte.

* **Cuando el cliente se detiene**, las unidades en la nube tienen un segundo para desmontarse y se detienen a los tres
  segundos. Los archivos que aún no se habían subido se quedan en la caché y se suben cuando la unidad vuelve a empezar.
* **Una conexión perdida** no cambia nada: las copias y las unidades siguen, e informan cuando el dispositivo vuelve.
* **Un servidor de Procy sin almacenamiento en la nube** (anterior a 0.44.0, o con él desactivado): cuando el
  dispositivo se conecta a uno, detiene sus copias y unidades en la nube, y no elimina nada. Las copias conservan su
  índice; las unidades suben lo pendiente, durante hasta 10 minutos, luego se desmontan y conservan su caché. Vuelven a
  empezar cuando un servidor con almacenamiento en la nube las envía.

## Registros {#logs}

El cliente registra el almacenamiento en la nube en su registro (`/var/log/rport/rport.log`,
`C:\Program Files\rport\rport.log`), con `storage` en cada línea. Lo que registra `procy storage drive` también está
allí, bajo `drive <id>`. La pestaña Almacenamiento en la nube del dispositivo, en el sitio web, muestra los últimos
errores de cada copia y unidad.

## Desactivarlo {#turn-it-off}

Para impedir que un dispositivo copie nada al almacenamiento en la nube o cree unidades en la nube:

```toml
[storage]
  enabled = false
```

Reinicia el cliente. Las copias y las unidades en la nube se detienen. Los archivos ya copiados se quedan donde están, y
no se elimina nada. Los archivos de una unidad en la nube que aún no se habían subido se quedan en su carpeta de caché.
La pestaña Almacenamiento en la nube del dispositivo indica "NAME tiene el almacenamiento en la nube desactivado en su
configuración", y conserva sus copias y unidades por si lo vuelves a activar.

Para quitar una unidad en la nube limpiamente, elimínala primero en el sitio web: el dispositivo sube entonces lo pendiente antes de quitar la unidad.

Los clientes anteriores a 0.44.0 no tienen almacenamiento en la nube y no necesitan nada.

### Cuando el servidor lo desactiva {#when-the-server-turns-it-off}

Si el almacenamiento en la nube del servidor está desactivado, o el servidor es anterior a 0.44, un dispositivo de 0.44
conectado a él detiene todas sus copias y unidades en la nube, también las que usan el acceso propio del dispositivo. No
se elimina nada: los índices de las copias y las cachés de las unidades se quedan, con los archivos que aún no se habían
subido, y todo vuelve a empezar cuando el servidor vuelve a enviar los ajustes.
