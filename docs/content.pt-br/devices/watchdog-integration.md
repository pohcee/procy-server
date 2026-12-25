---
title: "Integração com watchdog"
weight: 70
slug: watchdog-integration
source_hash: 077f027fd58e6ba99ddfdfd67d28c8331e57c4241021ef5858facff2111021c8
---
{{< toc >}}

O cliente Procy se reconecta sozinho depois de uma queda de conexão, então a maioria dos dispositivos não precisa de watchdog. Ative a
integração com watchdog só se você notar um processo do cliente que continua rodando, mas para de tentar se conectar. Aí um watchdog,
o do systemd no Linux ou um script seu no Windows, pode reiniciá-lo. Esta página vale para o Procy hospedado e para servidores
auto-hospedados.

## Ativar {#turn-it-on}

No `rport.conf`, na seção `[connection]`:

```toml
[connection]
  watchdog_integration = true
  ## Obrigatório: keep_alive precisa estar ativado, e max_retry_count precisa ser ilimitado (-1, o padrão).
  keep_alive = '3m'
  max_retry_interval = '3m'
```

Reinicie o cliente.

## O arquivo de estado {#the-state-file}

Com a integração ativada, o cliente grava `state.json` no diretório de dados dele (`/var/lib/rport` no Linux,
`C:\Program Files\rport\data` no Windows quando instalado com o instalador):

```json
{
  "last_update": "2026-11-15T10:37:25.643839+02:00",
  "last_update_ts": 1763195845,
  "last_state": "connected",
  "last_message": "ping to 203.0.113.10:80 succeeded within 14.682823ms"
}
```

`last_update` e `last_update_ts` (um timestamp Unix) informam quando o arquivo foi gravado pela última vez. Baseie o seu watchdog
neles: enquanto eles continuam avançando, o cliente está funcionando.

`last_state` é um destes:

- `initialized`: a integração começou, mas o estado do cliente ainda não é conhecido;
- `connected`: o cliente está conectado ao servidor;
- `reconnecting`: o cliente não está conectado e está tentando se reconectar.

`last_message` é um destes: `ping to {server} succeeded within {latency}`, `Connected to {server} within {latency}` ou
`Retrying in {time}...`.

O arquivo é gravado quando o cliente se conecta, a cada ping ao servidor (a cada `keep_alive`) e a cada
tentativa de reconexão (no máximo a cada `max_retry_interval`). Se ele for mais antigo que o maior desses dois intervalos,
o cliente travou e deve ser reiniciado.

## Linux: o watchdog do systemd {#linux-the-systemd-watchdog}

No Linux, o systemd tem um watchdog embutido. Com a integração ativada, o cliente percebe quando o systemd oferece um
socket de watchdog e informa a ele nos mesmos eventos. Adicione `WatchdogSec` ao serviço do cliente:

```shell
sudo systemctl edit rport
```

```text
[Service]
WatchdogSec=200
```

Depois, reinicie-o com `sudo systemctl restart rport`. Se o systemd não receber nenhum aviso dentro de `WatchdogSec`, ele reinicia o
cliente. Defina `WatchdogSec` um pouco maior que `keep_alive` e `max_retry_interval`. Com os dois em 3 minutos, 200
segundos funcionam bem. Intervalos mais curtos deixam o watchdog agir mais cedo, mas o cliente usa mais largura de banda quando ocioso.

Com `log_level = "debug"`, o cliente registra `Using NOTIFY_SOCKET ... for systemd watchdog integration` quando encontra
o socket. Ele também grava `state.json`, para você ver o que está acontecendo.

## Windows: uma tarefa agendada {#windows-a-scheduled-task}

O serviço do Windows não tem watchdog embutido. Crie uma tarefa agendada que execute uma verificação como esta a cada poucos minutos:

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
