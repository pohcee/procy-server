---
title: "Estado de las actualizaciones del sistema operativo"
weight: 50
slug: supervising-update-status
source_hash: 1c6893d024d044c38ff6c43f1122d5223e435e69616da4e93b844987d1513e82
---
{{< toc >}}

El cliente de Procy comprueba periódicamente qué actualizaciones del sistema operativo hay pendientes en su dispositivo y envía un resumen
al servidor. Ves el nivel de parches de todos tus dispositivos en un solo lugar, sin iniciar sesión en cada uno. Esta página
se aplica a Procy alojado y a los servidores autoalojados.

Esta página trata de las actualizaciones del sistema operativo. Para ver el resultado de la última actualización del propio cliente de Procy, ejecuta
`procy service update --status` en el dispositivo (consulta [Actualizar los clientes](/docs/devices/client-pairing/#updating-clients)).

## Dónde verlo {#where-to-see-it}

Abre un dispositivo y ve a su pestaña **Inventario**. La tarjeta **Estado de las actualizaciones** muestra el número de actualizaciones pendientes y de
actualizaciones de seguridad, si hay un reinicio pendiente y cuándo comprobó el cliente por última vez. También enumera cada actualización pendiente.

A través de la API, cada dispositivo tiene un objeto `updates_status`:

```json
{
  "updates_status": {
    "refreshed": "2026-11-16T06:45:56Z",
    "updates_available": 109,
    "security_updates_available": 41,
    "update_summaries": [
      {
        "title": "libatomic1",
        "description": "libatomic1 10.3.0-1ubuntu1~20.04 Ubuntu:20.04/focal-updates, Ubuntu:20.04/focal-security [amd64]",
        "reboot_required": false,
        "is_security_update": true
      }
    ],
    "reboot_pending": false
  }
}
```

Haz clic en **Actualizar** junto al estado para que un dispositivo conectado vuelva a comprobarlo ahora; a través de la API,
`POST /api/v1/clients/{client_id}/updates-status` hace lo mismo.

Para instalar las actualizaciones, ejecuta el elemento integrado **OS updates** de la **Biblioteca de scripts** en un dispositivo o en un grupo
de clientes. Instala todas las actualizaciones pendientes y reinicia el dispositivo si hace falta.
Cuando termina, el dispositivo vuelve a informar de su estado. Un dispositivo que sigue mostrando **Reinicio pendiente** (por ejemplo,
un host que ejecuta el servidor de Procy, al que OS updates nunca reinicia) se puede reiniciar con el elemento integrado **Restart**;
la página Dispositivos puede filtrar por **Reinicio pendiente** y reiniciar los dispositivos seleccionados.

## Sistemas compatibles {#supported-systems}

- Debian y Ubuntu, con `apt-get`
- Red Hat, CentOS y sus derivados, con `yum` o `dnf`
- SUSE, con `zypper`
- Windows, con Windows Update

## Con qué frecuencia comprueba {#how-often-it-checks}

El cliente comprueba cada 4 horas de forma predeterminada. Cámbialo con `updates_interval` en la sección `[client]` de
`rport.conf`, con la unidad `h` (horas) o `m` (minutos):

```toml
[client]
  updates_interval = '4h'
```

`updates_interval = '0'` desactiva la función. En ese caso también se rechaza una actualización solicitada desde el servidor.

## Reglas de sudo (Linux) {#sudo-rules-linux}

En Debian, Ubuntu y SUSE solo root puede actualizar las listas de paquetes, y el cliente se ejecuta con el usuario sin privilegios `rport`.
El [instalador](/docs/devices/install-and-run-a-client/) crea la regla de sudo que necesita. Si instalaste el
cliente a mano, crea tú mismo `/etc/sudoers.d/rport-update-status`.

Debian y Ubuntu:

```text
rport ALL=NOPASSWD: SETENV: /usr/bin/apt-get update -o Debug\:\:NoLocking=true
```

SUSE:

```text
rport ALL=NOPASSWD: SETENV: /usr/bin/zypper refresh *
```
