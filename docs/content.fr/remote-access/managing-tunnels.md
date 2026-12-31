---
title: "Gérer les tunnels : accès à distance sans VPN"
weight: 10
slug: managing-tunnels
source_hash: d7f6347659a872ed4c49bec2026ab74263aaedb1bd13dd21c199ebbbb18ff1eb
---
{{< toc >}}

Un tunnel mène à un port situé derrière un appareil, sans VPN et sans ouvrir de port sur le réseau de l’appareil. Il en existe trois sortes. Elles diffèrent par leur point de départ :

| Tunnel | Part de | Mène à | Utilisez-le lorsque |
| --- | --- | --- | --- |
| **Vers un appareil** | un port sur le serveur Procy | un port sur un appareil ou derrière lui | vous avez besoin de SSH, du bureau à distance ou d’une page web d’un appareil depuis un autre ordinateur |
| **Entre appareils** (bêta) | une adresse sur un appareil | un port sur un second appareil ou derrière lui | une machine sans Procy doit atteindre un service situé ailleurs |
| **Depuis des pages web** (bêta) | le navigateur d’une personne qui utilise votre application web | un programme sur un appareil | votre application utilise des données conservées sur un appareil |

Cette page traite des tunnels **vers un appareil** : les créer, les utiliser et les fermer dans l’interface web et via l’API. Pour les autres, voir [tunnels entre appareils](/docs/remote-access/tunnels-between-devices/) et [tunnels depuis des pages web](/docs/devices/direct-connections/#tunnels-from-web-pages). Tous fonctionnent avec Procy hébergé et avec les serveurs auto-hébergés.

![Tunnels à la demande : l’appareil se connecte vers l’extérieur et attend ; vous demandez un tunnel ; le serveur ouvre un port et en informe l’appareil par sa connexion existante ; vous vous connectez à ce port et arrivez sur le port de l’appareil](/docs/images/procy-on-demand-tunnel.svg)

L’appareil maintient une connexion sortante vers le serveur. Lorsque vous demandez un tunnel, le serveur ouvre un port (le **port du serveur**) et transmet tout ce qui y arrive, par la connexion de l’appareil, vers un port de l’appareil (le **port de l’appareil**). Rien n’est ouvert tant que vous ne le demandez pas, et les tunnels se ferment d’eux-mêmes lorsqu’ils sont inactifs.

{{< hint type=note >}}
**Sans port sur le serveur :** [`procy forward`](/docs/remote-access/connecting-with-procy/) et les commandes `procy ssh`, `scp`, `rsync`, `sshfs` et `rdp` atteignent le port d’un appareil en s’appuyant sur votre session Procy, par le port 443, et n’ouvrent aucun port sur le serveur. Utilisez un tunnel de port lorsqu’un programme situé sur un autre ordinateur doit se connecter, ou pour UDP, et seulement là où votre organisation autorise les ports publics.
{{< /hint >}}

La page **Tunnels** liste tous les types. Sa **Carte** montre vos appareils avec leurs tunnels. Les données qui passent [en direct](/docs/devices/direct-connections/), sans le serveur Procy, y sont un trait droit entre les deux extrémités. La carte, ainsi que le choix **Lecteurs** de la liste, montrent aussi les [lecteurs connectés](/docs/remote-access/drives/), les [lecteurs cloud et les copies](/docs/remote-access/cloud-storage/#the-tunnels-page) de chaque appareil.

Pour créer des tunnels, votre groupe d’utilisateurs a besoin de l’autorisation **tunnels** (voir [autorisations](/docs/hosted/permissions-model/)), et vous ne voyez que les appareils auxquels vous avez accès.

## Ports publics dans votre organisation {#public-ports-in-your-organization}

Chaque tunnel vers un appareil est un port public : n’importe qui sur Internet peut tenter de s’y connecter, et seule sa liste d’IP l’en empêche. Les tunnels entre appareils n’utilisent aucun port sur le serveur ; rien de ce qui suit ne les concerne donc. Les administrateurs de votre organisation choisissent ce qui est autorisé, sous **Paramètres → Organisation → Ports publics** (voir [organisations](/docs/hosted/organizations/#public-ports)) :

| Ports publics | Ce que vous pouvez ouvrir |
| --- | --- |
| **Désactivés** | Aucun tunnel vers les appareils. Connectez-vous avec [`procy`](/docs/remote-access/connecting-with-procy/) ou le site web. |
| **Avec une liste d’IP** | Uniquement des tunnels avec une liste d’IP. Aucune entrée ne peut être plus large que /8 en IPv4 ou /32 en IPv6. |
| **Ouverts à tous** | Des tunnels avec ou sans liste d’IP, comme auparavant. |

Les organisations qui existaient avant l’arrivée de ce paramètre conservent **Ouverts à tous** jusqu’à ce qu’un administrateur le modifie. Tous les membres voient le paramètre sur la page Organisation.

Le paramètre couvre toutes les façons dont un port s’ouvre : le formulaire de tunnel, l’API, `procy tunnel`, les tunnels enregistrés, une liste d’IP modifiée, les [propres tunnels](#tunnels-the-device-opens-itself) de l’appareil et les tunnels qu’un appareil retrouve lorsqu’il se reconnecte. Il est vérifié sur le serveur qui détient l’appareil, juste avant l’ouverture du port.

**Lorsque les ports sont désactivés**, l’onglet **Tunnels** d’un appareil affiche la commande `procy` qui fonctionne à la place, avec **Copier** : `procy ssh NAME` pour un terminal sur un appareil qui n’est pas sous Windows, `procy rdp NAME` pour un bureau à distance et pour tout appareil Windows, et `procy forward NAME PORT` pour tout le reste. Les pages web des appareils nécessitent elles aussi `procy forward`, pour l’instant. UDP n’est pas possible sans port public : `procy forward` ne transporte que du TCP.

**Avec une liste d’IP**, la liste autorise par adresse. Toute personne dont la connexion provient d’une adresse autorisée entre : par exemple tous les ordinateurs situés derrière l’adresse NAT d’un bureau, lorsque cette adresse figure dans la liste.

## Ouvrir un appareil dans votre propre application {#open-a-device-in-your-own-app}

Pour SSH et le bureau à distance, vous n’avez pas besoin de configurer vous-même un tunnel. L’appareil doit être en ligne.

* **SSH :** ouvrez le menu à côté de **Terminal** sur la page de l’appareil et choisissez **Ouvrir dans mon application SSH**.
* **Bureau à distance :** cliquez sur **Bureau à distance** sur un appareil Windows, ou choisissez **Ouvrir dans mon application de bureau à distance** dans son menu. Les autres appareils disposent de cette entrée dans le menu **...** lorsqu’ils ont des identifiants de bureau à distance enregistrés.

Les deux se trouvent aussi dans le menu **...** de la page de l’appareil et de la liste des appareils, y compris sur téléphone.

La fenêtre affiche d’abord la commande `procy` pour l’appareil, comme `procy ssh web-01` ou `procy rdp office-pc`, à copier dans un terminal. Elle n’a besoin d’aucun port sur le serveur ; **Installer procy** mène à [se connecter avec procy](/docs/remote-access/connecting-with-procy/). Lorsque les ports publics sont désactivés, la fenêtre n’affiche que cela. Sinon, sous **Sans procy**, Procy ouvre vers l’appareil un tunnel que seule votre adresse IP actuelle peut utiliser, et transmet l’adresse et le nom d’utilisateur enregistré à votre application : sous forme de lien `ssh://`, et pour le bureau à distance sous forme de fichier `.rdp` ou de lien `rdp://`, selon votre préférence. Le tunnel se ferme après 5 minutes sans connexion. Si vous disposez déjà d’un tunnel adapté, il est réutilisé ; un tunnel ouvert à tous, ou seulement à d’autres adresses, ne l’est jamais.

* **Si aucune application ne s’ouvre**, utilisez la commande ou l’adresse affichée dans la fenêtre, avec **Copier**. Un site web ne peut pas savoir quelles applications vous avez.
* **Votre application demande le mot de passe**, ou utilise votre propre clé SSH. Procy ne transmet pas les mots de passe enregistrés.
* **Le port** est celui enregistré avec les [identifiants](/docs/remote-access/terminal/#credentials) de l’appareil, sinon 22 pour SSH et 3389 pour le bureau à distance. Le nom d’utilisateur est celui des identifiants. Si vous le modifiez dans la fenêtre, ce navigateur le retient pour l’appareil.
* **Si votre adresse IP change**, par exemple en passant du Wi-Fi aux données mobiles, rouvrez-la. Les tunnels nécessitent une adresse IPv4.

Pour que le bouton principal ouvre votre propre application, réglez **Paramètres → Profil → Préférences → Ouvrir les sessions dans**, séparément pour SSH et pour le bureau à distance. Le réglage est conservé dans votre navigateur.

{{< hint type=note >}}
Les ports du serveur sont réutilisés pour d’autres appareils. Votre client SSH peut alors avertir que la clé d’hôte d’une adresse a changé, parce qu’il y a vu un autre appareil. Supprimez l’ancienne entrée avec `ssh-keygen -R '[<host>]:<port>'`. Si vous recevez cet avertissement pour un tunnel vers le même appareil qu’auparavant, cherchez-en la cause avant de continuer.
{{< /hint >}}

## Créer un tunnel dans l’interface web {#create-a-tunnel-in-the-web-interface}

Vous pouvez partir de la page **Tunnels** (choisissez l’appareil sous **Nouveau tunnel**) ou de la page d’un appareil, onglet **Tunnels**, **Ajouter un tunnel**. Les deux affichent le même formulaire.

1. **Service** : choisissez ce que vous voulez atteindre. Le port de l’appareil est rempli pour vous :

   | Service | Port de l’appareil |
   | --- | --- |
   | SSH | 22 |
   | RDP | 3389 |
   | VNC | 5900 |
   | HTTP | 80 |
   | HTTPS | 443 |
   | Autre | n’importe quel port ; choisissez TCP, UDP ou TCP + UDP |
   | Redirection | un port sur un *autre* hôte que l’appareil peut atteindre (voir [redirection de service](#reach-other-hosts-through-a-device)) |

   Modifiez **Port de l’appareil** si le service écoute ailleurs.
2. **Port du serveur** : laissez **Port libre aléatoire**. Le serveur choisit un port libre dans sa plage de tunnels.
3. **Autorisé depuis** : qui peut se connecter au port du serveur.
   * **Uniquement mon adresse IP actuelle** (par défaut) : uniquement l’adresse publique depuis laquelle vous naviguez.
   * **Plage réseau spécifique** : une liste, séparée par des virgules, d’adresses IP ou de plages CIDR, par exemple `198.51.100.0/24,203.0.113.7`. Seul IPv4 est pris en charge.
   * **Aucune restriction (accessible à tous)** : toute personne qui trouve le port peut atteindre l’appareil. Vous devez cocher **Je suis conscient du risque**. Évitez ce choix pour tout ce qui est sensible. Il n’est proposé que lorsque les ports publics de votre organisation sont **Ouverts à tous**.

   Lorsqu’une liste d’IP est exigée, le formulaire refuse une entrée plus large que /8, comme `10.0.0.0/7`.
4. **Fermer automatiquement** :
   * **Après une inactivité de *N* min** (activé par défaut, 5 minutes) : le tunnel se ferme lorsqu’aucune donnée n’est passée pendant cette durée. Décochez la case pour garder le tunnel ouvert lorsqu’il est inactif.
   * **Fermer après *h* h *m* min** : ferme le tunnel après une durée fixe, qu’il soit utilisé ou non (31 jours au maximum).
5. Cochez éventuellement **Enregistrer dans la bibliothèque pour le réutiliser** et donnez-lui un nom. Les paramètres du tunnel sont enregistrés dans l’onglet **Tunnels** de l’appareil, sous **Tunnels enregistrés et redirection de service**.
6. Cliquez sur **Créer le tunnel**.

Si le serveur ne peut pas créer le tunnel, le formulaire l’indique. Les causes habituelles sont que rien n’écoute sur le port de l’appareil, qu’un tunnel vers ce port avec la même liste d’accès existe déjà, ou que les ports publics de votre organisation ne l’autorisent pas.

Lorsque les ports publics sont désactivés, le formulaire n’est pas présent. L’onglet affiche « Les ports publics sont désactivés dans cette organisation. » et montre à la place la commande `procy` pour l’appareil.

{{< hint type=note >}}
Le serveur vérifie que le port de l’appareil écoute avant d’ouvrir le tunnel. Un appareil peut aussi limiter les cibles que les tunnels peuvent atteindre avec `tunnel_allowed` dans son `rport.conf` ; un tunnel hors de cette liste est refusé avec « Tunnel destination is not allowed by client configuration. ».

Un appareil dont le `rport.conf` contient `accept_from_server = false` n’accepte aucun tunnel du serveur (voir [ce qu’un appareil accepte](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Utilisez `procy forward` pour l’atteindre.
{{< /hint >}}

## Se connecter {#connect}

Les tunnels actifs sont listés sur la page **Tunnels** et dans l’onglet **Tunnels** de l’appareil, avec le port du serveur, les personnes autorisées à se connecter et l’heure de fermeture du tunnel. Sélectionnez un tunnel sur la page Tunnels pour afficher **Se connecter à *appareil*** avec une commande toute prête et un bouton **Copier**. Le bouton **Se connecter** (ou **Ouvrir**) lance un client pour vous :

* **SSH** : demande le nom d’utilisateur sur l’appareil, puis ouvre le client SSH de votre système via un lien `ssh://`, ou l’extension Secure Shell pour Chrome si vous l’avez activée. La commande affichée ressemble à `ssh -p 20417 <user>@usc1-1.connect.procy.sh`.
* **RDP** : télécharge un fichier `.rdp` pour n’importe quel client RDP, ou ouvre un lien `rdp://`, selon votre préférence.
* **VNC** : ouvre un lien `vnc://` dans votre visionneuse VNC.
* **HTTP / HTTPS** : ouvre la page dans un nouvel onglet du navigateur.

Définissez vos valeurs par défaut sous **Paramètres → Profil** : **Nom d’utilisateur RDP par défaut**, **Largeur de fenêtre préférée** et **hauteur**, **Ouvrir les connexions RDP hors navigateur avec**, et **Utiliser l’extension Secure Shell pour Chrome**. Elles sont conservées dans votre navigateur.

L’hôte du tunnel est le serveur qui détient la connexion de l’appareil. Sur Procy hébergé, il s’agit d’un nœud régional comme `usc1-1.connect.procy.sh`, avec les ports 20000 à 30000 ; votre pare-feu doit les autoriser en sortie (voir la [configuration réseau requise](/docs/hosted/network-requirements/)). Utilisez toujours l’hôte et le port qu’affiche le tunnel.

## Fermer un tunnel {#close-a-tunnel}

Cliquez sur l’action de fermeture à côté du tunnel sur la page Tunnels, ou sur **Supprimer** dans le menu du tunnel, dans l’onglet Tunnels de l’appareil. Les connexions ouvertes à travers le tunnel sont coupées.

Les tunnels se ferment aussi lorsqu’un administrateur restreint les ports publics : en passant de **Ouverts à tous** à **Avec une liste d’IP**, tout tunnel sans liste ou dont une entrée est plus large que permis se ferme ; en passant à **Désactivés**, tous les tunnels se ferment. Leurs connexions ouvertes se terminent avec eux. L’[activité des tunnels](/docs/remote-access/tunnel-activity/#why-a-connection-ended) affiche une telle connexion comme « Fermée : les ports publics ont été restreints ».

## Quand l’appareil se reconnecte {#when-the-device-reconnects}

Un tunnel ouvert sur le site web, via l’API ou avec `procy tunnel` revient lorsque son appareil se reconnecte : après une coupure réseau, après un redémarrage de l’appareil ou du serveur, et sur un cluster aussi lorsque l’appareil revient sur un autre nœud. Il conserve son id, son port lorsque ce port est libre (sinon il en obtient un autre, pour un port que le serveur avait choisi), sa liste d’IP, ses paramètres de proxy et d’authentification basique, et son heure d’ouverture.

Chacun est revérifié comme s’il était ouvert maintenant : les ports publics de votre organisation, les demandes d’accès approuvées, `tunnel_allowed` et `accept_from_server` de l’appareil, et les ports autorisés du serveur. Un tunnel ne revient pas lorsque :

* quelqu’un l’a fermé ;
* les ports publics de l’organisation ne l’autorisent plus ;
* sa durée **Fermer après** est écoulée. Il conserve cette durée : un tunnel ouvert pour deux heures se ferme deux heures après son ouverture, même si l’appareil s’est absenté entre-temps ;
* il est resté inactif pendant sa durée d’**inactivité**. Cette durée court depuis la dernière utilisation du tunnel, que le serveur note lorsque l’appareil part et toutes les quelques minutes pendant que le tunnel est utilisé ; la reconnexion ne la remet pas à zéro. Pour un tunnel noté par un serveur en version 0.41 ou antérieure, qui ne notait pas son utilisation, la durée court depuis l’ouverture du tunnel ;
* il ne peut pas revenir tel qu’il était : un port que vous avez choisi est désormais pris (ou il n’y a plus aucun port libre), ou bien un proxy ou une authentification basique ne peut pas être mis en place par le serveur ;
* il a été ouvert dans une autre organisation, par exemple avant que l’appareil ne soit déplacé. Déplacer un appareil n’emporte pas ses tunnels ouverts ;
* la vérification `tunnel_allowed` de l’appareil échoue ou ne répond pas : l’appareil vérifie ses tunnels l’un après l’autre, et ceux qui n’ont pas obtenu de réponse dans les 10 secondes environ suivant la reconnexion ne reviennent pas ;
* la version de l’appareil ne peut pas être lue, comme pour une version compilée par vos soins ;
* sur un cluster, deux nœuds détiennent des copies différentes du tunnel (une autre liste d’IP, une autre authentification ou une autre cible) et il est impossible de savoir laquelle est la plus récente.

Un tunnel qui revient alors que les demandes d’accès de l’appareil ne peuvent pas encore être vérifiées est retenté pendant deux minutes, et pas au-delà de sa durée **Fermer après** ; il n’est pas listé tant qu’il n’est pas ouvert. Passé ce délai, il est abandonné.

Un tunnel qui revient conserve la limite de transfert de son organisation telle qu’elle est : lorsque l’organisation dépasse le transfert de son forfait, le tunnel revient au débit ralenti, comme les tunnels restés ouverts.

Sur un cluster, la fermeture d’un tunnel ou la réduction de sa liste d’IP est inscrite dans la base de données avant que la modification ne reçoive une réponse, afin qu’elle tienne si le nœud s’arrête juste après ; si la base de données est injoignable à ce moment-là, la modification est tout de même effectuée et confirmée, puis écrite dès que la base de données est de retour.

Le journal du serveur indique quel tunnel n’est pas revenu et pourquoi. L’appareil lui-même se connecte dans tous les cas.

Lorsque l’appareil revient sur une nouvelle connexion avant que le serveur n’ait remarqué la disparition de l’ancienne (une brève coupure réseau), le serveur ferme d’abord l’ancienne connexion et attend jusqu’à 3 secondes environ l’arrêt de ses tunnels, afin qu’ils reviennent sur les mêmes ports.

Un tunnel avec un sous-domaine obtient sa propre route dans le serveur web pour ce sous-domaine. Lorsque le tunnel se termine et que la route ne peut pas être supprimée immédiatement, le serveur réessaie en arrière-plan et réserve le port du tunnel jusqu’à la disparition de la route, afin que le sous-domaine ne mène jamais à un autre appareil.

L’hôte d’un tunnel revenu est le nœud qui détient désormais l’appareil : sur un cluster avec un nom par nœud, l’hôte peut changer alors que le port reste le même. Utilisez toujours l’hôte et le port qu’affiche le tunnel.

## Atteindre d’autres hôtes via un appareil {#reach-other-hosts-through-a-device}

Un appareil peut rediriger vers d’autres hôtes de son réseau, par exemple la page web d’une imprimante, un commutateur ou un serveur sans client Procy. Choisissez **Redirection** comme service, choisissez le **Service redirigé** (SSH, RDP, HTTP, ...), saisissez l’**IP / nom d’hôte de destination** tel que l’appareil le voit (comme `192.168.1.20`) et définissez le **Port de l’appareil**.

L’appareil doit être autorisé à atteindre cette cible. Par défaut, il peut atteindre n’importe quelle adresse ; son administrateur peut restreindre cela avec `tunnel_allowed` dans `rport.conf`, par exemple `tunnel_allowed = ['127.0.0.0/8']` pour n’autoriser que les tunnels vers l’appareil lui-même. Une entrée avec seulement un port, comme `':22'`, autorise ce port sur l’appareil lui-même ; pour l’autoriser sur tous les hôtes que l’appareil peut atteindre, écrivez `'0.0.0.0/0:22'`. Les clients jusqu’à la version 0.30.1 comprenaient `':22'` comme le port 22 sur tous les hôtes. Voir `rport.example.conf` pour d’autres exemples.

## Gérer les tunnels via l’API {#manage-tunnels-through-the-api}

Tout ce qui précède est disponible via l’API. Les exemples utilisent un [jeton d’API](/docs/api-and-cli/api-authentication/) et Procy hébergé ; pour votre propre serveur, remplacez `procy.sh` par son adresse.

```shell
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'
```

### Lister les tunnels {#list-tunnels}

Tous les tunnels actifs que vous pouvez voir :

```shell
curl -s -u "$CREDS" "$PROCY/tunnels" | jq
```

Les tunnels d’un appareil font partie des détails de l’appareil :

```shell
CLIENT_ID=2ba9174e-640e-4694-ad35-34a2d6f3986b
curl -s -u "$CREDS" "$PROCY/clients/$CLIENT_ID" | jq '.data.tunnels'
```

### Créer un tunnel {#create-a-tunnel}

`PUT /clients/{client_id}/tunnels` avec les paramètres en paramètres de requête :

```shell
curl -s -u "$CREDS" -X PUT -G "$PROCY/clients/$CLIENT_ID/tunnels" \
  -d remote=22 \
  -d scheme=ssh \
  -d acl=203.0.113.7 \
  -d idle-timeout-minutes=15 | jq
```

*`-G` fait ajouter par curl les paires `-d` à l’URL.*

La réponse contient le nouveau tunnel :

```json
{
  "data": {
    "id": "1",
    "lhost": "0.0.0.0",
    "lport": "20417",
    "rhost": "0.0.0.0",
    "rport": "22",
    "lport_random": true,
    "scheme": "ssh",
    "acl": "203.0.113.7",
    "idle_timeout_minutes": 15,
    "tunnel_host": "usc1-1.connect.procy.sh"
  }
}
```

Connectez-vous à `tunnel_host` (ou à l’adresse de votre serveur, lorsqu’il est vide) sur le port `lport`.

Paramètres :

`remote` (obligatoire)
: Le port de l’appareil, comme `22`, ou `<host>:<port>` pour rediriger via l’appareil vers un autre hôte, comme `192.168.1.20:80`.

`local`
: Le port du serveur. Omettez-le pour obtenir un port libre aléatoire. Il doit se trouver dans les `used_ports` du serveur (par défaut `20000-30000`) et ne pas figurer dans `excluded_ports`.

`scheme`
: Ce que transporte le tunnel : `ssh`, `rdp`, `vnc`, `http`, `https`, ou un autre schéma d’URI de 15 caractères au plus. Sert à construire les liens et à choisir le proxy du navigateur.

`protocol`
: `tcp` (par défaut), `udp` ou `tcp+udp`.

`acl`
: Adresses IPv4 ou plages CIDR, séparées par des virgules, autorisées à se connecter, comme `203.0.113.7,198.51.100.0/24`. Omettez-le pour autoriser tout le monde.

`idle-timeout-minutes`
: Fermer le tunnel après ce nombre de minutes d’inactivité. 5 par défaut, une semaine au maximum (10080).

`skip-idle-timeout`
: `1` garde le tunnel ouvert lorsqu’il est inactif. Ne le combinez pas avec `idle-timeout-minutes`.

`auto-close`
: Fermer le tunnel après une durée fixe, exprimée comme `90m` ou `2h30m` (31 jours au maximum).

`check_port`
: `0` saute la vérification que le port de l’appareil écoute (TCP uniquement ; activée par défaut).

`name`
: Un libellé pour le tunnel.

`http_proxy`, `host_header`, `auth_user`, `auth_password`
: Le proxy de navigateur intégré des serveurs auto-hébergés ; voir [le proxy inverse plus bas](#reverse-proxy-for-web-pages).

Les erreurs sont renvoyées avec un code que vous pouvez tester, par exemple `ERR_CODE_TUNNEL_TO_PORT_EXIST` (un tunnel vers ce port avec la même liste d’accès existe), `ERR_CODE_REMOTE_PORT_NOT_OPEN` (rien n’écoute sur le port de l’appareil), `ERR_CODE_LOCAL_PORT_IN_USE` et `ERR_CODE_INVALID_ACL`. Sur Procy hébergé, une organisation qui a atteint sa [limite stricte de transfert](/docs/hosted/billing-and-usage/#when-you-reach-the-transfer-allowance) reçoit `403` avec `ERR_CODE_TRANSFER_LIMIT` pour les nouveaux tunnels.

Lorsque les [ports publics](#public-ports-in-your-organization) de votre organisation n’autorisent pas le tunnel, la réponse arrive avant que l’appareil ne soit interrogé :

| Code | HTTP | Message |
| --- | --- | --- |
| `ERR_CODE_PUBLIC_PORTS_OFF` | 403 | Public ports are off in this organization. Connect with procy forward instead: procy forward DEVICE PORT. |
| `ERR_CODE_PUBLIC_PORTS_LIST_REQUIRED` | 400 | This organization allows public ports only with an IP list. Add the addresses that may connect. |
| `ERR_CODE_PUBLIC_PORTS_LIST_TOO_WIDE` | 400 | *entry* is wider than this organization allows (at most /8 for IPv4, /32 for IPv6). |
| `ERR_CODE_PUBLIC_PORTS_UNKNOWN` | 503 | The server couldn’t check this organization’s public ports setting. Try again in a minute. |

`ERR_CODE_PUBLIC_PORTS_UNKNOWN` signifie que le serveur n’a pas pu lire le paramètre. Il n’ouvre alors aucun nouveau port et n’en ferme aucun qui soit ouvert. Un appareil qui refuse les connexions établies par le serveur répond `409` avec `ERR_CODE_DEVICE_REFUSES_SERVER` : « NAME doesn’t accept connections made by the Procy server (its [connections] accept_from_server setting). ».

### Modifier qui peut se connecter {#change-who-may-connect}

Remplacez la liste d’accès d’un tunnel en cours :

```shell
curl -s -u "$CREDS" -X PUT "$PROCY/clients/$CLIENT_ID/tunnels/1/acl" \
  -H 'Content-Type: application/json' \
  --data-raw '{"acl": "203.0.113.7,198.51.100.0/24"}'
```

Les connexions ouvertes depuis une adresse que la nouvelle liste n’autorise pas se terminent immédiatement ; celles qui proviennent d’adresses autorisées continuent. L’activité des tunnels affiche chaque connexion terminée comme « Terminée : ne figure plus dans la liste d’IP du tunnel ». Via le proxy du navigateur, les pages et websockets ouverts depuis une telle adresse se terminent aussi. Une liste non valide ne change rien, pas plus qu’une liste que les ports publics de votre organisation n’autorisent pas : la réponse est le code du tableau ci-dessus.

### Fermer un tunnel via l’API {#close-a-tunnel-through-the-api}

```shell
curl -s -u "$CREDS" -X DELETE "$PROCY/clients/$CLIENT_ID/tunnels/1"
```

Ajoutez `?force=1` pour le fermer même lorsque des connexions sont ouvertes.

### Tunnels enregistrés {#stored-tunnels}

Les tunnels enregistrés sont des paramètres de tunnel sauvegardés par appareil : `GET`, `POST`, `PUT` et `DELETE` sur `/clients/{client_id}/stored-tunnels`. Voir la [référence de l’API](/docs/api/).

L’enregistrement d’un tunnel que les ports publics de votre organisation ne permettraient pas de démarrer est refusé avec le même code que son démarrage. Les tunnels enregistrés avant une modification restent ; l’interface web signale ceux qui ne peuvent pas démarrer, par exemple « Ne peut pas démarrer tant que les ports publics sont désactivés ».

## Tunnels que l’appareil ouvre lui-même {#tunnels-the-device-opens-itself}

Un appareil peut aussi ouvrir des tunnels au démarrage, listés sous `remotes` dans son `rport.conf` :

```toml
[client]
  remotes = ['22', '3389:3389']
```

`'22'` rend le port 22 de l’appareil disponible sur un port aléatoire du serveur ; `'2222:22'` utilise le port 2222 du serveur. Ces tunnels restent actifs tant que l’appareil est connecté et gardent un port ouvert en permanence ; préférez donc les [tunnels à la demande](/docs/remote-access/on-demand-tunnels/), sauf si vous avez besoin d’un port fixe.

Les propres tunnels de l’appareil suivent les ports publics de votre organisation comme tous les autres. Un tunnel que le paramètre n’autorise pas n’est pas ouvert ; l’appareil se connecte quand même, et tout le reste fonctionne : commandes, scripts, terminaux et `procy forward`. Cela vaut aussi pour les clients plus anciens. Un appareil avec `accept_from_server = false` n’ouvre aucun tunnel de lui-même : il consigne `remotes are ignored: [connections] accept_from_server = false` et se connecte sans eux.

## Proxy inverse pour les pages web {#reverse-proxy-for-web-pages}

**Auto-hébergement uniquement.** Un serveur auto-hébergé peut placer son propre proxy inverse HTTPS devant un tunnel ; vous ouvrez ainsi l’interface web d’un appareil (routeur, commutateur, NAS) avec le certificat valide du serveur au lieu du certificat auto-signé de l’appareil, et éventuellement derrière un nom d’utilisateur et un mot de passe. Le même proxy sert [noVNC](/docs/remote-access/novnc-proxy/) et [RDP dans le navigateur](/docs/remote-access/rdp-proxy/). Il n’est pas disponible sur Procy hébergé ; l’interface web masque l’option lorsque le serveur ne la propose pas.

{{< mermaid class="text-center">}}
flowchart LR
  0[Votre navigateur] --> 1[Proxy HTTPS sur le serveur] --> 2[Tunnel] --> 3[Client Procy] --> 4[Serveur web]
{{< /mermaid >}}

Activez-le avec un certificat et une clé dans la section `[server]` de `rportd.conf`, puis redémarrez `rportd` :

```toml
[server]
  tunnel_proxy_cert_file = "/etc/rport/tunnels.crt"
  tunnel_proxy_key_file = "/etc/rport/tunnels.key"
```

Le certificat doit correspondre au nom d’hôte avec lequel vous ouvrez les tunnels ; joignez donc le serveur par son nom, pas par son adresse IP. Si l’API tourne sous le même nom, vous pouvez utiliser le même certificat. Vous pouvez aussi laisser le serveur obtenir lui-même un certificat avec `tunnel_enable_acme` (voir [l’ACME intégré](/docs/self-hosting/securing-rportd-with-https/#use-the-built-in-acme)).

Lorsque le proxy est activé, le formulaire de tunnel affiche **Ouvrir dans le navigateur via le proxy HTTP intégré** pour HTTP et HTTPS. Via l’API, ajoutez `http_proxy=1` :

```shell
curl -s -u "$CREDS" -X PUT -G "https://procy.example.com/api/v1/clients/$CLIENT_ID/tunnels" \
  -d remote=192.168.1.1:443 \
  -d scheme=https \
  -d acl=203.0.113.7 \
  -d http_proxy=1 \
  -d host_header=router.lan \
  -d auth_user=admin \
  -d auth_password='<password>' | jq
```

* Le proxy écoute sur le port du serveur du tunnel ; le tunnel brut situé derrière n’est lié qu’à localhost. La liste d’accès s’applique au proxy.
* `host_header` remplace l’en-tête `Host` envoyé à l’appareil, pour les serveurs web qui ont besoin d’un nom particulier. Par défaut, l’en-tête de votre navigateur est transmis.
* `auth_user` et `auth_password` (les deux ou aucun) placent une authentification HTTP basique devant la page.

Ouvrez `https://procy.example.com:<lport>/`, ou la `tunnel_url` de la réponse si le serveur utilise des [sous-domaines](/docs/remote-access/tunnels-on-subdomains/).
