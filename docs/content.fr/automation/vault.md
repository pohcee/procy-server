---
title: "Coffre-fort : mots de passe et secrets partagés"
weight: 50
slug: vault
source_hash: 74aebd628918ca65a5988a008773f81d6cb5a48e0e37a6f69087cfa5e1b56730
---
{{< toc >}}

Le coffre-fort stocke des mots de passe, des clés et des notes sur le serveur, chiffrés, pour que votre équipe puisse les partager sans les recopier
partout. Une entrée peut appartenir à un appareil ou être globale, et peut être réservée à un groupe d’utilisateurs. Cette page s’applique
à Procy hébergé et aux serveurs auto-hébergés ; seul le [déverrouillage](#self-hosted-initialize-unlock-and-lock) diffère.

* **Procy hébergé :** le coffre-fort est prêt à l’emploi. Les entrées de chaque organisation sont chiffrées avec la clé propre de
  l’organisation ; il n’y a pas de phrase secrète, et le coffre-fort n’est jamais verrouillé.
* **Auto-hébergé :** un administrateur définit une phrase secrète une fois, et déverrouille le coffre-fort avec elle après chaque redémarrage du
  serveur (sauf si le serveur utilise un fournisseur de clés, voir ci-dessous).

Votre groupe d’utilisateurs a besoin de l’autorisation **vault** (voir [autorisations](/docs/hosted/permissions-model/)).

## Utiliser le coffre-fort dans l’interface web {#use-the-vault-in-the-web-interface}

Ouvrez **Paramètres → Coffre-fort**. Les entrées sont réparties entre entrées globales et entrées par appareil.

Cliquez sur **Ajouter une entrée** et renseignez :

**Clé**
: Un nom pour l’entrée, comme `router admin password`.

**Type**
: `secret` (par défaut), `text`, `string` ou `markdown`. Le type indique à l’interface comment afficher la valeur.

**ID du client (facultatif)**
: L’appareil auquel appartient l’entrée. Laissez vide pour une entrée globale.

**Groupe d’utilisateurs requis (facultatif)**
: S’il est défini, seuls les membres de ce groupe d’utilisateurs peuvent lire, modifier ou supprimer la valeur.

**Valeur**
: Le secret lui-même. Seul ce champ est chiffré ; la clé, l’ID du client et les autres champs sont stockés en
  clair : n’y mettez donc pas de secrets.

Utilisez le menu à côté d’une entrée pour l’afficher, la modifier ou la supprimer.

{{< hint type=tip >}}
Pour les connexions SSH et de bureau à distance, utilisez les [identifiants](/docs/remote-access/terminal/#credentials) de l’appareil plutôt
que des entrées du coffre-fort : les personnes peuvent alors utiliser un mot de passe sans le voir. Pour une clé que vous seul utilisez, voir [vos propres clés
SSH](/docs/remote-access/terminal/#your-own-ssh-keys), qui sont elles aussi chiffrées avec la clé du coffre-fort. Une entrée `ssh-user`
fonctionne toujours sur les appareils sans identifiants SSH. `procy-metadata` affiche toutes les entrées du coffre-fort d’un appareil.
{{< /hint >}}

## Utiliser le coffre-fort par l’API {#use-the-vault-through-the-api}

Les exemples utilisent un [jeton d’API](/docs/api-and-cli/api-authentication/) et Procy hébergé :

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

Ajouter une entrée :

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

La réponse contient l’`id` de la nouvelle entrée.

Lister les entrées (sans leurs valeurs) :

```shell
curl -s -g -u "$CREDS" "$PROCY/vault?filter[client_id]=client123&sort=key" | jq
```

Lire une entrée avec sa valeur déchiffrée :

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

Modifiez une entrée avec `PUT /vault/{id}` et le corps complet (tous les champs, comme lors de l’ajout), et supprimez-en une avec
`DELETE /vault/{id}`.

Les listes peuvent être triées et filtrées par `id`, `client_id`, `created_by`, `created_at` et `key`, par exemple
`?sort=-created_at` (les plus récentes d’abord) ou `?filter[key]=one,two` (l’une ou l’autre clé). Avec curl, passez `-g` pour que les crochets ne soient
pas interprétés comme des motifs.

## Sauvegarder le coffre-fort {#back-up-the-vault}

Si la clé du coffre-fort est perdue (sur les serveurs auto-hébergés : la phrase secrète), ses valeurs ne peuvent plus être lues. Gardez une sauvegarde des
valeurs, par exemple avec ce script. Il nécessite le jeton d’API d’un membre d’un groupe qui peut lire toutes les entrées.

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
# supprimer les copies en clair
find "$DIR" -type f -exec shred -u {} \;
rm -rf "$DIR"
```

L’archive contient les valeurs en clair. Stockez-la chiffrée.

## Auto-hébergé : initialiser, déverrouiller et verrouiller {#self-hosted-initialize-unlock-and-lock}

**Auto-hébergé uniquement.** Sur un serveur autonome, le coffre-fort est protégé par une phrase secrète de 4 à 32 octets. Le serveur ne conserve
la phrase secrète qu’en mémoire : le coffre-fort est donc **verrouillé** après chaque redémarrage jusqu’à ce qu’un administrateur le déverrouille. Si la
phrase secrète est perdue, les valeurs sont perdues avec elle.

Dans l’interface web, **Paramètres → Coffre-fort** affiche **Initialiser le coffre-fort** la première fois (saisissez la phrase secrète puis répétez-la),
**Déverrouiller le coffre-fort** lorsqu’il est verrouillé, et **Verrouiller le coffre-fort** lorsqu’il est déverrouillé. Par l’API
(administrateurs uniquement) :

```shell
# état : "init" vaut "uninitialized" ou "setup-completed", "status" vaut "locked" ou "unlocked"
curl -s -u admin:$PASSWORD https://procy.example.com/api/v1/vault-admin | jq

# initialiser, une seule fois
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/vault-admin/init \
  -H 'Content-Type: application/json' --data-raw '{"password": "<VAULT_PASSPHRASE>"}'

# déverrouiller après un redémarrage
curl -s -u admin:$PASSWORD -X POST https://procy.example.com/api/v1/vault-admin/sesame \
  -H 'Content-Type: application/json' --data-raw '{"password": "<VAULT_PASSPHRASE>"}'

# verrouiller
curl -s -u admin:$PASSWORD -X DELETE https://procy.example.com/api/v1/vault-admin/sesame
```

Sauvegardez la base de données du coffre-fort, dans le répertoire de données du serveur, en même temps que la phrase secrète.

Un serveur sous Postgres peut à la place protéger le coffre-fort avec un fournisseur de clés, `[vault] key_provider = "kms"` (Cloud KMS)
ou `"local"` (un fichier de clé) : chaque locataire obtient sa propre clé, il n’y a pas de phrase secrète, et le coffre-fort n’est jamais verrouillé.
L’interface web masque alors les formulaires de phrase secrète. Voir [le coffre-fort sous Postgres](/docs/self-hosting/postgres/#the-vault).
