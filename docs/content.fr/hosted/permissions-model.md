---
title: "Modèle d’autorisations : rôles et accès aux appareils"
weight: 40
slug: "permissions-model"
source_hash: 66d0b21225c17db40d2f198245c31d6cb0cbe020b5def7f8cc0248a9b7606a3f
---
{{< toc >}}

Cette page explique qui peut faire quoi dans Procy. Elle s’applique à Procy hébergé et aux serveurs auto-hébergés. Un utilisateur a besoin de deux
choses pour travailler sur un appareil : une **autorisation** pour la fonction (par exemple les tunnels), accordée par l’un de ses groupes d’utilisateurs, et
l’**accès à l’appareil**, donné par appareil ou via un groupe d’appareils. Les administrateurs n’ont besoin ni de l’un ni de l’autre. Voir
[Qui peut accéder à un appareil](/docs/devices/who-can-reach-a-device/) pour une vue d’ensemble.

![Le modèle d’autorisations : les administrateurs peuvent tout faire ; les autres utilisateurs ont besoin d’une
autorisation de fonction accordée par l’un de leurs groupes d’utilisateurs et de l’accès au client, par client ou par
groupe d’appareils](/docs/images/procy-permissions.svg)

## Administrateurs {#administrators}

Les membres du groupe d’utilisateurs **Administrateurs** peuvent tout faire, sur tous les appareils. Seuls les administrateurs gèrent les utilisateurs,
les groupes d’utilisateurs, les identifiants d’appareil, les groupes d’appareils, la facturation, l’utilisation et les paramètres de l’organisation.

## Autorisations de fonction {#function-permissions}

Un utilisateur qui n’est pas administrateur ne peut rien faire tant que l’un de ses groupes d’utilisateurs ne lui
accorde pas d’autorisations. Vous les définissez dans
**Paramètres → Groupes d’utilisateurs**, ou avec l’API `/user-groups` (voir [Utilisateurs et groupes d’utilisateurs](/docs/hosted/users/)).

