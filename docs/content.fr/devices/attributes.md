---
title: "Tags et libellés"
weight: 40
slug: attributes
source_hash: 4016f3af899002e0e73b928545e94fce2f2596702b30b6207066ed8d70bd279e
---
{{< toc >}}

Les tags et les libellés décrivent vos appareils pour que vous puissiez les retrouver, les filtrer et les regrouper. Cette page montre comment les définir dans
l’interface web, sur l’appareil et par l’API. Elle s’applique à Procy hébergé et aux serveurs auto-hébergés.

- Les **tags** sont de simples mots : `["win", "server", "vm"]`.
- Les **libellés** sont des paires clé-valeur : `{"country": "France", "city": "Lille", "datacenter": "OVH"}`.

Procy conserve les tags et libellés d’un appareil sur le serveur. Le fichier d’attributs d’un nouvel appareil les définit lors de sa première connexion ;
ensuite, vous les modifiez sur le site web ou par l’API, que l’appareil soit en ligne ou non. Utilisez-les dans les règles des
[groupes d’appareils](/docs/devices/client-groups/), par exemple pour donner à une équipe l’accès à tous les appareils portant le tag
`workstation`. Voir [Qui peut accéder à un appareil](/docs/devices/who-can-reach-a-device/).

## Dans l’interface web {#in-the-web-interface}

Ouvrez l’appareil, allez dans l’onglet **Vue d’ensemble** et choisissez **Modifier** sur la carte **Tags et libellés**. Vous pouvez y ajouter, modifier
et supprimer des tags et des libellés, y compris lorsque l’appareil est hors ligne.

La modification prend effet immédiatement, par exemple sur les groupes d’appareils dont l’appareil fait partie. Lorsque l’appareil est en ligne, Procy
écrit aussi la modification dans son fichier d’attributs. C’est fait au mieux : si cela échoue, la modification sur le serveur reste valable.

## Sur l’appareil {#on-the-device}

Le fichier d’attributs d’un nouvel appareil définit ses premiers tags et libellés. Il s’agit d’un fichier JSON défini par `attributes_file_path`
dans la section `[client]` de `rport.conf`. Le programme d’installation utilise `/var/lib/rport/client_attributes.json` sous Linux et
`C:\Program Files\rport\client_attributes.json` sous Windows, et y écrit la ville et le pays de l’appareil comme libellés lorsqu’il
parvient à les déterminer.

```toml
[client]
  attributes_file_path = "/var/lib/rport/client_attributes.json"
```

```json
{
  "tags": ["win", "server", "vm"],
  "labels": {
    "country": "France",
    "city": "Lille",
    "datacenter": "OVH"
  }
}
```

Sans fichier d’attributs, vous pouvez définir des premiers tags, mais pas de libellés, avec `tags = ['win', 'server']` dans la section `[client]`
de `rport.conf`. `attributes_file_path` l’emporte lorsque les deux sont définis.

{{< hint type=important title="Uniquement à la première connexion" >}}
Procy ne lit les tags et libellés qu’un appareil transmet que la première fois qu’il voit cet appareil. Ensuite, modifier le
fichier d’attributs ou `tags =` sur l’appareil ne les change pas, même après un redémarrage. Modifiez-les sur le site web ou
par l’API. Comme l’appareil ne peut pas les changer, les tags et libellés peuvent être utilisés sans risque dans les groupes d’appareils qui donnent un accès
ou [exigent une approbation](/docs/remote-access/access-requests/).
{{< /hint >}}

Un appareil supprimé sur le serveur qui se reconnecte compte comme nouveau : son fichier définit de nouveau ses tags et libellés. Procy
maintient le fichier proche des valeurs du serveur en y écrivant les modifications pendant que l’appareil est en ligne.

## Par l’API {#through-the-api}

Envoyez l’intégralité des nouveaux tags et libellés à `PUT /api/v1/clients/{client_id}/attributes`. Les mises à jour partielles ne sont pas
prises en charge :

```shell
curl -s -u admin@example.com:$TOKEN -X PUT https://procy.sh/api/v1/clients/web-01/attributes \
  -H 'Content-Type: application/json' \
  --data-raw '{"tags": ["linux", "web"], "labels": {"city": "Lille"}}'
```

`GET /api/v1/clients/{client_id}/attributes` les renvoie. Les deux fonctionnent que l’appareil soit en ligne ou non. Le serveur
enregistre la modification, puis l’envoie à l’appareil s’il est connecté.

## Filtrage {#filtering}

Filtrez la liste des appareils par tags et libellés avec `filter[tags]` et `filter[labels]`. Les libellés sont comparés sous la forme
`key: value`. `*` sert de caractère générique :

```text
GET /api/v1/clients?filter[tags]=server
GET /api/v1/clients?filter[tags]=ser*
GET /api/v1/clients?filter[tags]=and(Linux,Datacenter 4)
GET /api/v1/clients?filter[labels]=city: Cologne
GET /api/v1/clients?filter[labels]=*: Cologne
```

Encodez les espaces en `%20` dans l’URL. `GET /api/v1/client-tags` liste chaque tag avec les appareils qui le portent. Voir la
[référence de l’API](/docs/api/) pour tous les filtres.
