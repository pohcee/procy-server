---
title: "Integración con watchdog"
weight: 70
slug: watchdog-integration
source_hash: 077f027fd58e6ba99ddfdfd67d28c8331e57c4241021ef5858facff2111021c8
---
{{< toc >}}

El cliente de Procy se reconecta solo tras una conexión rota, así que la mayoría de los dispositivos no necesitan un watchdog. Activa la
integración con watchdog solo si ves un proceso del cliente que sigue en marcha pero deja de intentar conectarse. En ese caso, un watchdog,
el de systemd en Linux o tu propio script en Windows, puede reiniciarlo. Esta página se aplica a Procy alojado y a los servidores
autoalojados.

## Activarla {#turn-it-on}

En `rport.conf`, en la sección `[connection]`:

```toml
[connection]
  watchdog_integration = true
  ## Obligatorio: keep_alive debe estar activado y max_retry_count debe ser ilimitado (-1, el valor predeterminado).
  keep_alive = '3m'
  max_retry_interval = '3m'
```

Reinicia el cliente.

## El archivo de estado {#the-state-file}

Con la integración activada, el cliente escribe `state.json` en su directorio de datos (`/var/lib/rport` en Linux,
`C:\Program Files\rport\data` en Windows si se instaló con el instalador):

```json
{
  "last_update": "2026-11-15T10:37:25.643839+02:00",
  "last_update_ts": 1763195845,
  "last_state": "connected",
  "last_message": "ping to 203.0.113.10:80 succeeded within 14.682823ms"
}
```

`last_update` y `last_update_ts` (una marca de tiempo Unix) indican cuándo se escribió el archivo por última vez. Basa tu watchdog en
ellos: mientras sigan avanzando, el cliente funciona.

`last_state` es uno de estos:

- `initialized`: la integración se ha iniciado, pero aún no se conoce el estado del cliente;
- `connected`: el cliente está conectado al servidor;
- `reconnecting`: el cliente no está conectado y está intentando reconectarse.

`last_message` es uno de `ping to {server} succeeded within {latency}`, `Connected to {server} within {latency}` o
`Retrying in {time}...`.

El archivo se escribe cuando el cliente se conecta, en cada ping al servidor (cada `keep_alive`) y en cada intento de
reconexión (como mucho cada `max_retry_interval`). Si es más antiguo que el mayor de estos dos intervalos,
el cliente está colgado y debería reiniciarse.

## Linux: el watchdog de systemd {#linux-the-systemd-watchdog}

En Linux, systemd tiene un watchdog integrado. Con la integración activada, el cliente detecta cuando systemd le proporciona un
socket de watchdog y le informa en los mismos eventos. Añade `WatchdogSec` al servicio del cliente:

```shell
sudo systemctl edit rport
```

```text
[Service]
WatchdogSec=200
```

Después reinícialo con `sudo systemctl restart rport`. Si systemd no recibe ningún aviso dentro de `WatchdogSec`, reinicia el
cliente. Fija `WatchdogSec` un poco por encima de `keep_alive` y `max_retry_interval`. Con ambos a 3 minutos, 200
segundos funcionan bien. Intervalos más cortos permiten que el watchdog actúe antes, pero el cliente consume más ancho de banda en reposo.

Con `log_level = "debug"`, el cliente registra `Using NOTIFY_SOCKET ... for systemd watchdog integration` cuando ha encontrado
el socket. También escribe `state.json`, así que puedes ver lo que está pasando.

## Windows: una tarea programada {#windows-a-scheduled-task}

El servicio de Windows no tiene un watchdog integrado. Crea una tarea programada que ejecute una comprobación como esta cada pocos minutos:

```powershell
$stateFile = 'C:\Program Files\rport\data\state.json'
$thresholdSec = 600

$now = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds()
$lastUpdate = (Get-Content $stateFile | ConvertFrom-Json).last_update_ts
$diff = $now - $lastUpdate
if ($diff -gt $thresholdSec) {
    Write-Output "Procy client hangs. No activity for $diff seconds."
    Restart-Service rport
} else {
    Write-Output "Procy client is running fine. Last activity $diff seconds ago."
}
```