| Autorisation | Permet à l’utilisateur de |
| --- | --- |
| `commands` | exécuter des commandes et des scripts sur les appareils, et utiliser la bibliothèque de scripts |
| `tunnels` | ouvrir et fermer des tunnels, et ouvrir un [terminal](/docs/remote-access/terminal/), en se connectant avec ses propres clés SSH ou avec les identifiants enregistrés de l’appareil sans les voir, [panneau de fichiers](/docs/remote-access/terminal/#files) compris, ou un [bureau à distance](/docs/remote-access/remote-desktop/), ou [monter un lecteur](/docs/remote-access/drives/), avec les identifiants enregistrés |
| `scheduler` | créer et modifier des planifications, sauf les planifications de sauvegardes, réservées aux administrateurs |
| `uploads` | envoyer des fichiers aux appareils |
| `vault` | lire et utiliser le coffre-fort, et voir et gérer les identifiants enregistrés des appareils |
| `monitoring` | voir les données de supervision |
| `auditlog` | lire le journal d’audit |
| `recordings` | lister et rejouer les [terminaux et bureaux à distance enregistrés](/docs/remote-access/session-recording/) des appareils auxquels le membre a accès (les supprimer et activer l’enregistrement est réservé aux administrateurs) |

[Vos propres clés SSH](/docs/remote-access/terminal/#your-own-ssh-keys) ne nécessitent aucune autorisation, et aucune autorisation ne donne accès
à celles de quelqu’un d’autre, pas même aux administrateurs.

Un utilisateur obtient toutes les autorisations de tous les groupes dont il fait partie. Les autorisations ne font que
s’additionner : un second groupe ne peut pas retirer
ce qu’un premier accorde.

## Stockage cloud {#cloud-storage}

Le [stockage cloud](/docs/remote-access/cloud-storage/) et les [sauvegardes](/docs/devices/backups/) n’ont pas d’autorisation
propre :

| Quoi | Qui |
| --- | --- |
| Voir les copies et lecteurs cloud d’un appareil, et leur état | tous ceux qui peuvent accéder à l’appareil |
| Ajouter, modifier, exécuter, suspendre, poursuivre et supprimer des copies et des lecteurs cloud | les administrateurs |
| Voir les emplacements de stockage | les administrateurs |
| Ajouter, modifier, vérifier et supprimer des emplacements de stockage | les administrateurs ayant l’autorisation `vault` (la clé est dans le coffre-fort) |
| Voir les sauvegardes d’un appareil, leurs exécutions et les sauvegardes copiées | tous ceux qui peuvent accéder à l’appareil |
| Ajouter, modifier, exécuter, suspendre, accepter et supprimer des sauvegardes | les administrateurs |
| Créer et modifier des planifications de type **Sauvegarde** | les administrateurs |

Chaque modification figure dans le journal d’audit.

### Stockage partagé {#shared-storage}

Le [stockage partagé](/docs/remote-access/shared-storage/) utilise aussi les groupes d’utilisateurs, avec ses propres règles par dossier :

| Quoi | Qui |
| --- | --- |
| Voir son nom et votre propre accès ; voir vos propres lecteurs ouverts | tout le monde |
| L’ouvrir comme lecteur (`procy mount shared`) | les administrateurs (lecture et écriture sur tout), et les membres d’un groupe qu’une règle autorise |
| L’activer ou non, choisir son lieu, changer ses règles, restaurer des fichiers, voir et déconnecter les lecteurs ouverts de tous | les administrateurs |
| Demander le stockage Procy aux opérateurs de Procy | les administrateurs |
| Copies et lecteurs cloud des appareils vers celui-ci | les administrateurs, comme pour tout emplacement de stockage |

## Accès aux appareils {#device-access}

Les autorisations de fonction disent ce qu’un utilisateur peut faire, pas sur quels appareils. Un utilisateur a aussi besoin d’accéder à l’appareil. Il existe
deux façons de donner cet accès, et elles s’additionnent.

### Par appareil {#per-device}

Ouvrez l’appareil et choisissez **Donner l’accès** sur sa carte **Accès** (onglet Vue d’ensemble). Les membres des groupes d’utilisateurs figurant sur la
liste de l’appareil peuvent y accéder. Par l’API, envoyez la liste complète à `POST /api/v1/clients/{client_id}/acl` :

```json
{ "allowed_user_groups": ["Operators", "Support"] }
```

### Par groupe d’appareils {#per-client-group}

Un [groupe d’appareils](/docs/devices/client-groups/) (un client group dans l’API) est un ensemble nommé d’appareils, choisis un par
un ou selon des règles comme les tags ou le système d’exploitation. Donnez aux groupes d’utilisateurs l’accès au groupe d’appareils, et leurs membres peuvent
accéder à tous les appareils qu’il contient,
y compris ceux qui rejoignent le groupe plus tard. C’est généralement le moyen le plus simple de gérer l’accès à de nombreux appareils.

Définissez les groupes d’utilisateurs autorisés lorsque vous créez ou modifiez un groupe d’appareils dans **Paramètres → Groupes d’appareils**, depuis le groupe
d’utilisateurs dans **Paramètres → Groupes d’utilisateurs**, ou dans le champ `allowed_user_groups` de l’API `/client-groups`.

Une liste vide signifie **administrateurs uniquement**, pour un appareil comme pour un groupe d’appareils. Un appareil dont la propre liste est vide,
et qui ne fait partie d’aucun groupe d’appareils autorisant un groupe d’utilisateurs, n’est accessible qu’aux administrateurs. La carte **Accès** de l’appareil
indique qui peut y accéder et pourquoi.

## Exemple {#example}

Vous voulez que votre équipe de support ouvre des sessions de bureau à distance sur les postes de travail des clients, sans exécuter de commandes.

1. Créez un groupe d’utilisateurs `Support` avec la seule autorisation `tunnels`.
2. Créez un groupe d’appareils `workstations` pour les appareils portant le tag `workstation`, et autorisez-y `Support`.
3. Ajoutez les membres du support à `Support`.

Ils peuvent désormais ouvrir des tunnels vers les postes de travail, et rien d’autre.

## Auto-hébergé : où les autorisations sont stockées {#self-hosted-where-permissions-are-stored}

Sur un serveur auto-hébergé, les autorisations des groupes sont stockées dans la table `group_details` de la
[base de données des utilisateurs](/docs/self-hosting/user-authentication/#database) (`auth_group_details_table`).

{{< hint type=important title="Refus par défaut" >}}
Sans table `group_details`, par exemple avec un `auth_file` JSON ou un seul utilisateur statique, les autorisations ne peuvent pas être
évaluées. Seuls les membres d’`Administrators` peuvent alors utiliser ces fonctions, et les autres utilisateurs reçoivent « 403 Forbidden ».
`rportd` consigne un avis à ce sujet au démarrage.
{{< /hint >}}
