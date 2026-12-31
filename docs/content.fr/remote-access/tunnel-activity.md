---
title: "Activité des tunnels : qui s’est connecté, d’où"
weight: 60
slug: tunnel-activity
source_hash: a28cd848a9c943a9fa6ad485c114a73aeaa7ba0e3e85d589d59921babbbe9f87
---
{{< toc >}}

Un tunnel vers un appareil est un port public sur le serveur, protégé uniquement par son ACL (les adresses autorisées à l’utiliser). L’activité des tunnels montre qui a utilisé vos tunnels : chaque tentative de connexion, depuis quelle adresse, vers quel appareil et quel tunnel, si l’ACL l’a laissée passer, combien de temps elle a duré et combien de données elle a transportées, et quel serveur l’a prise en charge. Elle montre aussi les connexions que les personnes établissent à partir de leur session Procy avec [`procy`](/docs/remote-access/connecting-with-procy/) : qui les a établies, et si elles étaient chiffrées jusqu’à l’appareil. Cela s’applique à Procy hébergé et aux serveurs auto-hébergés.

## Ce qui est enregistré {#what-is-recorded}

Le serveur qui détient un tunnel enregistre chaque tentative de l’utiliser :

* **Tunnels TCP** : une entrée par connexion.
* **Tunnels UDP** : une entrée par flux, c’est-à-dire les datagrammes provenant d’une même adresse source. Un flux se termine après 2 minutes sans datagramme.
* **Tunnels via le navigateur** (RDP, VNC et HTTP via le proxy des tunnels) : une entrée par connexion au proxy, avec l’adresse réelle du navigateur.
* **Connexions via procy** (`procy forward`, `procy connect` et les commandes construites sur eux) : une entrée par connexion, avec le protocole `connect`, le nom d’utilisateur de la personne, sans port public ni tunnel.
* **Connexions via des [tunnels entre appareils](/docs/remote-access/tunnels-between-devices/)** (bêta) : une entrée par connexion, avec le protocole `door`. L’appareil est l’appareil d’entrée, `tunnel_id` est l’id du tunnel, `remote` nomme la cible et l’appareil de sortie, et `source_ip` est la machine du réseau de l’appareil d’entrée. `encryption` `device` signifie chiffré de l’appareil d’entrée jusqu’à l’appareil de sortie.
* **Les [connexions directes](/docs/devices/direct-connections/)** (bêta) entre appareils et de `procy` sont des entrées comme les autres, et l’interface web affiche **Direct** à la place du serveur. Le serveur a mis les deux extrémités en relation sans transporter les données, et les octets ne comptent pas comme trafic de votre organisation. Les connexions depuis des pages web vers un programme d’un appareil ne sont pas enregistrées ici.
* **Les tentatives refusées** sont regroupées : toutes les tentatives d’une adresse sur un tunnel en une minute forment une seule entrée, avec le nombre de tentatives. Un balayage de ports ne peut pas inonder le journal.

Chaque entrée comporte :

| Champ | Signification |
| --- | --- |
| `id` | l’id de l’entrée |
| `client_id`, `client_name` | l’appareil (`client_name` est vide lorsqu’il n’est pas connu) |
| `tunnel_id`, `scheme`, `protocol` | le tunnel, son service (ssh, rdp, ...) et `tcp`, `udp`, `proxy`, `connect` ou `door` |
| `local_port`, `remote` | le port public du tunnel sur le serveur (0 pour `connect` et `door`) et sa cible côté appareil |
| `username` | qui l’a ouvert à partir d’une session Procy (`procy`, un terminal dans le navigateur, un lecteur) ; vide pour un port public |
| `encryption` | `device` : chiffré jusqu’à l’appareil ; `server` : lisible sur le serveur ; vide pour un port public |
| `path` | `direct` : les données sont passées [directement entre les deux extrémités](/docs/devices/direct-connections/) ; vide : par le serveur |
| `node_id` | le serveur qui l’a transportée (dans un cluster) |
| `source_ip`, `source_port` | la provenance de la connexion (le port vaut 0 pour les refus regroupés) |
| `status`, `reason`, `attempts` | le résultat et, pour un refus ou un échec, la raison |
| `started_at`, `ended_at` | quand elle a commencé et s’est terminée (`null` tant qu’elle est ouverte) |
| `bytes_to_device`, `bytes_to_user` | ce qu’elle a transporté dans chaque sens ; pour les connexions directes, selon ce qu’indiquent les deux extrémités |
| `state` | `active`, `closed` ou `lost` |
| `source_familiar` | si l’adresse s’est connectée récemment à votre organisation |

