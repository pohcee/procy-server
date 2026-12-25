---
title: "État des mises à jour du système"
weight: 50
slug: supervising-update-status
source_hash: 1c6893d024d044c38ff6c43f1122d5223e435e69616da4e93b844987d1513e82
---
{{< toc >}}

Le client Procy vérifie régulièrement quelles mises à jour du système d’exploitation sont en attente sur son appareil et en envoie un résumé au
serveur. Vous voyez le niveau de correctifs de tous vos appareils au même endroit, sans vous connecter à chacun d’eux. Cette page
s’applique à Procy hébergé et aux serveurs auto-hébergés.

Cette page concerne les mises à jour du système d’exploitation. Pour le résultat de la dernière mise à jour du client Procy lui-même, exécutez
`procy service update --status` sur l’appareil (voir [Mettre à jour les clients](/docs/devices/client-pairing/#updating-clients)).

## Où le consulter {#where-to-see-it}

Ouvrez un appareil et allez dans son onglet **Inventaire**. La carte **État des mises à jour** indique le nombre de mises à jour et de
mises à jour de sécurité en attente, si un redémarrage est en attente et quand le client a vérifié pour la dernière fois. Elle liste aussi chaque mise à jour en attente.

Par l’API, chaque appareil possède un objet `updates_status` :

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

Cliquez sur **Actualiser** à côté de l’état pour qu’un appareil connecté vérifie de nouveau tout de suite ; par l’API,
`POST /api/v1/clients/{client_id}/updates-status` fait la même chose.

Pour installer les mises à jour, exécutez l’élément intégré **OS updates** de la **Bibliothèque de scripts** sur un appareil ou un groupe de
clients. Il installe toutes les mises à jour en attente et redémarre l’appareil si nécessaire.
Une fois terminé, l’appareil transmet de nouveau son état. Un appareil qui affiche toujours **Redémarrage en attente** (par exemple
un hôte qui exécute le serveur Procy, qu’OS updates ne redémarre jamais) peut être redémarré avec l’élément intégré **Restart** ;
la page Appareils peut filtrer sur **Redémarrage en attente** et redémarrer les appareils sélectionnés.

## Systèmes pris en charge {#supported-systems}

- Debian et Ubuntu, avec `apt-get`
- Red Hat, CentOS et leurs dérivés, avec `yum` ou `dnf`
- SUSE, avec `zypper`
- Windows, avec Windows Update

## Fréquence des vérifications {#how-often-it-checks}

Le client vérifie toutes les 4 heures par défaut. Modifiez cela avec `updates_interval` dans la section `[client]` de
`rport.conf`, avec l’unité `h` (heures) ou `m` (minutes) :

```toml
[client]
  updates_interval = '4h'
```

`updates_interval = '0'` désactive la fonctionnalité. Une actualisation demandée par le serveur est alors refusée elle aussi.

## Règles sudo (Linux) {#sudo-rules-linux}

Sous Debian, Ubuntu et SUSE, seul root peut actualiser les listes de paquets, et le client s’exécute sous l’utilisateur non privilégié `rport`.
Le [programme d’installation](/docs/devices/install-and-run-a-client/) crée la règle sudo nécessaire. Si vous avez installé le
client à la main, créez vous-même `/etc/sudoers.d/rport-update-status`.

Debian et Ubuntu :

```text
rport ALL=NOPASSWD: SETENV: /usr/bin/apt-get update -o Debug\:\:NoLocking=true
```

SUSE :

```text
rport ALL=NOPASSWD: SETENV: /usr/bin/zypper refresh *
```
