---
title: "Postgres y clústeres (versión preliminar)"
weight: 60
slug: postgres
source_hash: 59d229e863dce55e00b25760e45a42fd429e7e61265d1507aed0927edc4401e6
---
{{< toc >}}

Guarda los datos de un servidor autoalojado en Postgres en lugar de SQLite, y ejecuta varios servidores (*nodos*) sobre una base de datos
compartida. Es lo que usa [procy.sh](https://procy.sh). Lo necesitas para las
[organizaciones](/docs/self-hosting/multi-tenancy/), el registro de autoservicio, las [políticas de inicio de sesión
único](/docs/self-hosting/oidc/), el [uso y la facturación](/docs/self-hosting/payment-provider/) y los clústeres. Un
único servidor para un equipo no necesita nada de esto: sin sección `[storage]`, el servidor sigue usando sus archivos
SQLite.

{{< hint type=caution title="Versión preliminar" >}}
El almacenamiento en Postgres y los clústeres son nuevos. Prueba antes las actualizaciones en una copia de tu base de datos.
{{< /hint >}}

## Qué cambia {#what-changes}

Con `[storage] backend = "postgres"`, todos los datos están en Postgres: usuarios, tokens de API, sesiones, credenciales de cliente,
clientes, trabajos, programaciones, la biblioteca, el almacén seguro, el registro de auditoría, los datos de
monitorización y las notificaciones. El directorio de datos
sigue conteniendo archivos de ejecución, como las subidas (y, en un proceso de dispositivos, su outbox).

* **Inquilinos.** Cada fila pertenece a un inquilino (una organización). Un servidor para una sola organización lo guarda todo en el
  inquilino `default`. La seguridad a nivel de fila de Postgres mantiene separados a los inquilinos, además de las comprobaciones propias del servidor.
* **Los usuarios y las credenciales de cliente** se guardan en Postgres. Se rechazan los ajustes `auth`, `auth_file` y `auth_table` de
  `[server]`, los ajustes `auth`, `auth_file`, `auth_user_table`, `auth_group_table` y `auth_group_details_table`
  de `[api]`, y la sección `[database]`. No se admiten el inicio de sesión por cabecera de proxy (`auth_header`) ni `[plus-oauth]`.
  Gestiona los usuarios con `rportd user`, `rportd org`, la interfaz o la API.
* **Las credenciales de cliente se guardan como hash** (argon2id): la contraseña se muestra una vez al crearla.
* **Mínimo privilegio.** El servidor se conecta como un *rol de aplicación* que no es propietario de las tablas ni es
  superusuario; si no es así, se niega a arrancar, porque la seguridad a nivel de fila no se aplicaría. Un *propietario del esquema* aparte ejecuta
  las migraciones.
* **Sin migraciones automáticas.** Ejecuta `rportd migrate` después de cada actualización.
* **Secretos compartidos.** Con la API activada, `[api] jwt_secret` es obligatorio (no se genera en `data_dir`, porque
  todos los nodos deben firmar y comprobar los tokens con el mismo secreto). Define también `[server] key_seed`: sin él, la
  huella cambia en cada arranque.
* **Almacén seguro.** El almacén seguro con frase de contraseña se rechaza; usa claves `kms` o `local` (consulta [El almacén seguro](#the-vault)).

## Preparar la base de datos {#set-up-the-database}

El servidor se prueba con Postgres 17. Crea un propietario del esquema, un rol de aplicación y una base de datos:

```sql
CREATE ROLE rport_owner LOGIN PASSWORD '…';
CREATE ROLE rport_app LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
CREATE DATABASE rport OWNER rport_owner;
```

Si vas a ejecutar [procesos de dispositivos](#node-roles), crea también un login de dispositivos. No debe ser miembro de ningún rol:

```sql
CREATE ROLE rport_device LOGIN PASSWORD '…' NOSUPERUSER NOBYPASSRLS;
```

Después configura el servidor:

```toml
[storage]
  backend = "postgres"
  ## El rol de aplicación. O dsn_file = "/etc/rport/postgres-dsn", un archivo que contiene la URL.
  dsn = "postgres://rport_app:…@db.example.com:5432/rport?sslmode=require"
  ## "all" (predeterminado): API y escucha de clientes; "api": solo API; "device": solo escucha de clientes.
  role = "all"
  ## Conexiones que abre como máximo este proceso (por defecto 20). La suma de todos los procesos debe
  ## quedar por debajo del max_connections de la base de datos, con algunas de margen para las migraciones.
  max_open_conns = 20

[server]
  key_seed = "…"

[api]
  ## Obligatorio en Postgres; el mismo en todos los nodos (openssl rand -hex 32).
  jwt_secret = "…"

[vault]
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"

[cluster]
  ## El nombre de este nodo entre los nodos que comparten la base de datos. Por defecto: el nombre de host.
  #node_id = "node-1"
```

`node_id` tiene hasta 63 letras, dígitos, `.`, `_` o `-`, y empieza por una letra o un dígito. Si el nombre de host no es un
node id válido (o no se puede leer), defínelo, o el servidor se negará a arrancar.

Crea el esquema como propietario y concede a los roles lo que necesitan:

```shell
rportd migrate -c /etc/rport/rportd.conf \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport?sslmode=require' \
  --grant-to rport_app --grant-device-to rport_device
```

Omite `--grant-device-to` si no tienes login de dispositivos. Ejecutar `rportd migrate` otra vez indica `nothing to migrate`.

Añade el primer usuario y arranca el servidor:

```shell
rportd user add -c /etc/rport/rportd.conf -u admin -g Administrators
rportd -c /etc/rport/rportd.conf
```

Para gestionar varias organizaciones, créalas a ellas y a sus administradores con `rportd org` en su lugar; consulta
[organizaciones](/docs/self-hosting/multi-tenancy/).

## Actualizaciones {#upgrades}

Después de instalar una versión nueva, ejecuta el mismo comando `rportd migrate`, con `--grant-to` y `--grant-device-to`,
antes de arrancar la nueva versión. Las versiones nuevas añaden tablas y funciones sobre las que los roles necesitan derechos; un nodo cuyo rol
no los tiene se niega a arrancar (o falla una función) con un mensaje que indica la solución. Ejecutarlo dos veces no hace ningún daño.

En un clúster, actualiza los procesos de dispositivos antes que los procesos de la API: un proceso de la API puede necesitar algo de un proceso de
dispositivos que los antiguos no ofrecen, como las conexiones del
[terminal del navegador](/docs/remote-access/terminal/) y del [escritorio remoto](/docs/remote-access/remote-desktop/).

Desde la 0.34, los [túneles entre dispositivos](/docs/remote-access/tunnels-between-devices/) están activados sin ningún ajuste. El rol
de dispositivos necesita derechos sobre las funciones que llegaron con ellos en la 0.33, que concede el mismo comando `rportd migrate`. Sin
ellos, un proceso de dispositivos arranca, no sirve túneles entre dispositivos y lo indica una vez en su registro. Mientras algunos nodos sigan ejecutando una
versión anterior, o los tengan desactivados, estos túneles no funcionan para los dispositivos conectados a esos nodos. Todo lo demás
sí.

Las [solicitudes de acceso](/docs/remote-access/access-requests/) necesitan todos los nodos en la nueva versión, y los derechos del rol de dispositivos sobre
`device_access_policies(text)` y `device_access_gating(text, text, text[])`, que concede el mismo comando `rportd migrate`:
a través de ellas, los procesos de dispositivos leen qué dispositivos necesitan aprobación, para negarles los puertos públicos, y registran con qué
grupos de clientes que requieren aprobación coincide cada dispositivo al conectarse. Hasta entonces, el servidor se niega a activar las solicitudes
de acceso.

### Actualizar a la 0.52 {#upgrading-to-052}

La 0.52 añade las [conexiones directas](/docs/devices/direct-connections/). `rportd migrate` añade las tablas
`direct_connections`, `direct_devices` y `direct_reports`, la columna `path` a `doors` y a `tunnel_connections`, y una nueva
versión de `ingest_tunnel_connections`. El rol de los dispositivos necesita permisos sobre dos funciones nuevas,
`device_entry_doors_path(text, text)` y `device_door_path(text, text)`: ejecuta el comando con `--grant-device-to`, como siempre.

Actualiza primero los procesos de dispositivos. Hasta que todos los nodos ejecuten la 0.52, un nodo anterior hace pasar por el
servidor las conexiones de los túneles entre dispositivos, y no transmite ninguna de un túnel que va solo directamente. Las
conexiones directas necesitan `stun_servers` en la [sección `[direct]`](/docs/devices/direct-connections/#on-your-own-server) de
todos los nodos.

### Volver de la 0.52 a la 0.51 {#going-back-from-052-to-051}

Un proceso de dispositivos de la 0.51 se niega a arrancar mientras su rol de base de datos pueda ejecutar funciones que no
conoce, con un mensaje que las nombra. Antes de que el primer nodo vuelva atrás, retira esos permisos como propietario de las
funciones o como superusuario. Pon el nombre de tu rol de dispositivos en lugar de `procy_device`:

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors_path(text, text), device_door_path(text, text) FROM procy_device;
```

Después pon la versión anterior en un nodo tras otro. Para volver a avanzar, ejecuta `rportd migrate` con `--grant-device-to`.

Los túneles que van directamente si es posible pasan entonces por el servidor. Los que van solo directamente, y los que salen de
páginas web, se detienen. Los ajustes se conservan, y vuelven a funcionar cuando regresas a la 0.52.

### Actualizar a la 0.50 {#upgrading-to-050}

La 0.50 añade las [copias de seguridad](/docs/devices/backups/), las ubicaciones de almacenamiento de solo añadir y las
ubicaciones sin clave. `rportd migrate` añade las columnas `add_only` y `keyless` a `storage_locations`, las tablas
`storage_backups`, `storage_backup_runs`, `storage_backup_sets`, `storage_backup_objects`, `storage_backup_alerts` y
`storage_backup_reports`, y una nueva versión de `device_storage_report`. Nada nuevo para el rol de los dispositivos.

Un nodo de la 0.49 junto a uno de la 0.50 no lee ninguna de las tablas nuevas. No conoce las ubicaciones de solo añadir,
así que los tokens que crea para ellas permiten a los dispositivos cambiar y borrar archivos, y no crea tokens para las
ubicaciones sin clave. Actualiza todos los nodos antes de activar **Los dispositivos solo pueden añadir archivos** o de
añadir copias de seguridad.

### Volver de la 0.50 a la 0.49 {#going-back-from-050-to-049}

La 0.49 arranca con la base de datos de la 0.50 sin SQL: pon la versión anterior en un nodo tras otro. Las copias de
seguridad se detienen, y las ubicaciones de solo añadir se comportan como las normales, como se explica arriba. Las
copias ya copiadas se quedan en el bucket.

### Actualizar a la 0.49 {#upgrading-to-049}

La 0.49 añade las [copias y unidades en la nube en perfiles de dispositivos](/docs/devices/device-profiles/#cloud-storage).
`rportd migrate` añade la columna `storage` a `device_profiles`, y `profile_id`, `profile_item_id` y `profile_folder` a
`storage_copies` y `storage_drives`. Nada nuevo para el rol de los dispositivos.

Hasta que todos los nodos tengan la 0.49, un nodo de la 0.48 todavía permite cambiar o eliminar en el dispositivo las copias y
unidades en la nube de un perfil; un nodo de la 0.49 las vuelve a configurar después como dice el perfil.

### Volver de la 0.49 a la 0.48 {#going-back-from-049-to-048}

La 0.48 arranca con la base de datos de la 0.49 sin SQL: pon la versión anterior en un nodo tras otro. Las copias y unidades en
la nube que crearon los perfiles se conservan y funcionan, pero ya no siguen a su perfil hasta que vuelvas a la 0.49.

### Actualizar a la 0.48 {#upgrading-to-048}

La 0.48 añade los [túneles en perfiles de dispositivos](/docs/devices/device-profiles/#tunnels). `rportd migrate` añade la
columna `tunnels` a `device_profiles`, y `profile_id`, `profile_tunnel_id` y `profile_client_id` a `doors`. Nada nuevo para el
rol de los dispositivos.

Los nodos de la 0.47 junto a los de la 0.48 no causan problemas: retransmiten los túneles como cualquier otro, y no tocan los
túneles de un perfil cuando lo cambian.

### Volver de la 0.48 a la 0.47 {#going-back-from-048-to-047}

La 0.47 arranca con la base de datos de la 0.48 sin SQL: pon la versión anterior en un nodo tras otro. Los túneles que crearon
los perfiles se conservan y funcionan, pero ya no siguen a su perfil hasta que vuelvas a la 0.48.

### Actualizar a la 0.47 {#upgrading-to-047}

La 0.47 añade los [perfiles de dispositivos](/docs/devices/device-profiles/). `rportd migrate` añade sus tablas (`device_profiles`, `device_profile_groups`,
`device_profile_clients`, `device_settings`, `device_settings_status`).
Nada nuevo para el rol de los dispositivos: solo los procesos de la API usan estas tablas. Los dispositivos conectados a
un proceso de dispositivos de la 0.46 no reciben ajustes del servidor hasta que se vuelven a conectar a uno de la 0.47.

### Volver de la 0.47 a la 0.46 {#going-back-from-047-to-046}

La 0.46 arranca con la base de datos de la 0.47 sin SQL: pon la versión anterior en un nodo tras otro. Los dispositivos
que se conectan a la 0.46 funcionan con lo que dice su archivo de configuración. Las tablas se conservan para cuando
vuelvas a la 0.47.

### Actualizar a la 0.45 {#upgrading-to-045}

La 0.45 añade el [almacenamiento compartido](/docs/remote-access/shared-storage/), el [almacenamiento de
Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage) y las [funciones que activan los
operadores](/docs/self-hosting/multi-tenancy/#operator-enabled-features). `rportd migrate` añade sus tablas
(`organization_features`, `feature_requests`, `shared_storage`, `shared_storage_rules`, `shared_storage_sessions`,
`procy_storage_orgs`, `procy_storage_logs`) y la función `rport_operator_feature_requests(text)` para la consola de
operadores, que concede a los roles que ya ejecutan las lecturas de los operadores. Nada nuevo para el rol de los
dispositivos: solo los procesos de la API usan estas tablas.

La misma migración activa las grabaciones de escritorio para todas las organizaciones que graban escritorios remotos
ahora, para que sigan como antes; las demás organizaciones necesitan que un operador las active.

Los nodos de la 0.44 junto a los de la 0.45 no leen ninguna de las tablas nuevas: no sirven el almacenamiento
compartido, y permiten a los administradores activar la grabación de escritorios sin los operadores. Actualiza todos los
nodos antes de ofrecer el almacenamiento compartido.

### Volver de la 0.45 a la 0.44 {#going-back-from-045-to-044}

La 0.44 arranca sobre la base de datos de la 0.45 sin SQL: pon la versión antigua en un nodo tras otro. El
almacenamiento compartido se detiene: las unidades de las personas no reciben más acceso, y las copias y unidades en la
nube hacia él se detienen. Si hay dispositivos que copiaron al almacenamiento compartido, la 0.44 muestra una ubicación
de almacenamiento **Shared storage** (id `shared`) sin bucket: déjala como está. No se elimina nada, tampoco en el
almacenamiento de Procy, cuyas eliminaciones esperan a la 0.45. Las tablas se quedan para cuando vuelvas a la 0.45.

### Actualizar a la 0.44 {#upgrading-to-044}

La 0.44 añade el [almacenamiento en la nube](/docs/remote-access/cloud-storage/). `rportd migrate` añade sus tablas (`storage_locations`,
`storage_copies`, `storage_drives`, `storage_status`, `storage_pushes`) y dos funciones para el rol de dispositivos,
`device_storage_report(text, text, jsonb)` y `device_storage_request_push(text, text, text)`, cuyos derechos concede el mismo comando
con `--grant-device-to`. Hasta que se conceden, los procesos de dispositivos arrancan, no guardan ningún estado de los que informan los dispositivos
y no piden ajustes a los procesos de API: los dispositivos reciben entonces los suyos solo cuando un proceso de API se los envía (cuando hay un cambio, y
cada 30 minutos). Las claves de cuentas de servicio solo se convierten en tokens en los procesos de API, que tienen el almacén seguro.

Los nodos de la 0.43 junto a los de la 0.44 no causan daño: no leen ninguna de las tablas nuevas. Los dispositivos conectados a un proceso de dispositivos
de la 0.43 detienen sus copias y unidades en la nube (no se elimina nada) hasta que se vuelven a conectar a uno de la 0.44.

### Actualizar a la 0.38 {#upgrading-to-038}

La 0.38 puede [grabar escritorios remotos](/docs/remote-access/session-recording/#remote-desktops).
`rportd migrate` añade las tablas `desktop_recording_parts` y `desktop_stores` (el almacén que ve cada nodo) y columnas
a las tablas de grabaciones; ninguna función nueva ni ningún derecho nuevo para el rol de dispositivos. Las imágenes de las grabaciones se guardan
fuera de la base de datos, en el [almacén](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept) definido por
`[recordings] desktop_store`, que todos los nodos deben compartir. Actualiza todos los nodos antes de que un administrador active la grabación
de escritorios: el servidor se niega a activarla mientras haya en marcha un nodo de una versión anterior, o mientras un nodo vea
otro almacén.

Los nodos de la 0.37 junto a los de la 0.38 no perjudican las grabaciones de escritorio: las muestran como grabaciones sin salida, no reproducen
nada de ellas, no cuentan nada de ellas en los límites de los terminales y su retención elimina sus filas (la 0.38 elimina
los archivos que quedan un día después). Pero abren escritorios sin grabar, también donde los escritorios deben grabarse: por eso
el ajuste espera a que estén todos los nodos.

La 0.38 también añade aprobaciones de un [escritorio remoto grabado](/docs/remote-access/access-requests/#recorded-remote-desktop-only)
o de ambos (sesiones grabadas): la columna `recorded_kind` de las políticas de los grupos de clientes, con un trigger que la vacía cuando
se desactiva `recorded_terminal_only`. Solo se pueden elegir cuando todos los nodos ejecutan la 0.38. Un nodo de la 0.37 no deja pasar
nada por ellas, y lee un grupo de escritorios grabados, o de ambos, como uno de solo terminales grabados; cuando modifica
un grupo así, el tipo se mantiene, salvo que desactive el ajuste. Donde los grupos de un dispositivo no permiten ningún terminal grabado
(solo escritorios grabados, o nada en conjunto), la 0.38 termina las aprobaciones de un terminal grabado y cancela sus
solicitudes, también las que hace un nodo de la 0.37, en el plazo de un minuto.

### Volver de la 0.44 a la 0.43 {#going-back-from-044-to-043}

La 0.43 arranca sobre la base de datos de la 0.44 en cuanto el rol de dispositivos ya no puede ejecutar las funciones de almacenamiento en la nube
de la 0.44 (un proceso de dispositivos de la 0.43 se niega a arrancar con una función que no conoce):

```sql
-- Volver de la 0.44 a la 0.43: ejecútalo como propietario del esquema
REVOKE EXECUTE ON FUNCTION device_storage_report(text, text, jsonb),
  device_storage_request_push(text, text, text) FROM procy_device;
```

Después pon la versión antigua en un nodo tras otro, como en una actualización. Los dispositivos de la 0.44 que se conectan a un nodo de la 0.43
detienen todas sus copias al almacenamiento en la nube y sus unidades en la nube, también las que usan el acceso propio del dispositivo a Google.
No se elimina nada: los archivos ya copiados se quedan donde están, y los dispositivos conservan los índices de las copias y las cachés de las
unidades, con los archivos que aún no se habían subido. Las tablas de almacenamiento se quedan para cuando vuelvas a la 0.44
(`rportd migrate --grant-device-to procy_device` vuelve a conceder las funciones); los dispositivos vuelven a empezar entonces donde se
detuvieron.

### Volver de la 0.42 a la 0.41 {#going-back-from-042-to-041}

La 0.41 arranca y funciona sobre la base de datos de la 0.42 sin SQL: pon la versión antigua en un nodo tras otro, como en una
actualización. Antes, quita `resume` de la sección `[connect]` si lo definiste: la 0.41 no conoce ese ajuste y no
arranca con él. Las conexiones vuelven a terminar con una interrupción, y los túneles abiertos en el sitio web o a través de la API se pierden cuando se
reinicia un proceso de dispositivos.

### Volver de la 0.41 a la 0.40 {#going-back-from-041-to-040}

La 0.40 arranca y funciona sobre la base de datos de la 0.41 sin SQL: pon la versión antigua en un nodo tras otro, como en una
actualización. Mientras vuelvas a ejecutar la 0.40, todos los correos están en inglés y el idioma de la organización no se puede ver ni cambiar;
se conserva para cuando vuelvas a la 0.41.

### Volver de la 0.40 a la 0.39 {#going-back-from-040-to-039}

La 0.40 guarda las etiquetas y los rótulos de los dispositivos en el servidor, y su migración hace que la base de datos también los guarde. La 0.39 arranca y
funciona sobre esa base de datos sin SQL: pon la versión antigua en un nodo tras otro, como en una actualización. Lo que cambia
mientras vuelvas a ejecutar la 0.39:

* Las etiquetas y los rótulos se quedan como los tiene Procy. Los dispositivos no pueden cambiarlos, y editarlos en el sitio web o a través de la API
  responde «ok» pero no cambia nada. Planifica los cambios de etiquetas para cuando vuelvas a la 0.40.
* La 0.39 no conoce la regla `label`: un grupo de clientes con una no coincide con ningún dispositivo, y guardar un grupo así en la 0.39 quita la
  regla. Anota esos grupos antes de volver atrás y vuelve a definir sus reglas en la 0.40.
* Los endpoints nuevos (`/clients/{id}/access`, `/client-groups/preview`, añadir un dispositivo a un grupo, los miembros y los grupos de clientes
  de los grupos de usuarios) responden 404, y el sitio web oculta lo que los necesita.

Volver a avanzar tampoco requiere nada. Los nodos mezclados se comportan igual durante el minuto de una actualización: un cambio de etiquetas
respondido por un nodo de la 0.39 se pierde.

### Volver de la 0.38 a la 0.37 {#going-back-from-038-to-037}

1. Antes de que el primer nodo vuelva atrás, pon la grabación de escritorios en **Desactivado** en todas las
   organizaciones que la tengan activada, o avisa a sus
   administradores: la 0.37 no graba escritorios y los abre sin grabar diga lo que diga el ajuste.
2. Detén todos los nodos de la 0.38 y después ejecuta esto como propietario del esquema (el rol que ejecuta `rportd migrate`), para todas las
   organizaciones a la vez, antes de que arranque ningún nodo de la 0.37. Con los nodos detenidos, nadie pide ni aprueba nada
   entre el SQL y la 0.37. La 0.37 no conoce las aprobaciones de un escritorio grabado ni de sesiones grabadas: el SQL termina las
   que están en curso y cancela las que esperan. Un grupo de clientes que permitía escritorios grabados, o ambos, pasa a ser uno que
   solo permite terminales grabados, el ajuste más restrictivo que conoce la 0.37. Para que ninguna aprobación permita un terminal donde solo se permitía un
   escritorio, también termina las aprobaciones en curso del dispositivo y de un terminal grabado, y cancela sus
   solicitudes en espera, en las organizaciones con un grupo de solo escritorios grabados. Las personas vuelven a pedirlas. Las tablas imponen la
   seguridad a nivel de fila también a su propietario, así que la transacción la levanta para sus propias sentencias y la vuelve a poner:

   ```sql
   -- Volver de la 0.38 a la 0.37: ejecutar como propietario del esquema
   BEGIN;
   ALTER TABLE access_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies NO FORCE ROW LEVEL SECURITY;
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.37', end_reason = 'revoked'
    WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'approved' AND ended_at IS NULL
      AND ends_at > now();
   UPDATE access_requests SET state = 'cancelled', ended_at = now(), ended_by = 'going back to 0.37'
    WHERE kind IN ('recorded_desktop', 'recorded_session') AND state = 'pending';
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.37', end_reason = 'revoked'
    WHERE kind IN ('device', 'recorded_terminal') AND state = 'approved' AND ended_at IS NULL AND ends_at > now()
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies
                         WHERE recorded_terminal_only AND recorded_kind = 'recorded_desktop');
   UPDATE access_requests SET state = 'cancelled', ended_at = now(), ended_by = 'going back to 0.37'
    WHERE kind IN ('device', 'recorded_terminal') AND state = 'pending'
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies
                         WHERE recorded_terminal_only AND recorded_kind = 'recorded_desktop');
   UPDATE access_request_policies SET recorded_kind = '' WHERE recorded_kind <> '';
   ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies FORCE ROW LEVEL SECURITY;
   COMMIT;
   ```

   No vuelvas a elegir escritorios grabados para un grupo de clientes antes de volver a avanzar.

3. Instala la 0.37 en cada nodo y arráncalos. Nunca arranques un nodo de la 0.37 sobre una base de datos de la 0.38 antes de que se haya
   ejecutado el SQL anterior: la 0.37 lee un grupo de solo escritorios grabados como uno de solo terminales grabados, y dejaría pasar
   terminales ahí. No hace falta cambiar nada más en Postgres: la 0.37 ignora las columnas y tablas nuevas, mantiene
   el ajuste de escritorios tal como está cuando un administrador cambia el de los terminales, y muestra las grabaciones de escritorio como
   grabaciones sin salida. Su retención elimina sus filas cuando corresponde.
4. Las imágenes se quedan en el almacén. La 0.37 no las lee ni las elimina. Para eliminarlas, elimina `desktop/` en el almacén
   (el directorio o el bucket); para conservarlas para cuando vuelvas a avanzar, déjalas. De vuelta en la 0.38, los archivos sin
   fila se eliminan un día después, y los demás se reproducen como antes.

### Actualizar a la 0.36 {#upgrading-to-036}

La 0.36 añade la [conmutación por error de los túneles entre dispositivos](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices),
las [aprobaciones solo de un terminal grabado](/docs/remote-access/access-requests/#recorded-terminal-only) y el
[acceso de agentes](/docs/automation/agent-access/). `rportd migrate` añade sus tablas, la columna `kind` de las solicitudes de acceso
y el ajuste `recorded_terminal_only` de los grupos de clientes. Un proceso de dispositivos recibe dos funciones nuevas,
`device_door_members` y `device_member_entry_doors`, concedidas con `--grant-device-to`. Son opcionales: sin ellas,
un proceso de dispositivos sirve cada túnel solo a través de su primer dispositivo de entrada y de salida, y lo indica una vez en su registro. El orden:

1. Ejecuta `rportd migrate --grant-device-to ROLE` con la nueva versión.
2. Actualiza todos los nodos, primero el nodo de arranque (bootstrap). No reinicies entretanto un nodo de la versión anterior: una vez
   concedidas las funciones, su proceso de dispositivos se niega a arrancar hasta que se actualice.
3. Solo entonces da a un túnel un segundo dispositivo de entrada o de salida, exige terminales grabados para un grupo de clientes o activa el acceso
   de agentes. Un nodo de la 0.35 solo sirve el primer dispositivo de entrada y de salida de un túnel, no conoce el ajuste de un grupo
   de clientes (deja pasar ahí una aprobación del dispositivo) y no tiene acceso de agentes.

Cuando un operador de la plataforma cambia los agentes de una organización, sus tokens o las herramientas que se les publican, se avisa por correo a sus
administradores, como con el token de API de una cuenta de servicio.

### Volver de la 0.36 a la 0.35 {#going-back-from-036-to-035}

Sigue estos pasos en este orden:

1. Antes de que el primer nodo vuelva atrás, ejecuta esto como propietario del esquema (el rol que ejecuta `rportd migrate`), para todas las
   organizaciones a la vez. La 0.35 deja pasar una aprobación del dispositivo en todos los dispositivos y no tiene agentes de IA, así que esto termina
   las aprobaciones en curso del dispositivo en las organizaciones donde un grupo de clientes exige solo terminales grabados (esas
   aprobaciones contaban como un terminal grabado), desactiva ese ajuste, termina las aprobaciones de los agentes, cancela sus solicitudes
   y desactiva el acceso de agentes. Las aprobaciones de un terminal grabado se conservan y no dejan pasar nada en la 0.35. Los agentes,
   sus tokens y sus herramientas se quedan para volver a avanzar. Las tablas imponen la seguridad a nivel de fila también a su propietario, así que
   la transacción la levanta para sus propias sentencias y la vuelve a poner:

   ```sql
   -- Volver de la 0.36 a la 0.35: ejecutar como propietario del esquema
   BEGIN;
   ALTER TABLE access_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_requests NO FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_settings NO FORCE ROW LEVEL SECURITY;
   UPDATE access_requests SET ended_at = now(), ended_by = 'going back to 0.35', end_reason = 'revoked'
    WHERE kind = 'device' AND state = 'approved' AND ended_at IS NULL AND ends_at > now()
      AND tenant_id IN (SELECT tenant_id FROM access_request_policies WHERE recorded_terminal_only);
   UPDATE access_request_policies SET recorded_terminal_only = false WHERE recorded_terminal_only;
   UPDATE access_requests r SET ended_at = now(), ended_by = 'going back to 0.35', end_reason = 'revoked'
    WHERE r.state = 'approved' AND r.ended_at IS NULL AND r.ends_at > now()
      AND (r.requested_by LIKE 'agent:%/%'
           OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = r.tenant_id AND a.request_id = r.id));
   UPDATE access_requests r SET state = 'cancelled'
    WHERE r.state = 'pending'
      AND (r.requested_by LIKE 'agent:%/%'
           OR EXISTS (SELECT 1 FROM agent_requests a WHERE a.tenant_id = r.tenant_id AND a.request_id = r.id));
   UPDATE agent_settings SET enabled = false, updated_at = now(), updated_by = 'going back to 0.35' WHERE enabled;
   ALTER TABLE access_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE access_request_policies FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_requests FORCE ROW LEVEL SECURITY;
   ALTER TABLE agent_settings FORCE ROW LEVEL SECURITY;
   COMMIT;
   ```

   No vuelvas a activar el acceso de agentes ni el ajuste antes de que los nodos ejecuten la 0.35.

2. Retira los derechos del rol de dispositivos sobre las funciones que llegaron con la conmutación por error, como propietario de las funciones o como
   superusuario, antes de que el primer nodo vuelva atrás. Un proceso de dispositivos de la 0.35 se niega a arrancar mientras su rol pueda ejecutarlas. Pon
   el nombre de tu rol de dispositivos en lugar de `procy_device`:

   ```sql
   REVOKE EXECUTE ON FUNCTION device_door_members(text, text[]), device_member_entry_doors(text, text) FROM procy_device;
   ```

   A partir de ese momento, los procesos de dispositivos de la 0.36 que sigan en marcha solo sirven el primer dispositivo de entrada de cada túnel entre
   dispositivos, así que pasa al siguiente paso de inmediato.

3. Instala la 0.35 en cada nodo, uno justo después de otro.

Los túneles conservan su primer dispositivo de entrada y de salida; los demás se guardan en `door_members` y se ignoran. En cada nodo, con la
0.36 todavía instalada, revierte también los archivos SQLite de su directorio de datos (esto no cambia nada en Postgres):

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.35
```

Donde un nodo ejecuta procesos separados de API y de dispositivos, usa el archivo de configuración del proceso de dispositivos: su directorio
de datos tiene los archivos.

Para volver a avanzar, ejecuta de nuevo `rportd migrate` con `--grant-device-to` antes de arrancar la 0.36, y vuelve a activar lo que
desactivaste.

En SQLite, consulta [volver de la 0.36 a la 0.35](/docs/self-hosting/quick-start/#going-back-from-036-to-035).

### Volver de la 0.35 a la 0.34 {#going-back-from-035-to-034}

Sigue estos pasos en este orden:

1. Desactiva las solicitudes de acceso en todos los grupos de clientes: elimina todas las políticas de solicitudes de acceso, en la interfaz web o con
   `DELETE /api/v1/access-requests/policies/{group_id}`. La 0.34 no comprueba aprobaciones, y las políticas no se conservan
   para volver a avanzar.
2. Si `[oidc]` enumera varios proveedores, vuelve a poner antes la configuración de un solo proveedor, como se describe en
   [revertir un clúster](/docs/self-hosting/oidc/#upgrading-and-rolling-back-a-cluster).
3. Retira los derechos del rol de dispositivos sobre las funciones que llegaron con las solicitudes de acceso, como propietario de las funciones
   o como superusuario, antes de que el primer nodo vuelva atrás. Pon el nombre de tu rol de dispositivos en lugar de `procy_device`:

   ```sql
   REVOKE EXECUTE ON FUNCTION device_access_policies(text) FROM procy_device;
   REVOKE EXECUTE ON FUNCTION device_access_gating(text, text, text[]) FROM procy_device;
   ```

4. Instala la 0.34 en cada nodo, uno justo después de otro.

Un proceso de dispositivos de la 0.35.0 deja los archivos SQLite de su directorio de datos de forma que la 0.34 pueda abrirlos. Uno de la 0.35.0-rc.1
migró `api_sessions.db`, y entonces la 0.34 se detiene al arrancar con `failed to open …/api_sessions.db: failed to migrate DB
to the latest version: file does not exist`. En esos nodos, antes de arrancar la 0.34, ejecuta con la 0.35 todavía instalada:

```shell
rportd migrate -c /etc/rport/rportd.conf --back-to 0.34
```

Solo cambia los archivos SQLite del directorio de datos, no Postgres. Un proceso de dispositivos no guarda sesiones en ese
archivo, así que también funciona eliminar `api_sessions.db` y sus archivos `-wal` y `-shm`.

Para volver a avanzar, ejecuta `rportd migrate` con `--grant-device-to` antes de arrancar la 0.35, y actualiza los nodos uno justo
después de otro: desde el momento en que se ha ejecutado, un proceso de dispositivos de la 0.34 que se reinicie se niega a arrancar hasta que su nodo
ejecute la 0.35. Vuelve a definir las políticas de solicitudes de acceso.

En SQLite, consulta [volver de la 0.35 a la 0.34](/docs/self-hosting/quick-start/#going-back-from-035-to-034).

### Volver de la 0.34 a la 0.33 {#going-back-from-034-to-033}

La 0.33 tiene los túneles entre dispositivos desactivados salvo que `rportd.conf` diga lo contrario. Si los usas, define antes `enabled = true` en `[doors]`
en todos los nodos. Lo mismo vale para `rport.conf` en un dispositivo cuyo cliente vuelva a la 0.33. Los túneles que creaste
se conservan en cualquier caso.

### Volver de la 0.33 o posterior a la 0.32 {#going-back-from-033-or-later-to-032}

Si `rportd.conf` tiene `enabled = true` en `[doors]`, quítalo antes en todos los nodos: en Postgres, la 0.32 no arranca con él. Si
nunca lo definiste, no hay nada que cambiar: en la 0.32, los túneles entre dispositivos están desactivados.

Un proceso de dispositivos de la 0.32 se niega a arrancar mientras su rol de base de datos pueda ejecutar funciones que no conoce, con un mensaje que
las nombra. Antes de que el primer nodo vuelva atrás, retira esos derechos, como propietario de las funciones o como superusuario. Pon
el nombre de tu rol de dispositivos en lugar de `procy_device`:

```sql
REVOKE EXECUTE ON FUNCTION device_entry_doors(text, text), device_door(text, text), device_client_node(text, text)
  FROM procy_device;
```

Si vienes de la 0.36 o posterior, retira también los derechos de [volver a la 0.35](#going-back-from-036-to-035).

Para volver a avanzar, ejecuta de nuevo `rportd migrate` con `--grant-device-to` antes de arrancar la 0.33.

### Volver de la 0.32 a la 0.31 {#going-back-from-032-to-031}

Un proceso de dispositivos de la 0.31 se niega a arrancar mientras su rol de base de datos pueda ejecutar funciones que no conoce, con un mensaje que
las nombra. Antes de que el primer nodo vuelva atrás, retira esos derechos, como propietario de las funciones o como superusuario. Pon
el nombre de tu rol de dispositivos en lugar de `procy_device`:

```sql
REVOKE EXECUTE ON FUNCTION device_public_ports(text), ingest_port_openers(jsonb) FROM procy_device;
```

La 0.31 no conoce el ajuste de [puertos públicos](/docs/self-hosting/fine-tuning-the-server/#public-ports): los puertos de una
organización con Desactivado o Con una lista de IP pueden volver a abrirse a todos. Para volver a avanzar, ejecuta de nuevo `rportd migrate` con
`--grant-device-to` antes de arrancar la 0.32.

En SQLite, la 0.31 no arranca sobre una base de datos que la 0.32 haya modificado. Restaura el directorio de datos desde una copia de seguridad hecha antes de
la actualización.

## El almacén seguro {#the-vault}

```toml
[vault]
  ## "kms" o "local" (obligatorio en Postgres)
  key_provider = "local"
  local_key_file = "/etc/rport/vault.key"
  ## para "kms":
  #kms_key = "projects/<project>/locations/<location>/keyRings/<ring>/cryptoKeys/<key>"
```

Cada inquilino recibe su propia clave aleatoria del almacén seguro, guardada en Postgres y envuelta por una clave de 32 bytes de un archivo local
(`local`: hexadecimal o base64; crea una con `openssl rand -hex 32`) o por una clave de Google Cloud KMS (`kms`, con las
credenciales predeterminadas de aplicación de Google, que necesitan derechos de cifrado y descifrado sobre la clave). El
almacén seguro no necesita frase de contraseña y
no se puede bloquear.

{{< hint type=important >}}
**Haz una copia de seguridad de la clave de envoltura.** Perder el archivo de clave o la clave de KMS supone perder el almacén seguro de todos los inquilinos.
{{< /hint >}}

## Trasladar un servidor independiente a Postgres {#move-a-standalone-server-to-postgres}

`rportd import` copia los datos de un servidor independiente **detenido** en un inquilino. Solo lee el origen, y rechaza
un directorio de datos que todavía tenga un servidor en marcha. Importa antes de arrancar los servidores de Postgres (o mientras están detenidos):
los inicios de sesión y las escrituras en el almacén seguro durante una importación pueden chocar con los IDs importados.

```shell
rportd import -c /etc/rport/rportd.conf \
  --from /var/lib/rport --from-config /etc/rport/rportd.conf.sqlite \
  --dsn 'postgres://rport_owner:…@db.example.com:5432/rport' \
  --with-history --dry-run
```

* `-c` es la configuración del servidor de Postgres; `--from`, el directorio de datos antiguo; `--from-config`, el archivo de configuración
  antiguo. Los usuarios y las credenciales de cliente se leen de los ajustes de autenticación antiguos (archivos de autenticación, `auth` o tablas
  `[database]` en SQLite).
* `--tenant` (por defecto `default`) es el inquilino al que se importa. Con `--dsn` (el propietario del esquema), se crea si
  no existe.
* `--with-history` también copia los trabajos, el registro de auditoría, los datos de monitorización y las notificaciones.
* `--dry-run` lo lee y comprueba todo y muestra los recuentos, pero no escribe nada.
* Los valores del almacén seguro se descifran con la frase de contraseña antigua y se cifran con la nueva clave del inquilino. Pasa la frase de contraseña en
  `RPORT_VAULT_PASSPHRASE`, o con `--vault-passphrase-stdin` en la primera línea de stdin.

La importación se ejecuta en una sola transacción y muestra, para cada tipo de dato, cuántas filas leyó, añadió, encontró ya presentes y
omitió, con los motivos. Ejecutarla de nuevo no añade nada nuevo. Se conservan los IDs de cliente, las credenciales, las
contraseñas, los tokens de API y los IDs de trabajo,
así que los clientes y los usuarios siguen sin cambios. Los usuarios también conservan sus propias claves SSH, salvo que el inquilino ya tenga
otro usuario con ese nombre.

Los elementos integrados de la biblioteca (como `client-update` y `os-updates`) existen una vez por inquilino. La importación no copia un
elemento integrado que el inquilino ya tiene; hace que las programaciones y los trabajos que lo usan apunten al elemento del inquilino y enumera los IDs
que asignó. Tus propios elementos de la biblioteca conservan sus IDs.

## Ejecutar varios nodos {#run-several-nodes}

Varios nodos pueden compartir una base de datos y servir a los mismos usuarios, organizaciones, dispositivos y datos, detrás de un balanceador
de carga. Los nodos no se replican datos entre sí: la base de datos es el único estado compartido, y todos los nodos son el mismo
binario.

### Qué comparten los nodos {#what-the-nodes-share}

Da a todos los nodos:

* el mismo `[api] jwt_secret`, para que un token emitido por un nodo lo acepten los demás;
* el mismo `[server] key_seed`, para que los dispositivos vean la misma huella sea cual sea el nodo al que lleguen;
* la misma clave de envoltura del almacén seguro (el mismo `kms_key` o el mismo archivo de clave);
* el mismo `[server] url`, las direcciones públicas de dispositivos que entrega el emparejamiento;
* los mismos `purge_disconnected_clients` y `keep_disconnected_clients` (los límites de dispositivos se cuentan con ellos);
* la misma zona horaria (`TZ`): las programaciones se disparan a la hora cron de la zona del nodo;
* el mismo almacén de grabaciones de escritorio (servidor 0.38.0 y posteriores): el mismo `[recordings]
  desktop_bucket`, o un `desktop_directory` que sea un único directorio compartido por todos los nodos (consulta
  [dónde se guardan las grabaciones de escritorio](/docs/remote-access/session-recording/#where-desktop-recordings-are-kept));
* su **propio** `[cluster] node_id`. Dos nodos con el mismo ID reclamarían ambos los mismos clientes.

### Roles de los nodos {#node-roles}

`[storage] role` define lo que sirve un proceso:

| Rol | Sirve | Login de base de datos |
| --- | --- | --- |
| `all` (predeterminado) | la API, la interfaz y la escucha de clientes | el rol de aplicación |
| `api` | la API y la interfaz; sin escucha de clientes | el rol de aplicación |
| `device` | solo la escucha de clientes (`[api] address` debe estar vacío) | el rol de dispositivos |

Un **proceso de dispositivos** se conecta con el rol de dispositivos, más restringido: solo puede llamar a las funciones
que necesitan los dispositivos (comprobación de
credenciales, registros de clientes, reglas de túneles, las funciones de ingesta), y nunca leer usuarios, tokens, sesiones ni el almacén seguro. Lo que
informan los dispositivos va a un outbox local (`outbox.db` en su directorio de datos) y se envía a la base de datos por lotes,
de modo que no se pierde nada mientras la base de datos está brevemente inaccesible. Un proceso de dispositivos no necesita `jwt_secret` ni `[vault]`.
Una intrusión a través de la escucha de clientes acaba en un proceso que no puede leer cuentas.

Los clústeres pequeños pueden ejecutar un proceso `all` por nodo. Para el aislamiento más fuerte, ejecuta dos procesos del mismo binario
en cada nodo, con usuarios del sistema distintos y logins de base de datos distintos: un proceso `api` y un proceso `device`,
ambos con el mismo `node_id`.

### Llamadas entre nodos {#peer-calls}

Sin llamadas entre nodos, solo **un** nodo puede aceptar conexiones de clientes. Ejecútalo con `role = "all"` y todos los demás nodos
con `role = "api"`. El nodo `all` mantiene una concesión (lease) en la base de datos; un segundo nodo `all` se niega a arrancar («node …
accepts the client connections of this database») hasta que el primero lleve un minuto detenido. Los nodos de API responden
«client is not connected» al trabajo sobre clientes (comandos, scripts, túneles), así que envía ese trabajo al nodo `all`.

Con llamadas entre nodos, cualquier número de nodos acepta clientes, y cada proceso de API puede trabajar con cualquier cliente: busca en la base de datos el
nodo que tiene la conexión del cliente y le pasa el trabajo (comandos y scripts con salida en directo,
subidas, túneles, comprobaciones de puertos, estado de actualizaciones, etiquetas y rótulos). Los nodos se llaman entre sí por HTTPS con TLS mutuo:

```toml
[cluster]
  node_id = "node-1"
  region = "us-central1"            # informativo
  ## Dónde llegan los demás nodos a este proceso (solo procesos con escucha de clientes).
  peer_address = "10.20.0.5:7443"
  #peer_listen = "0.0.0.0:7443"     # la dirección de escucha, si no es peer_address
  trust_domain = "rport"            # predeterminado
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/node.crt"
  key_file = "/etc/rport/peer/node.key"
```

Las llamadas entre nodos están activadas cuando se definen los archivos de certificado. Todos los certificados proceden
de una misma CA y llevan el node id y los
roles del proceso como URI `spiffe://<trust_domain>/role/<role>/node/<node_id>`: el rol `api` para un proceso que hace
llamadas, `device` para uno que las responde, y ambos para un proceso `all`. Un proceso solo responde a quien llama con el rol `api`,
de modo que un proceso de dispositivos no puede hacer que otros nodos ejecuten comandos, y quien llama comprueba que el certificado que responde es
el `device` del nodo que indica la base de datos. Los archivos de certificado se vuelven a leer cuando cambian, así que los certificados de corta duración
se pueden rotar sin reiniciar.

Emitir los certificados depende de tu despliegue. Para desarrollo y pruebas, `rportd cluster ca` y
`rportd cluster cert` crean una CA y certificados de nodo. También solo para desarrollo, `peer_secret_file` (un secreto
compartido de al menos 16 caracteres) con `insecure_dev = true` sustituye a los certificados: HTTP sin cifrar, y cualquiera con
el secreto puede hacerse pasar por cualquier rol. Haz que el puerto entre nodos solo sea accesible desde los propios nodos del clúster.

### Un proceso de API y un proceso de dispositivos {#an-api-process-and-a-device-process}

Las dos mitades de un nodo, que comparten `node_id`, `key_seed` y la CA. El proceso de API:

```toml
[server]
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-api"

[api]
  address = "0.0.0.0:3000"
  base_url = "https://procy.example.com"
  jwt_secret = "…"
  doc_root = "/opt/procy/docroot"
  trusted_proxies = ["10.0.0.0/8"]

[storage]
  backend = "postgres"
  dsn_file = "/etc/rport/api-dsn"
  role = "api"

[vault]
  key_provider = "kms"
  kms_key = "projects/…/cryptoKeys/…"

[cluster]
  node_id = "node-1"
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/api.crt"
  key_file = "/etc/rport/peer/api.key"
```

El proceso de dispositivos:

```toml
[server]
  address = "0.0.0.0:8080"
  url = ["https://connect.example.com"]
  key_seed = "…"
  data_dir = "/var/lib/rport-device"
  ## el nombre público propio de este nodo: a los túneles abiertos aquí se llega a través de él
  tunnel_host = "node-1.connect.example.com"
  used_ports = ['20000-30000']

[api]
  address = ""

[storage]
  backend = "postgres"
  dsn_file = "/etc/rport/device-dsn"
  role = "device"

[cluster]
  node_id = "node-1"
  peer_address = "10.20.0.5:7443"
  peer_listen = "0.0.0.0:7443"
  ca_file = "/etc/rport/peer/ca.crt"
  cert_file = "/etc/rport/peer/device.crt"
  key_file = "/etc/rport/peer/device.key"
```

Si activas la [medición o la facturación](/docs/self-hosting/payment-provider/), define `[metering]` y `[billing]` en ambos
procesos: los procesos de dispositivos también cuentan los bytes de los túneles y aplican los límites de transferencia.

### Balanceador de carga {#load-balancer}

Usa dos nombres de host, por ejemplo `procy.example.com` para la interfaz y la API, y `connect.example.com` para los dispositivos.

* **La interfaz y la API** van a los procesos de API (o `all`). Mantenlos cerca de la base de datos: una petición a la API hace muchas
  consultas seguidas, así que un proceso de API a una región de distancia es mucho más lento.
* **Los dispositivos** van a los procesos de dispositivos (o `all`) de todas las regiones. Las conexiones de los dispositivos son websockets de larga duración:
  fija el tiempo límite del backend muy por encima del keepalive del cliente, y drena las conexiones poco a poco cuando un nodo se retira.
  Los dispositivos se reconectan solos a otro nodo.
* **TLS** termina en el balanceador de carga; enumera sus direcciones en `trusted_proxies` de los procesos de API. Detrás de un balanceador
  de carga, todos los dispositivos parecen venir de sus direcciones, así que define `max_failed_login = 0` en `[server]` de los procesos de
  dispositivos, o la contraseña errónea de un dispositivo bloqueará a todos (consulta
  [proteger el servidor](/docs/self-hosting/securing-the-server/)).
* **Los túneles** no pasan por el balanceador de carga: a un túnel de puerto se llega por el `tunnel_host` del nodo que lo tiene, más su
  puerto, así que da a cada nodo de dispositivos su propio nombre público y abre sus `used_ports` en el firewall. Los puertos se asignan
  por nodo. Los [túneles en subdominios](/docs/remote-access/tunnels-on-subdomains/) todavía no se configuran por nodo.

Parte del estado se queda en el proceso de API que lo creó. Si varios procesos de API sirven la interfaz, el balanceador de carga debe
enviar las peticiones de un usuario siempre al mismo (afinidad de sesión) para:

* el inicio de sesión de doble factor: el código enviado al iniciar sesión solo lo conoce el proceso que lo envió;
* los intentos de inicio de sesión y los bloqueos: cada proceso cuenta por su cuenta los inicios de sesión fallidos;
* los códigos de emparejamiento de dispositivos;
* la salida en directo de los trabajos en la interfaz (websockets) y las subidas en curso.

### Cómo se mantienen sincronizados los nodos {#how-the-nodes-stay-in-sync}

* **Cachés.** Cada nodo guarda en caché los clientes y las sesiones de la API. Un cambio en un nodo llega a los demás en aproximadamente un segundo
  a través de un canal de cambios en la base de datos (`NOTIFY` más sondeo). Una sesión revocada en un nodo (cierre de sesión, cambio de
  contraseña, usuario eliminado) la rechazan los demás. Un nodo que no puede leer un cliente o una programación modificados lo reintenta cada
  pocos segundos hasta que lo consigue.
* **Trabajo en segundo plano.** Las limpiezas, la depuración de la biblioteca, los resúmenes de medición y los trabajos
  de facturación se ejecutan en un nodo cada vez: un nodo
  toma una concesión en la base de datos y la renueva; cuando se detiene, otro toma el relevo en aproximadamente uno y medio
  intervalos.
* **Programaciones.** Todos los nodos conocen todas las programaciones. Cada ejecución se registra en la base de datos antes de empezar, así que empieza
  una sola vez por muchos nodos que deban iniciarla. Sin llamadas entre nodos, solo el nodo `all` inicia ejecuciones.
* **Dispositivos conectados.** Los procesos de dispositivos registran cada conexión en la base de datos y la renuevan cada 20 segundos. Un
  dispositivo que se conecta a un segundo nodo sustituye su sesión anterior. Cuando un nodo muere sin avisar, sus dispositivos aparecen
  desconectados en aproximadamente un minuto.
* **Reiniciar un nodo.** Sus dispositivos se vuelven a conectar al cabo de unos 5 a 16 segundos, quizá a otro nodo. El trabajo para un
  dispositivo que perdió la conexión hace menos de unos 30 segundos (comandos, scripts, túneles, subidas, terminales) lo espera
  hasta unos 20 segundos, y falla como «client is not connected» si el dispositivo tarda más. Un comando que puede
  haber llegado al dispositivo nunca se envía dos veces: si la conexión entre los nodos se corta antes de la respuesta, el error
  indica que no se sabe si el comando se ejecutó.
* **Túneles tras un reinicio.** Los túneles de un dispositivo vuelven cuando se reconecta, al nodo reiniciado o a
  otro: el nodo los lee de la base de datos, y un proceso de dispositivos también de su outbox, de modo que un túnel
  cerrado justo antes del reinicio sigue cerrado. Cada uno se comprueba de nuevo como si se abriera en ese momento (consulta
  [cuando el dispositivo se reconecta](/docs/remote-access/managing-tunnels/#when-the-device-reconnects)). Los nodos de la 0.41 y
  anteriores no lo hacen; un clúster con ambos solo recupera los túneles en los nodos más nuevos. No necesita migración ni ningún
  derecho nuevo para el rol de dispositivos. Un proceso de dispositivos envía su outbox antes de detenerse, y responde al cierre de un túnel
  en cuanto la base de datos lo tiene. Su archivo outbox recibe un índice de estados de cliente en el primer arranque; la 0.41 puede seguir usando el
  archivo. Mientras el clúster tenga nodos de ambas versiones, no muevas dispositivos entre organizaciones: un túnel escrito por la
  0.41 no registra su organización, así que un nodo más nuevo podría volver a iniciarlo en la nueva organización del dispositivo.

### Operar un clúster {#operating-a-cluster}

* **Las transacciones largas retienen a todos los nodos.** Una transacción que se deja abierta en la base de datos (una sesión `psql` inactiva que
  cambió algo, una importación larga) retrasa el canal de cambios hasta que termina; los nodos registran un aviso. Define
  `idle_in_transaction_session_timeout` en la base de datos, y es preferible un servidor de base de datos que no ejecute también transacciones largas
  de otras aplicaciones.
* **El canal de cambios conserva tres días.** Un nodo detenido más tiempo (o aislado de la base de datos) vuelve a cargar lo que
  tiene en caché.
* **Tras restaurar un volcado en otro servidor de Postgres**, ejecuta `rportd migrate` antes de arrancar los nodos: restablece
  el canal de cambios, cuyos IDs de transacción proceden del servidor antiguo. Hasta entonces, los nodos se niegan a arrancar.
* **Cuando la base de datos está caída**, los dispositivos conectados conservan sus sesiones y túneles, y los procesos de dispositivos encolan los resultados
  en su outbox. Las nuevas conexiones de dispositivos se rechazan y se reintentan, y la interfaz y la API devuelven errores.
* **Qué nodo sirve qué.** La página **Servidores** de la consola de operadores enumera los nodos con escucha de clientes, su
  estado, su versión, los dispositivos en línea y el tráfico ([Organizaciones](/docs/self-hosting/multi-tenancy/)).

## Organizaciones, registro y facturación {#organizations-signup-and-billing}

Estas funciones necesitan Postgres y tienen sus propias páginas:

* [Organizaciones](/docs/self-hosting/multi-tenancy/): operadores de la plataforma, organizaciones, miembros de varias
  organizaciones, límites de dispositivos y registro de autoservicio.
* [Uso, planes y pagos](/docs/self-hosting/payment-provider/): medición, planes de facturación, límites de transferencia y
  Stripe.
* [Iniciar sesión con Google o Microsoft](/docs/self-hosting/oidc/): obligatorio para los operadores de la plataforma.

## Desarrollo {#developing}

`go run ./server/storage/postgres/pgtest/devdb` inicia un Postgres desechable sin Docker y muestra una sección `[storage]`
para él. Ejecuta las pruebas de Postgres con `make test-postgres`, o con `RPORT_TEST_POSTGRES_URL` apuntando a una URL de
superusuario; sin ella, se omiten.
