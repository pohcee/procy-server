---
title: "Intégration avec un watchdog"
weight: 70
slug: watchdog-integration
source_hash: 077f027fd58e6ba99ddfdfd67d28c8331e57c4241021ef5858facff2111021c8
---
{{< toc >}}

Le client Procy se reconnecte de lui-même après une coupure de connexion, si bien que la plupart des appareils n’ont pas besoin de watchdog. N’activez
l’intégration avec un watchdog que si vous constatez qu’un processus client continue de tourner mais cesse d’essayer de se connecter. Un watchdog,
celui de systemd sous Linux ou votre propre script sous Windows, peut alors le redémarrer. Cette page s’applique à Procy hébergé et aux serveurs
auto-hébergés.

## L’activer {#turn-it-on}

Dans `rport.conf`, dans la section `[connection]` :

```toml
[connection]
  watchdog_integration = true
  ## Obligatoire : keep_alive doit être activé, et max_retry_count doit être illimité (-1, la valeur par défaut).
  keep_alive = '3m'
  max_retry_interval = '3m'
```

Redémarrez le client.

## Le fichier d’état {#the-state-file}

Lorsque l’intégration est activée, le client écrit `state.json` dans son répertoire de données (`/var/lib/rport` sous Linux,
`C:\Program Files\rport\data` sous Windows en cas d’installation avec le programme d’installation) :

```json
{
  "last_update": "2026-11-15T10:37:25.643839+02:00",
  "last_update_ts": 1763195845,
  "last_state": "connected",
  "last_message": "ping to 203.0.113.10:80 succeeded within 14.682823ms"
}
```

`last_update` et `last_update_ts` (un horodatage Unix) indiquent quand le fichier a été écrit pour la dernière fois. Fondez votre watchdog sur
ces valeurs : tant qu’elles continuent d’avancer, le client fonctionne.

`last_state` vaut l’une des valeurs suivantes :

- `initialized` : l’intégration a démarré, mais l’état du client n’est pas encore connu ;
- `connected` : le client est connecté au serveur ;
- `reconnecting` : le client n’est pas connecté et tente de se reconnecter.

`last_message` vaut `ping to {server} succeeded within {latency}`, `Connected to {server} within {latency}` ou
`Retrying in {time}...`.

Le fichier est écrit lorsque le client se connecte, à chaque ping vers le serveur (tous les `keep_alive`) et à chaque
tentative de reconnexion (au plus tous les `max_retry_interval`). S’il est plus ancien que le plus grand de ces deux intervalles,
le client est bloqué et doit être redémarré.

## Linux : le watchdog de systemd {#linux-the-systemd-watchdog}

Sous Linux, systemd dispose d’un watchdog intégré. Lorsque l’intégration est activée, le client détecte que systemd fournit un
socket de watchdog et lui envoie un signal lors des mêmes événements. Ajoutez `WatchdogSec` au service du client :

```shell
sudo systemctl edit rport
```

```text
[Service]
WatchdogSec=200
```

Redémarrez-le ensuite avec `sudo systemctl restart rport`. Si systemd ne reçoit aucun signal dans le délai `WatchdogSec`, il redémarre le
client. Réglez `WatchdogSec` un peu au-dessus de `keep_alive` et de `max_retry_interval`. Avec les deux à 3 minutes, 200
secondes conviennent bien. Des intervalles plus courts permettent au watchdog d’agir plus tôt, mais le client consomme davantage de bande passante au repos.

Avec `log_level = "debug"`, le client consigne `Using NOTIFY_SOCKET ... for systemd watchdog integration` lorsqu’il a trouvé
le socket. Il écrit aussi `state.json`, ce qui vous permet de voir ce qui se passe.

## Windows : une tâche planifiée {#windows-a-scheduled-task}

Le service Windows n’a pas de watchdog intégré. Créez une tâche planifiée qui exécute toutes les quelques minutes une vérification comme celle-ci :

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
