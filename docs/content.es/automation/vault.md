---
title: "Almacén seguro: compartir contraseñas y secretos"
weight: 50
slug: vault
source_hash: 74aebd628918ca65a5988a008773f81d6cb5a48e0e37a6f69087cfa5e1b56730
---
{{< toc >}}

El almacén seguro guarda contraseñas, claves y notas en el servidor, cifradas, para que tu equipo pueda compartirlas sin ir copiándolas
de un lado a otro. Una entrada puede pertenecer a un dispositivo o ser global, y puede limitarse a un grupo de usuarios. Esta página se aplica
a Procy alojado y a los servidores autoalojados; solo cambia el [desbloqueo](#self-hosted-initialize-unlock-and-lock).

* **Procy alojado:** el almacén seguro está listo para usarse. Las entradas de cada organización se cifran con la clave propia de la
  organización; no hay frase de contraseña y el almacén seguro nunca se bloquea.
* **Autoalojado:** un administrador define una frase de contraseña una vez y desbloquea con ella el almacén seguro tras cada reinicio del
  servidor (salvo que el servidor use un proveedor de claves; ver más abajo).

Tu grupo de usuarios necesita el permiso **vault** (consulta [permisos](/docs/hosted/permissions-model/)).

## Usar el almacén seguro en la interfaz web {#use-the-vault-in-the-web-interface}

Abre **Ajustes → Almacén seguro**. Las entradas se agrupan en entradas globales y entradas por dispositivo.

Haz clic en **Añadir entrada** y rellena:

**Clave**
: Un nombre para la entrada, como `router admin password`.

**Tipo**
: `secret` (predeterminado), `text`, `string` o `markdown`. El tipo indica a la interfaz cómo mostrar el valor.

**ID de cliente (opcional)**
: El dispositivo al que pertenece la entrada. Déjalo vacío para una entrada global.

**Grupo de usuarios requerido (opcional)**
: Si se define, solo los miembros de este grupo de usuarios pueden leer, cambiar o eliminar el valor.

**Valor**
: El propio secreto. Solo se cifra este campo; la clave, el ID de cliente y los demás campos se guardan en texto
  plano, así que no pongas secretos en ellos.

Usa el menú junto a una entrada para verla, editarla o eliminarla.

{{< hint type=tip >}}
Para los inicios de sesión de SSH y de escritorio remoto, usa las [credenciales](/docs/remote-access/terminal/#credentials) del dispositivo en lugar
de entradas del almacén seguro: así las personas pueden usar una contraseña sin verla. Para una clave que solo usas tú, consulta [tus propias claves
SSH](/docs/remote-access/terminal/#your-own-ssh-keys), que también se cifran con la clave del almacén seguro. Una entrada `ssh-user`
sigue funcionando en los dispositivos sin credencial SSH. `procy-metadata` muestra todas las entradas del almacén seguro de un dispositivo.
{{< /hint >}}

## Usar el almacén seguro a través de la API {#use-the-vault-through-the-api}

Los ejemplos usan un [token de API](/docs/api-and-cli/api-authentication/) y Procy alojado:

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Añadir una entrada:

```shell
curl -s -u "$CREDS" -X POST "$PROCY/vault" \
  -H 'Content-Type: application/json' \
  --data-raw '{
    "client_id": "client123",
    "required_group": "",
    "key": "asset-tag",
    "value": "A-1042",
    "type": "string"
  }' | jq
```

La respuesta contiene el `id` de la nueva entrada.

Enumerar las entradas (sin sus valores):

```shell
curl -s -g -u "$CREDS" "$PROCY/vault?filter[client_id]=client123&sort=key" | jq
```

Leer una entrada con su valor descifrado:

```shell
curl -s -u "$CREDS" "$PROCY/vault/5" | jq
```

```json
{
  "data": {
    "id": 5,
    "client_id": "client123",
    "required_group": "",
    "key": "asset-tag",
    "value": "A-1042",
    "type": "string",
    "created_at": "2026-11-25T09:46:07Z",
    "created_by": "you@example.com",
    "updated_at": "2026-11-25T09:46:07Z",
    "updated_by": "you@example.com"
  }
}
```

Modifica una entrada con `PUT /vault/{id}` y el cuerpo completo (todos los campos, como al añadirla), y elimínala con
`DELETE /vault/{id}`.

Las listas se pueden ordenar y filtrar por `id`, `client_id`, `created_by`, `created_at` y `key`, por ejemplo
`?sort=-created_at` (las más recientes primero) o `?filter[key]=one,two` (cualquiera de las dos claves). Con curl, pasa `-g` para que los corchetes no
se interpreten como patrones.

## Hacer una copia de seguridad del almacén seguro {#back-up-the-vault}

Si se pierde la clave del almacén seguro (en servidores autoalojados, la frase de contraseña), sus valores no se pueden leer. Guarda una copia de seguridad de los
valores, por ejemplo con este script. Necesita un token de API de un miembro de un grupo que pueda leer todas las entradas.

```bash
#!/bin/sh
set -e
PROCY=https://procy.sh/api/v1
CREDS='you@example.com:<api-token>'
DIR=./vault-backup
mkdir -p "$DIR"
for ID in $(curl -sf -u "$CREDS" "$PROCY/vault" | jq -r '.data[].id'); do
  curl -sf -u "$CREDS" "$PROCY/vault/$ID" -o "$DIR/$ID.json"
done
tar czf vault-backup.tar.gz "$DIR"
# eliminar las copias en texto plano
find "$DIR" -type f -exec shred -u {} \;
rm -rf "$DIR"
```

El archivo comprimido contiene los valores en texto plano. Guárdalo cifrado.

## Autoalojado: inicializar, desbloquear y bloquear {#self-hosted-initialize-unlock-and-lock}

**Solo autoalojado.** En un servidor independiente, el almacén seguro está protegido por una frase de contraseña de 4 a 32 bytes. El servidor solo guarda
la frase de contraseña en memoria, así que el almacén seguro queda **bloqueado** tras cada reinicio hasta que un administrador lo desbloquea. Si se
pierde la frase de contraseña, los valores se pierden con ella.

En la interfaz web, **Ajustes → Almacén seguro** muestra **Inicializar el almacén seguro** la primera vez (escribe y repite la
frase de contraseña), **Desbloquear el almacén seguro** cuando está bloqueado y **Bloquear almacén seguro** mientras está desbloqueado. A través de la API
(solo administradores):

```shell
# estado: "init" es "uninitialized" o "setup-completed", "status" es "locked" o "unlocked"
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/vault-admin | jq

# inicializar, una sola vez
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/vault-admin/init \
  -H 'Content-Type: application/json' --data-raw '{"password": "<VAULT_PASSPHRASE>"}'

# desbloquear tras un reinicio
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/vault-admin/sesame \
  -H 'Content-Type: application/json' --data-raw '{"password": "<VAULT_PASSPHRASE>"}'

# bloquear
curl -s -u admin:$PASSWORD -X DELETE https://procy.example.com/api/v1/vault-admin/sesame
```

Haz una copia de seguridad de la base de datos del almacén seguro, en el directorio de datos del servidor, junto con la frase de contraseña.

Un servidor con Postgres puede proteger en cambio el almacén seguro con un proveedor de claves, `[vault] key_provider = "kms"` (Cloud KMS)
o `"local"` (un archivo de clave): cada inquilino obtiene su propia clave, no hay frase de contraseña y el almacén seguro nunca se bloquea. La
interfaz web oculta entonces los formularios de la frase de contraseña. Consulta [el almacén seguro en Postgres](/docs/self-hosting/postgres/#the-vault).