### Résultats {#outcomes}

* `allowed` : l’ACL a laissé passer la connexion. Elle peut être encore ouverte.
* `denied` : l’ACL du tunnel a refusé l’adresse. Pour un tunnel entre appareils, l’adresse n’est pas une source autorisée, ou une limite a été atteinte.
* `failed` : la connexion a été autorisée, mais le serveur n’a pas pu atteindre la cible du tunnel par l’appareil. Pour un tunnel entre appareils, voir [quand une connexion échoue](/docs/remote-access/tunnels-between-devices/#when-a-connection-fails).

### États {#states}

* `active` : la connexion est ouverte, et le serveur qui la détient tourne sans interruption depuis son début.
* `closed` : la connexion s’est terminée. Les tentatives refusées et échouées sont toujours fermées : elles ne maintiennent rien d’ouvert.
* `lost` : la fin de la connexion n’a jamais été signalée, et le serveur qui la détenait a redémarré ou disparu depuis. La connexion a alors été coupée.

### Pourquoi une connexion s’est terminée {#why-a-connection-ended}

Une connexion à laquelle Procy a lui-même mis fin, alors qu’elle était autorisée et ouverte, comporte un `reason` :

* `public_ports`, affiché comme **Fermée : les ports publics ont été restreints** : un administrateur a restreint les [ports publics](/docs/hosted/organizations/#public-ports) de l’organisation, et le tunnel n’était plus autorisé. Le tunnel s’est fermé avec toutes ses connexions.
* `acl_changed`, affiché comme **Terminée : ne figure plus dans la liste d’IP du tunnel** : la liste d’IP du tunnel a été modifiée et n’autorise plus l’adresse de la connexion. Les connexions provenant d’adresses encore présentes dans la liste continuent.

### Sources connues {#familiar-sources}

Une adresse est **connue** lorsque quelqu’un s’est connecté depuis celle-ci à l’API ou à l’interface web de votre organisation au cours des 30 derniers jours. Une connexion depuis une adresse inconnue n’est pas anormale en soi (un administrateur d’appareils qui travaille depuis un nouveau réseau, par exemple), mais elle mérite un examen, surtout lorsque le tunnel n’a pas d’ACL. Les serveurs auto-hébergés sans Postgres ne peuvent pas le savoir et indiquent `null`.

### Personne et chiffrement {#person-and-encryption}

Une connexion via `procy` vers un appareil doté d’un client Procy récent est chiffrée de l’ordinateur de la personne jusqu’à l’appareil, et comporte `encryption` `device`. L’interface web l’affiche comme **Chiffré jusqu’à l’appareil**. Une connexion vers un appareil doté d’un client plus ancien, un terminal dans le navigateur ou un lecteur comporte `encryption` `server`, affiché comme **Lisible sur le serveur**. Les connexions à un port public n’ont aucun de ces deux champs renseignés. Les serveurs antérieurs à cette version n’envoient pas ces deux champs ; leurs entrées restent comme avant.

## Conservation {#retention}

Les entrées sont conservées 30 jours, comme les événements de connexion des appareils, puis supprimées.

## Confidentialité {#privacy}

Seuls les adresses, les ports, les noms d’utilisateur, les volumes et les horaires sont enregistrés. Rien de ce qui passe par un tunnel n’est lu ni conservé.

## Dans l’interface web {#in-the-web-interface}

Les utilisateurs disposant de l’autorisation **journal d’audit** trouvent **Activité des tunnels** dans le menu, sous **Tunnels**. Elle affiche les dernières 24 heures (connexions, tentatives refusées, échecs, connexions actives en ce moment et sources inconnues), les connexions par serveur, et la liste des connexions avec des filtres par appareil, tunnel, résultat, état, serveur, source et personne. Une connexion via `procy` affiche la personne à la place du port public, et indique si elle était chiffrée jusqu’à l’appareil. Les sources inconnues et les refus sont mis en évidence.

La page **Tunnels** et la liste des tunnels de chaque appareil signalent les tunnels sans ACL comme **Ouvert à toutes les adresses**. Donnez une ACL à ces tunnels (voir [gérer les tunnels](/docs/remote-access/managing-tunnels/)), sauf s’ils doivent vraiment être accessibles de partout.

## API {#api}

Les deux routes nécessitent l’autorisation du journal d’audit et ne renvoient que les connexions de votre organisation. `GET /api/v1/status` indique `"tunnel_activity": true` dans ses `capabilities` lorsque le serveur les propose.

### Lister les connexions {#list-connections}

`GET /api/v1/tunnel-activity`, de la plus récente à la plus ancienne, accepte :

* `filter[client_id]`, `filter[tunnel_id]`, `filter[node_id]`, `filter[source_ip]`, `filter[username]` : correspondances exactes ;
* `filter[status]` : une liste séparée par des virgules parmi `allowed`, `denied` et `failed` ;
* `filter[state]` : `active`, `closed` ou `lost` ;
* `filter[since]`, `filter[until]` : des horodatages RFC 3339 (le début de la connexion) ;
* `page[limit]` (50 par défaut, 500 au maximum) et `page[offset]`.

```bash
curl -s -u "$CREDS" "$PROCY/tunnel-activity?filter[status]=denied&page[limit]=20"
```

```json
{
  "data": [
    {
      "id": "8c1f...", "client_id": "a1b2c3", "client_name": "Office router", "tunnel_id": "1", "node_id": "node-1",
      "protocol": "tcp", "scheme": "ssh", "local_port": 20005, "remote": "127.0.0.1:22",
      "source_ip": "203.0.113.7", "source_port": 0, "status": "denied", "reason": "", "attempts": 12,
      "started_at": "2026-11-28T10:00:00Z", "ended_at": "2026-11-28T10:01:00Z", "state": "closed",
      "bytes_to_device": 0, "bytes_to_user": 0, "source_familiar": false, "username": "", "encryption": ""
    }
  ],
  "meta": {"count": 1}
}
```

### Résumé {#summary}

`GET /api/v1/tunnel-activity/summary?hours=24` (de 1 à 720, 24 par défaut) compte les connexions qui ont commencé pendant la période, et celles qui sont actives en ce moment :

```json
{
  "data": {
    "since": "2026-11-27T10:00:00Z", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1, "active": 2,
    "distinct_sources": 6, "unfamiliar_sources": 1,
    "by_node": [{"node_id": "node-1", "allowed": 40, "denied": 3, "denied_attempts": 57, "failed": 1}]
  }
}
```

`denied` compte les entrées et `denied_attempts` les tentatives qu’elles contiennent. `unfamiliar_sources` compte les adresses des connexions autorisées qui n’étaient pas connues (`null` lorsque le serveur ne peut pas le savoir).

Les paramètres non valides (un statut ou un état inconnu, un horodatage non conforme à RFC 3339, une limite ou une période hors plage) reçoivent la réponse `400 Bad Request`.

## Vérifications des opérateurs {#operator-checks}

Les opérateurs de la plateforme d’un cluster trouvent **Tunnel security** dans la console d’exploitation. Elle lit l’activité de toutes les organisations : totaux, par organisation et par serveur, et deux vérifications d’isolation.

* **Sources inter-organisations** : des connexions autorisées vers les tunnels d’une organisation depuis une adresse qui, pendant la période, s’est connectée à d’autres organisations (ou à la console d’exploitation) et jamais à cette organisation. Cela peut être anodin (un consultant qui travaille pour plusieurs organisations, un réseau de bureau partagé), mais c’est ainsi qu’apparaîtrait une organisation utilisant le tunnel d’une autre.
* **Tunnels ouverts** : des tunnels sans ACL sur des appareils en ligne. N’importe qui sur Internet qui trouve le port peut tenter de les utiliser.

**Public-port use** liste, par organisation, les ports publics ouverts pour des tunnels : combien de fois chacun a été ouvert et utilisé, et quand pour la dernière fois (`GET /api/v1/operator/port-use?org=&since=&limit=&offset=`). Les organisations ne le voient pas.

La vue d’ensemble des opérateurs liste les deux vérifications d’isolation lorsqu’elles ne sont pas nulles. Le détail d’un serveur affiche ses connexions de tunnel récentes, et le détail d’une organisation son activité des tunnels.

L’API des opérateurs fournit la même chose :

* `GET /api/v1/operator/tunnel-activity` accepte `org`, `node`, `client_id`, `status` (une liste séparée par des virgules), `state`, `source_ip`, `username`, `limit` (50 par défaut, 500 au maximum) et `offset`. Chaque entrée est comme ci-dessus, avec `org` et `org_name`.
* `GET /api/v1/operator/tunnel-activity/summary?days=7` (de 1 à 30) : totaux, organisations (avec activité ou tunnels ouverts), serveurs, `cross_org_signals` et `open_tunnels`.
* `GET /api/v1/operator/tunnel-activity/cross-org?days=30` (de 1 à 30) : une entrée par organisation et par adresse, avec les connexions, leur première et dernière date, les tunnels et appareils utilisés, et les autres organisations (`other_orgs` ; les opérateurs apparaissent comme « Operators »).
* `GET /api/v1/operator/tunnel-activity/open-tunnels` : les tunnels ouverts avec leur organisation, leur appareil, leur serveur, leur port public et leur cible.

Une adresse est considérée comme celle d’une organisation lorsqu’un de ses membres a utilisé l’API depuis celle-ci : une session d’API (conservée jusqu’à son expiration) ou une connexion réussie par mot de passe ou OIDC dans le journal d’audit de l’organisation. Les connexions des 30 derniers jours comptent même après la disparition de leur session ; les jetons d’API utilisés sans session ne sont pas comptés.

## Mettre à niveau un cluster {#upgrading-a-cluster}

Les processus des appareils enregistrent leur activité des tunnels par la fonction de base de données `ingest_tunnel_connections`. Exécutez `rportd migrate --grant-to <application role> --grant-device-to <device role>` après avoir installé cette version, comme pour chaque version, afin que le rôle des appareils puisse l’appeler. Un processus d’appareil dont le rôle ne dispose pas de ce droit démarre quand même : il consigne une fois un avertissement et conserve son activité des tunnels dans sa file d’envoi jusqu’à ce que le droit soit accordé.

Un processus d’appareil d’une version antérieure refuse de démarrer tant que son rôle peut exécuter `ingest_tunnel_connections` (il n’autorise aucune fonction SECURITY DEFINER qu’il ne connaît pas). Mettez à niveau les processus des appareils avant d’accorder le droit et, pour revenir en arrière sur l’un d’eux, révoquez-le d’abord : `REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>`.

Pour ramener un processus d’appareil à une version antérieure à celle-ci, retirez d’abord le droit, car un processus d’appareil refuse de démarrer lorsque son rôle peut exécuter une fonction de base de données qu’il ne connaît pas :

```sql
REVOKE EXECUTE ON FUNCTION ingest_tunnel_connections(jsonb) FROM <device role>;
```
