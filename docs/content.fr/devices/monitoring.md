---
title: "Supervision des appareils : CPU, mémoire et disques"
weight: 60
slug: monitoring
source_hash: f0c420584a82ad8fbd3af40b15eeafb00ccf8e7eaa17ab7c08b0f4ab8f13ef53
---
{{< toc >}}

Le client Procy collecte des données de performance de base sur son appareil et les envoie au serveur. Servez-vous-en pour voir à quel point un
appareil est chargé et ce qui remplit ses disques. Cela s’applique à Procy hébergé et aux serveurs auto-hébergés. La supervision est activée par
défaut.

Le client collecte :

- l’utilisation du CPU (en pourcentage)
- l’utilisation de la mémoire (en pourcentage)
- l’utilisation des E/S (en pourcentage)
- le taux de remplissage des disques et des points de montage
- en option, la bande passante de deux cartes réseau au maximum

## Où la consulter {#where-to-see-it}

Ouvrez un appareil et allez dans son onglet **Supervision**. Il affiche l’utilisation du CPU, de la mémoire et des disques sur les 2 à 48 dernières heures.
Les utilisateurs ont besoin de l’[autorisation](/docs/hosted/permissions-model/) `monitoring`.

Par l’API, `/api/v1/clients/{client_id}/metrics`, `/graph-metrics` et `/mountpoints` renvoient les données. Voir
la [référence de l’API](/docs/api/).

Procy n’envoie pas d’alertes. Pour alerter sur des seuils, récupérez les données par l’API et injectez-les dans votre propre système d’alerte.

## Paramètres du client {#client-settings}

Pour définir cela sur de nombreux appareils à la fois, utilisez un [profil d’appareils](/docs/devices/device-profiles/) (client
Procy 0.47.0 ou ultérieur) : ce que définit un profil ou l’onglet **Paramètres** de l’appareil compte, et le fichier définit le
reste.

La section `[monitoring]` de `rport.conf` détermine ce que le client collecte :

```toml
[monitoring]
  ## Mettre à false pour ne plus envoyer de données de supervision.
  enabled = true
  ## Fréquence de collecte, en secondes. Les valeurs inférieures à 60 sont portées à 60.
  #interval = 60
  ## Systèmes de fichiers et points de montage à surveiller.
  #fs_type_include = ['ext3','ext4','xfs','jfs','ntfs','btrfs','hfs','apfs','exfat','smbfs','nfs']
  #fs_path_exclude = ['/mnt/*','h:']
  ## Bande passante de deux cartes réseau : nom de l'interface et débit maximal en Mbit/s.
  #net_lan = ['eth0', '1000']
  #net_wan = ['', '1000']
```

Désactivez la supervision sur les appareils où vous n’en avez pas besoin, pour économiser de la bande passante. Si la configuration d’un client n’a pas de
section `[monitoring]`, copiez-la depuis
[rport.example.conf](https://github.com/pohcee/procy-server/blob/main/rport.example.conf), qui documente chaque
option.

## Paramètres du serveur (auto-hébergé) {#server-settings-self-hosted}

La section `[monitoring]` de `rportd.conf` désactive la supervision pour l’ensemble du serveur (`enabled = false`) et définit combien de
temps les données sont conservées :

```toml
[monitoring]
  #enabled = true
  ## Utiliser le suffixe d (jours) ou h (heures).
  #data_storage_duration = "7d"
```

Les données plus anciennes sont supprimées automatiquement. Avec SQLite, les données se trouvent dans `monitoring.db` dans le répertoire de données du serveur ; avec
[Postgres](/docs/self-hosting/postgres/), elles sont dans la base de données. Prévoyez l’espace : avec des centaines d’appareils, les données peuvent
atteindre 10 Go ou plus. Pour placer `monitoring.db` sur un autre disque, remplacez-le par un lien symbolique.
