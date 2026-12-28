---
title: "Référence de l’API REST"
weight: 30
slug: api-reference
source_hash: fb07f91e4f08aaca48907d9d4b36ea4b127db108f9731ab6e0870ef61738603e
---

Tout ce que fait l’interface web passe par l’API REST de Procy, si bien que vous pouvez aussi l’automatiser. La référence complète des
points de terminaison, paramètres et réponses est générée à partir de la description OpenAPI :

{{< button href="/docs/api/" >}}Ouvrir la référence de l’API{{< /button >}}

## Les bases {#basics}

**URL de base**
: `https://procy.sh/api/v1` sur Procy hébergé. Sur un serveur auto-hébergé, `https://<your server>/api/v1`.

**Authentification**
: Authentification HTTP basique avec votre nom d’utilisateur et un [jeton d’API](/docs/api-and-cli/api-authentication/). Sur Procy
  hébergé, le nom d’utilisateur est l’adresse e-mail avec laquelle vous vous connectez. Un jeton agit dans l’organisation où il a été créé.

**Format**
: Les requêtes et les réponses sont en JSON, sauf les envois de fichiers (formulaire multipart). Les résultats se trouvent dans `data`, les listes comportent aussi
  `meta.count` ; les erreurs sont une liste dans `errors`, chacune avec `code`, `title` et `detail`.

**Listes**
: La plupart des points de terminaison de liste acceptent `sort=<field>` (`-<field>` pour l’ordre décroissant), `filter[<field>]=<value>` (séparez les
  valeurs par des virgules pour correspondre à l’une d’elles) et `page[limit]` / `page[offset]`. Avec curl, passez `-g` pour que les crochets soient envoyés tels
  quels.

**Sortie en direct**
: Les commandes, scripts, éléments de la bibliothèque et envois ont aussi des points de terminaison WebSocket sous `/api/v1/ws/` qui diffusent les
  résultats au fur et à mesure que les appareils les transmettent.

**Limites**
: Le corps des requêtes est limité par défaut à 10 Ko (les envois de fichiers à 10 Mo). Après plusieurs échecs de connexion, le serveur
  répond `429` pendant un certain temps.

```shell
curl -s -u 'you@example.com:<api-token>' https://procy.sh/api/v1/clients | jq '.data[].name'
```

## Par où commencer {#where-to-start}

| Tâche | Guide |
| --- | --- |
| Ouvrir, lister et fermer des tunnels | [Gérer les tunnels](/docs/remote-access/managing-tunnels/#manage-tunnels-through-the-api) |
| Exécuter des commandes sur des appareils | [Exécuter des commandes](/docs/automation/command-execution/#run-through-the-api) |
| Éléments de la bibliothèque et scripts | [Scripts et bibliothèque](/docs/automation/scripts/#library-entries-through-the-api) |
| Planifications | [Planifications](/docs/automation/schedules/#schedules-through-the-api) |
| Envoyer des fichiers | [Envoyer des fichiers](/docs/automation/file-reception/#send-a-file-through-the-api) |
| Entrées du coffre-fort | [Coffre-fort](/docs/automation/vault/#use-the-vault-through-the-api) |
| Copies vers le stockage cloud et lecteurs cloud | [Stockage cloud](/docs/remote-access/cloud-storage/#through-the-api) |
| Sauvegardes des appareils | [Sauvegardes](/docs/devices/backups/#through-the-api) |
| Stockage partagé, et demandes de fonctionnalités activées par les opérateurs | [Stockage partagé](/docs/remote-access/shared-storage/#through-the-api) |
| Depuis le shell | [procy-cli](/docs/api-and-cli/cli/) |
