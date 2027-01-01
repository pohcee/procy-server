---
title: "Connexions directes"
weight: 28
slug: direct-connections
source_hash: e7194d025a1698c20ca2c356967d3de3e4633b0b9b42448948d4ebbe0f36e04d
---
{{< toc >}}

{{< hint type=note >}}
**Bêta.** Les connexions directes nécessitent la version 0.52.0 ou ultérieure du client Procy sur l’appareil. `procy` sur votre
ordinateur nécessite la version 1.17.0. La version 0.53.0 du client et la 1.18.0 de `procy` sont plus rapides, et avec ce client,
les données des pages web peuvent passer par Procy quand il n’y a pas de voie directe.
{{< /hint >}}

Avec une connexion directe, les données vont directement d’une extrémité à l’autre, chiffrées de l’une à l’autre. On parle
aussi de connexion point à point. Procy ne fait que mettre les deux en relation : il transmet une courte demande et sa réponse.
**Les données elles-mêmes ne passent pas par Procy.** Quand les deux extrémités sont dans le même réseau, elles n’en sortent pas,
et le débit de la ligne internet n’a pas d’importance. Voir [quand la voie directe est plus rapide](#how-fast-it-is).

Cette page s’adresse aux administrateurs d’une organisation dans Procy, et aux personnes qui gèrent le réseau d’un site. Ces
dernières trouveront ce dont elles ont besoin dans [ce que le réseau doit autoriser](#what-the-network-must-allow).

## Ce qui peut passer en direct {#what-can-go-directly}

| Connexion | Où vous le choisissez | S’il n’y a pas de voie directe |
| --- | --- | --- |
| [Entre deux appareils](/docs/remote-access/tunnels-between-devices/) | dans le tunnel, ou dans le [profil d’appareils](/docs/devices/device-profiles/#tunnels) dont il provient | selon votre choix : par Procy, ou pas du tout |
| [Depuis un ordinateur avec `procy`](/docs/remote-access/connecting-with-procy/#straight-to-the-device) | pour l’organisation, ou dans la commande | selon votre choix, comme ci-dessus |
| [Depuis des pages web](#tunnels-from-web-pages) de votre propre application vers un programme d’un appareil | dans le tunnel ; l’application peut autoriser moins | selon votre choix, comme ci-dessus |

Il y a trois choix :

| Choix | Dans l’API | Effet |
| --- | --- | --- |
| **Par le serveur Procy** | `relay` | Comme toujours. Fonctionne sur tout réseau qui permet aux appareils de joindre Procy. C’est le choix par défaut. |
| **En direct si possible** | `direct_first` | En direct là où les réseaux le permettent, sinon par le serveur Procy. |
| **Uniquement en direct** | `direct` | Jamais par le serveur Procy. Si les réseaux ne permettent pas de connexion directe, il n’y en a pas. |

Avec **En direct si possible**, la première connexion peut attendre jusqu’à 4 secondes pendant l’essai. Si l’appareil
n’a pas été joint en direct récemment, elle n’attend qu’une seconde, et l’essai continue en arrière-plan. Voir
[quels appareils peuvent se connecter en direct](#which-devices-can-connect-directly).

Dans tous les cas, les données sont chiffrées d’une extrémité à l’autre : le serveur Procy transmet ce qu’il ne peut pas lire.

Avec `procy`, ces commandes peuvent passer en direct : `ssh`, `scp`, `rsync`, `sshfs`, `rdp`, `forward` et `connect`.

Restent sur le serveur Procy : les ports publics, puisque ce sont des ports de ce serveur ; les pages de terminal, de bureau à
distance et de fichiers du site web ; et `procy mount`, car le serveur se connecte à l’appareil à sa place.

**Tout cela se règle dans Procy, et rien sur les appareils.** Les modifications atteignent un appareil connecté en quelques
secondes, sans redémarrage.

## Ce que le réseau doit autoriser {#what-the-network-must-allow}

Souvent, il n’y a rien à changer. Les deux extrémités demandent leur adresse extérieure à un serveur sur Internet (cela
s’appelle STUN), puis s’envoient des paquets depuis l’intérieur. La plupart des routeurs laissent entrer les réponses.

**En sortie**, depuis le réseau de chaque extrémité :

| Depuis | Destination | Port | Pourquoi |
| --- | --- | --- | --- |
| Appareil | `connect.procy.sh` | TCP 80 ou 443 | La connexion de l’appareil à Procy, voir les [exigences réseau](/docs/hosted/network-requirements/#devices-the-procy-client) |
| Ordinateurs et navigateurs | `procy.sh` | TCP 443 | La mise en relation |
| Tous | `us-central1.connect.procy.sh`, `us-east1.connect.procy.sh` | UDP 3478 | Connaître l’adresse extérieure (STUN) |
| Tous | toutes | UDP, tous les ports | La connexion directe elle-même |

Ce sont les noms de Procy hébergé. Pour votre propre serveur, utilisez les noms de ses [réglages](#on-your-own-server). Les
adresses fixes figurent dans les [exigences réseau](/docs/hosted/network-requirements/#if-your-firewall-allows-ip-addresses-only).

**En entrée**, rien, sauf si les routeurs sont trop stricts. Certains routeurs et pare-feu utilisent un autre port extérieur
pour chaque destination (NAT symétrique), ce qui est courant dans les réseaux d’entreprise. Quand les deux extrémités ont un tel
routeur, ou quand l’une en a un et que l’autre ne laisse entrer que des expéditeurs connus, elles ne peuvent pas se trouver.
[Redirigez](#forward-a-port) alors un port UDP vers l’appareil.

### Rediriger un port {#forward-a-port}

Un seul port UDP suffit pour toutes les connexions directes d’un appareil, de tous types. La règle sur le routeur ou le
pare-feu :

| Règle | Valeur |
| --- | --- |
| Protocole | UDP |
| Port extérieur | un port de votre choix, par exemple 7651 |
| Rediriger vers | l’adresse intérieure de l’appareil, et un port UDP libre sur celui-ci, par exemple 7651 |
| Sources autorisées | toutes les adresses, si des personnes ou des navigateurs peuvent se trouver n’importe où ; sinon les adresses des autres extrémités |

Indiquez-le ensuite à Procy : ouvrez la page de l’appareil, onglet **Tunnels**, carte **Connexions directes**, et choisissez
**Configurer** à côté de **Port UDP redirigé**.

- **Port UDP de l’appareil** : celui vers lequel mène la règle.
- **Port externe** : seulement s’il est différent.
- **Adresses publiques du site** : en général vide, car Procy trouve l’adresse lui-même. Si le site a plusieurs lignes Internet
  ou adresses extérieures, saisissez celles depuis lesquelles le port est redirigé.

L’enregistrement met fin aux connexions directes ouvertes de l’appareil ; les nouvelles utilisent le port.

Côté réseau, faites attention à ces trois points :

- **Donnez à l’appareil une adresse fixe** dans son réseau, sinon la règle finira par mener ailleurs.
- **Le pare-feu de l’appareil lui-même** doit aussi laisser entrer le port :

  ```sh
  sudo ufw allow 7651/udp                                                         # Ubuntu, Debian avec ufw
  sudo firewall-cmd --permanent --add-port=7651/udp && sudo firewall-cmd --reload # Red Hat et autres avec firewalld
  ```

  Sous Windows, dans PowerShell en tant qu’administrateur :

  ```powershell
  New-NetFirewallRule -DisplayName 'Procy direct connections' -Direction Inbound -Action Allow `
    -Protocol UDP -LocalPort 7651 -Program 'C:\Program Files\rport\rport.exe'
  ```

- **Ce que l’appareil envoie depuis ce port** doit sortir avec la même adresse et le même port extérieurs que ceux qui sont
  redirigés. La plupart des routeurs le font d’eux-mêmes. Sur un site qui a plusieurs adresses extérieures, vous devrez
  peut-être ajouter une règle de NAT sortant (source) pour ce port.

En IPv6, rien n’est redirigé. Si votre pare-feu bloque l’IPv6 entrant, vous pouvez ouvrir le même port UDP vers l’appareil.

### Plusieurs appareils derrière un même routeur {#several-devices-behind-one-router}

Chaque appareil a besoin de son propre port extérieur. Le port sur l’appareil peut être le même :

| Extérieur | Redirigé vers | Dans Procy, pour cet appareil |
| --- | --- | --- |
| `203.0.113.10`, UDP 7651 | `10.1.0.2`, UDP 7651 | port UDP 7651 |
| `203.0.113.10`, UDP 7652 | `10.1.0.3`, UDP 7651 | port UDP 7651, port externe 7652 |

### Ce que le port ouvert expose {#what-the-open-port-exposes}

- **Il ne répond qu’aux connexions annoncées.** Chacune doit d’abord être annoncée par Procy, qui vérifie qui la demande. Tout
  ce qui arrive d’autre sur le port ne reçoit aucune réponse : un scan de ports ne peut donc pas savoir qu’il y a quelque chose.
- **Il ne mène qu’à ce qui est réglé dans Procy.** Une page web atteint un seul programme, un tunnel entre appareils sa seule
  cible, et une personne ce que son accès lui permet. L’appareil vérifie en plus ce que ses propres réglages refusent.
- **Tout le trafic est chiffré** entre les deux extrémités, et chacune vérifie la clé de l’autre.
- **Il ne donne aucun accès de maintenance.** Personne ne peut se connecter à l’appareil ni à Procy par ce port. La connexion
  que Procy utilise lui-même pour l’appareil en est une autre, que l’appareil ouvre depuis l’intérieur.
- **Les journaux** ne contiennent ni adresses extérieures, ni jetons, ni aucune des données.

## Entre appareils {#between-devices}

Créez ou modifiez un [tunnel entre appareils](/docs/remote-access/tunnels-between-devices/#set-up-a-tunnel-between-devices) et,
sous **Chemin des données**, choisissez **En direct si possible** ou **Uniquement en direct**. Dans un profil d’appareils, le
choix se trouve dans le formulaire du tunnel et s’applique au tunnel de chaque appareil. Les deux appareils ont besoin du client
Procy 0.52.0 ; avec un client plus ancien, **En direct si possible** passe par le serveur Procy, et **Uniquement en direct**
indique que l’appareil doit être mis à jour.

Tout le reste ne change pas : les sources autorisées, les clés des appareils, le basculement, les limites et l’activité. Les
deux appareils gardent aussi leur connexion chiffrée par Procy ouverte tant que la connexion directe est utilisée. Elle ne
transporte alors aucune donnée, mais quand elle se termine, par exemple parce que vous désactivez le tunnel, la connexion
directe se termine aussi.

## Les personnes avec procy {#people-with-procy}

Sous **Paramètres → Organisation → Connexions directes**, **Connexions des personnes** indique comment `procy` se connecte quand
une commande ne dit rien d’autre. Voir [directement vers l’appareil](/docs/remote-access/connecting-with-procy/#straight-to-the-device).

## Tunnels depuis des pages web {#tunnels-from-web-pages}

Certaines applications web affichent ou chargent des données conservées sur un ordinateur d’un site. En général, ces données
font un détour par un serveur sur Internet. Avec un tunnel depuis des pages web, les pages de l’application, dans le navigateur
d’une personne, les échangent directement avec un programme de l’appareil. Le navigateur n’a besoin de rien installer ; il peut
demander une fois à la personne si la page peut accéder aux appareils du réseau local.

Vous devez être **administrateur** dans Procy, et l’application doit [le prendre en charge](#for-developers).

1. **Une fois pour l’organisation :** ouvrez **Paramètres → Organisation → Connexions directes**. Ajoutez la clé publique avec
   laquelle l’application signe, et les adresses de ses pages, par exemple `https://app.example.com`. Le fournisseur de
   l’application vous donne les deux. La carte indique aussi l’**Adresse pour l’application** et les **Serveurs STUN**, dont le
   fournisseur a besoin.
2. **Pour chaque appareil :** ouvrez **Tunnels**, choisissez **Nouveau tunnel**, et faites-le partir de pages web. Choisissez
   l’appareil, puis saisissez un nom et le **port** sur lequel le programme écoute sur l’appareil. Sous **Chemin
   des données**, choisissez si les données peuvent passer par Procy quand il n’y a pas de voie directe.

Certaines applications font elles-mêmes ces deux étapes. Une telle application vous envoie une fois vers Procy, sur une page qui dit ce
qu’elle demande : les adresses de ses pages, les ports sur les appareils, et si les données peuvent passer par Procy. Après
**Approuver**, elle configure ses tunnels vers vos appareils, uniquement vers ces ports, et vous ne saisissez aucune clé. S’il existe
déjà une approbation de la même application, la page montre ce qui changerait ; n’approuvez que si vous vous y attendiez. Sous
**Paramètres → Organisation → Connexions directes**, vous pouvez désactiver une application, ou la supprimer avec ses tunnels. Ce
qu’elle modifie figure sous son nom dans le journal d’audit.

Le programme doit écouter sur l’appareil lui-même (`127.0.0.1`), afin que le port ne soit pas ouvert dans le réseau de
l’appareil. Il doit écouter en permanence, même quand aucune page n’est connectée : sinon, la vérification indique que le
programme ne répond pas (`unavailable` avec la raison `program`). Un appareil peut avoir un seul tunnel depuis des pages web,
et jusqu’à 64 navigateurs peuvent y être connectés en même temps. Une page peut être connectée à plusieurs appareils, chacun
avec son propre tunnel.

{{< hint type=important >}}
**Vérifiez le port.** Les pages atteignent le programme qui y écoute, quel qu’il soit. Le programme doit vérifier
[la première ligne](#the-first-line) de chaque connexion, pour que rien d’autre sur l’appareil ne puisse se faire passer pour
Procy. N’indiquez pas le port d’une base de données, d’un partage de fichiers ou d’un autre programme qui n’a pas été conçu pour
cela.
{{< /hint >}}

**Qui peut entrer.** Pour chaque connexion, l’application signe un jeton pour un navigateur et un appareil, qui expire en
5 minutes au plus. Le serveur de Procy et l’appareil le vérifient tous deux avec la clé publique, et le serveur ne laisse faire la
demande qu’aux pages que vous avez indiquées. Sans clé, personne n’entre. Ce qu’une personne peut voir ou faire dépend de
l’application.

Pour le **Chemin des données**, c’est le plus strict de deux choix qui compte : le vôtre dans le tunnel, et celui de l’application dans
le jeton. Si l’application n’autorise pas le passage par Procy, ses données vont uniquement en direct. Les données qui passent par
Procy comptent comme trafic de votre organisation, et l’appareil a besoin pour cela du client Procy 0.53.0.

Un jeton ouvre ce seul programme et rien d’autre : ni un autre port ou un autre appareil, ni un accès de maintenance. Si le
`rport.conf` de l’appareil contient une liste `tunnel_allowed` qui exclut le port, ou refuse les connexions venant du serveur,
il n’y a pas de tunnel. Les modifications du tunnel figurent dans le journal d’audit sous `client.direct`, avec les anciennes et
les nouvelles valeurs et leur auteur ; celles des clés et des pages sous `organization.direct`.

### Le fichier du programme {#the-programs-file}

Le client Procy écrit un fichier, `program.json`, qui indique au programme ce dont il a besoin. Il se trouve dans le premier de
ces dossiers qui existe ou peut être créé ; la page du tunnel indique lequel :

| | Linux | Windows |
| --- | --- | --- |
| D’abord | `/var/lib/procy-direct` | `C:\Program Files\procy-direct` |
| Sinon | le dossier `direct` dans le répertoire de données du client, en général `/var/lib/rport/direct` | le dossier `direct` dans le répertoire de données du client |

```json
{"v": 1, "device": "…", "target": "127.0.0.1:8090", "fingerprint": "AB:CD:…", "secret": "…", "api": "http://127.0.0.1:7650"}
```

| Champ | Ce que c’est |
| --- | --- |
| `device` | L’ID de l’appareil, que les jetons nomment |
| `target` | L’adresse du tunnel. Un programme qui y trouve une autre adresse que la sienne ne reçoit aucune connexion |
| `fingerprint` | L’empreinte de la clé de l’appareil, que les pages de l’application vérifient |
| `secret` | Prouve au programme qu’une connexion vient du client Procy. Il reste le même tant que le fichier n’est pas supprimé |
| `api` | L’endroit où les programmes de l’appareil peuvent lister et fermer les connexions |

D’autres champs pourront s’y ajouter. Le fichier est réécrit chaque fois que le tunnel change : relisez-le donc quand le secret
ne correspond pas.

**Qui peut le lire.** L’utilisateur du client lui-même et les administrateurs le peuvent. Un programme exécuté par un autre
utilisateur y accède grâce à un groupe, de l’une de ces deux façons :

- **Le dossier a le groupe.** La personne qui installe le programme crée le dossier au préalable, et rien n’est à saisir dans
  Procy. Sous Linux, pour un programme du groupe `example-app` :

  ```sh
  sudo install -d -o rport -g example-app -m 2750 /var/lib/procy-direct
  ```

  Sous Windows, dans PowerShell en tant qu’administrateur :

  ```powershell
  New-Item -ItemType Directory 'C:\Program Files\procy-direct'
  icacls 'C:\Program Files\procy-direct' /grant 'example-app:(OI)(CI)RX'
  ```

- **Le groupe est dans le tunnel**, sous **Groupe du programme**. Sous Linux, l’utilisateur du client doit faire partie de ce
  groupe, et le programme doit pouvoir accéder au dossier.

Les groupes dont tout le monde fait partie, comme `users`, `nogroup`, `Everyone` ou `Domain Users`, sont refusés dans le tunnel
et ignorés sur le dossier. Le client n’utilise le dossier que s’il appartient à l’utilisateur du client ou à root, et que les
autres ne peuvent pas y écrire.

### La première ligne {#the-first-line}

Le programme reçoit une connexion TCP pour chaque flux qu’une page ouvre. Le client Procy **envoie toujours d’abord une ligne**,
avant tout ce qui vient de la page :

```json
{"v":1,"secret":"…","connection":"0f62f9f1…","fingerprint":"AB:CD:…"}
```

C’est du JSON, terminé par un saut de ligne. Le programme compare `secret` avec celui de `program.json`, et ferme la connexion
s’il est faux ou absent. `fingerprint` est l’empreinte de la clé du navigateur, celle pour laquelle le jeton de l’application a
été signé. Après le saut de ligne viennent les octets de la page.

**Cette ligne fait partie de l’interface et elle reste.** Des versions ultérieures pourront y ajouter des champs, que les
programmes doivent ignorer, mais ne la supprimeront pas et ne changeront pas le sens de ces champs tant que `v` vaut 1.

## Quels appareils peuvent se connecter en direct {#which-devices-can-connect-directly}

Pour chaque appareil qui utilise des connexions directes, Procy retient si elles fonctionnent bien, et l’indique par une icône à côté du
statut de l’appareil dans la liste des appareils, dans la liste des tunnels et sur la carte :

| État | Signification |
| --- | --- |
| **Fonctionne en direct** | La plupart des autres peuvent s’y connecter en direct |
| **En direct avec certains réseaux** | Cela dépend du réseau à l’autre extrémité |
| **Passe par Procy** | Il n’a pas pu être joint en direct récemment, ou son réseau ou son client ne le permet pas |
| **Pas vérifié récemment** | Inconnu : l’appareil est hors ligne, ou sa dernière vérification est trop ancienne |

Survolez l’icône pour voir pourquoi, et quand l’appareil a été vérifié et joint en direct pour la dernière fois. La page de l’appareil
l’indique aussi. Dans la liste des appareils, vous pouvez filtrer par état.

L’état provient des vérifications faites quand un appareil se connecte, est mis à jour ou reçoit un autre réglage, puis au moins toutes
les heures ; et des connexions réelles, des tests et des tests de débit. Une vérification compte pendant 3 heures et une connexion
échouée pendant une heure, car les réseaux changent. L’état n’est qu’une indication qui évite d’attendre : **En direct si possible**
essaie quand même la voie directe à chaque fois, et **Uniquement en direct** le fait toujours complètement.

## Vérifier et tester {#check-and-test}

Vous trouverez les deux sur la page de l’appareil, onglet **Tunnels**, carte **Connexions directes**, et sur la page d’un tunnel
depuis des pages web.

**Vérifier maintenant** demande à l’appareil ce qu’il voit : si les serveurs STUN lui répondent, derrière quel type de routeur il
se trouve, si le port redirigé est joignable depuis l’extérieur, et si le programme accepte des connexions. Procy le fait aussi
de lui-même environ toutes les 10 minutes pour les appareils qui ont un tunnel depuis des pages web. Une vérification ne
perturbe jamais les connexions ouvertes.

| Résultat | Signification |
| --- | --- |
| **Prêt** | La plupart des navigateurs, ordinateurs et appareils passent |
| **Dépend du réseau** | Cela dépend du réseau à l’autre extrémité. Un port redirigé règle le problème |
| **UDP est bloqué chez …** | L’appareil n’a reçu aucune réponse d’Internet en UDP. D’autres appareils du même réseau peuvent quand même le joindre |
| **Le port redirigé n’est pas joignable** | La règle sur le routeur, ou un pare-feu |
| **Le programme ne répond pas** | Rien n’accepte de connexions sur le port du tunnel |
| **Inconnu**, **Pas encore vérifié** | La vérification elle-même a échoué, ou il n’y en a pas encore eu. Réessayez |

La page signale aussi un appareil hors ligne, qui doit être mis à jour ou qui n’autorise pas les connexions directes.

**Tester depuis ce navigateur** établit une vraie connexion directe entre le navigateur devant lequel vous êtes et l’appareil,
puis la ferme. Il n’envoie rien au programme. C’est le test à utiliser : s’il fonctionne depuis l’extérieur du site, le réseau
est bon. S’il échoue, il indique de quel côté l’UDP est bloqué, dans la mesure où on peut le savoir.

Le **Test de débit**, à côté, mesure la vitesse des données entre votre navigateur et l’appareil : d’abord en direct, puis par Procy,
dans les deux sens, quelques secondes à chaque fois. Vous voyez ainsi quelle voie est la plus rapide depuis l’endroit où vous êtes. Au
plus 50 Mo dans chaque sens passent par Procy et comptent comme trafic. Votre propre réseau compte aussi : à la maison, le résultat
n’est pas le même qu’au bureau.

Avec `procy`, `procy --path direct forward DEVICE PORT` fait le même essai depuis votre ordinateur, et `procy direct check DEVICE`
affiche la vérification.

### Si cela ne fonctionne pas {#if-it-doesnt-work}

| Ce que vous voyez | Raison probable |
| --- | --- |
| Cela fonctionne dans le réseau du site, mais pas depuis l’extérieur | Un routeur strict ou l’UDP bloqué. [Redirigez un port](#forward-a-port) |
| Le port redirigé n’est pas joignable | Le pare-feu de l’appareil lui-même, un port ou une adresse extérieurs incorrects, ou une règle de sortie manquante |
| Cela ne fonctionne que depuis certains endroits | L’autre réseau bloque l’UDP, par exemple dans un hôtel ou un réseau d’entreprise strict |
| Un tunnel entre appareils indique « Pour l’instant par le serveur Procy » | Pas de voie directe pour le moment. Un nouvel essai a lieu au bout de 2 minutes |

Un scanner de ports ne peut pas vérifier le port redirigé, car il ne répond pas. Pour voir si des paquets arrivent, exécutez
ceci sur un appareil Linux et envoyez quelque chose depuis **l’extérieur** du réseau :

```sh
sudo tcpdump -n -i any udp port 7651          # sur l'appareil
echo test | nc -u -w1 203.0.113.10 7651       # à l'extérieur
```

Le paquet doit apparaître sur l’appareil. Il n’y a pas de réponse, et c’est normal.

## Ce que vous voyez dans Procy {#what-you-see-in-procy}

- La page **Tunnels** liste les tunnels depuis des pages web avec les autres. Sa **Carte** représente les connexions directes par
  un trait droit entre les deux extrémités.
- L’[activité des tunnels](/docs/remote-access/tunnel-activity/) indique **Direct** pour chaque connexion d’un tunnel entre
  appareils et de `procy` qui est passée en direct. Les deux extrémités en signalent les octets, qui ne comptent pas comme trafic
  de votre organisation. Les connexions depuis des pages web n’y figurent pas ; la page du tunnel indique combien de navigateurs
  sont connectés en direct.

## Quelle vitesse attendre {#how-fast-it-is}

La connexion directe prend le chemin le plus court, et c’est ce qui décide quand elle est plus rapide :

- **Les deux extrémités dans un même réseau : en direct, de loin.** Les données qui passent par Procy sortent du réseau par la ligne
  internet et y reviennent. Sur un site avec 30 Mbit/s en envoi, cela fait au plus environ 4 Mo/s, quelles que soient les capacités du
  réseau interne. En direct, le même fichier va à la vitesse du réseau interne : plus de 100 Mo/s depuis un navigateur dans un réseau à
  1 ou 2,5 Gbit/s, sur un ordinateur assez rapide.
- **Vous êtes ailleurs : à peu près pareil** quand l’envoi du site est la partie la plus lente, car les deux voies en ont besoin.
- **Lignes longues ou imparfaites : en général en direct.** La vitesse baisse moins quand des paquets se perdent, voir le tableau.
- **Deux extrémités avec des lignes rapides, éloignées, sans paquet perdu :** le passage par Procy peut être un peu plus rapide, car son
  serveur est sur le chemin et répond plus tôt.

Les données directes ne ressortent pas non plus du cloud. Elles ne sont donc pas du trafic de votre organisation, et les gros fichiers
ne coûtent aucun transfert de données sortant du cloud (egress).

Mesuré en laboratoire, une connexion avec la version 0.53 et un serveur à mi-chemin entre les extrémités, en Mo/s **en direct / par
Procy** :

| Ligne | Aller-retour | Aucun paquet perdu | 1 sur 10 000 perdu | 1 sur 1 000 perdu |
| --- | --- | --- | --- | --- |
| 100 Mbit/s | < 1 ms | 11 / 12 | 11 / 12 | 11 / 12 |
| 100 Mbit/s | 30 ms | 11 / 12 | 11 / 11 | **11** / 3 |
| 100 Mbit/s | 80 ms | 11 / 11 | **11** / 9 | **10** / 1 |
| 1 Gbit/s | 30 ms | 23 / 25 | **36** / 14 | **23** / 4 |
| 1 Gbit/s | 80 ms | **22** / 14 | **25** / 6 | **16** / 1 |

- **Vos lignes sont différentes.** Utilisez le [test de débit](#check-and-test) sur la page de l’appareil, ou copiez un gros fichier
  avec `procy --path direct` et avec `procy --path relay`.
- **Dans les réseaux très rapides, ce sont les ordinateurs qui limitent**, car un programme chiffre chaque paquet. Une connexion de
  `procy` ou entre deux appareils a atteint environ 60 Mo/s ; les navigateurs en utilisent plusieurs à la fois et ont atteint environ
  150 Mo/s.
- **La version 0.52 était bien plus lente** en direct sur une longue distance. Mettez à jour le client Procy de l’appareil, et `procy`.
- **L’établissement de la connexion** prend jusqu’à une seconde environ de plus que par le serveur.

## Sur votre propre serveur {#on-your-own-server}

Le serveur 0.52.0 prend en charge les connexions directes. Pour des appareils et des personnes qui ne sont pas dans un même
réseau, il a besoin de serveurs STUN dans `rportd.conf` :

```toml
[direct]
  stun_listen = "0.0.0.0:3478"
  stun_servers = ["stun1.example.com:3478", "stun2.example.com:3478"]
```

- `stun_listen` fait de ce serveur un serveur STUN sur cette adresse UDP. Ouvrez le port dans son pare-feu. STUN indique à un
  ordinateur sa propre adresse extérieure, et rien d’autre ; il ne transporte aucune donnée.
- `stun_servers` sont ceux qu’interrogent les appareils, les navigateurs et `procy` : en général le nom de ce serveur lui-même.
  Indiquez-en deux avec des adresses IP différentes si vous le pouvez, sinon Procy ne peut pas savoir à quel point le routeur
  d’un appareil est strict. D’autres serveurs STUN fonctionnent aussi.

Dans un cluster, `stun_servers` doit être identique sur chaque nœud. Voir aussi
[mise à niveau vers la 0.52](/docs/self-hosting/postgres/#upgrading-to-052).

## Pour les développeurs {#for-developers}

L’application signe les jetons, et ses pages utilisent un petit module JavaScript sans dépendances. Le module, le format des
jetons, le protocole et la façon dont une application demande à être approuvée et configure ses tunnels sont décrits
[avec le code source](https://github.com/pohcee/procy-server/blob/main/share/direct/PROTOCOL.md).

**L’application décide avec le jeton** si les données peuvent passer par Procy : avec le claim `"path": "direct_first"`, elles le
peuvent quand il n’y a pas de voie directe, et sans lui, elles vont uniquement en direct. La page ne fait rien d’autre pour cela.
`client.way` indique la voie utilisée.

**Testez avant de vous y fier.** `test()` dans le module détermine depuis le navigateur d’une personne si une connexion directe
peut être établie, afin que l’application puisse utiliser une autre voie si ce n’est pas le cas. Il a besoin d’un jeton signé,
comme une connexion, et n’ouvre pas de flux vers le programme. Il répond par du JSON comme

```json
{"ok": false, "reason": "no_direct_connection", "detail": "device_udp", "message": "…", "ms": 10480}
```

| `reason` | Signification |
| --- | --- |
| `no_direct_connection` | Les réseaux ne le permettent pas ; `detail` en dit plus, voir ci-dessous |
| `offline` | L’appareil n’est pas connecté à Procy |
| `not_set_up` | L’appareil n’a pas de tunnel depuis des pages web, ou il est désactivé |
| `update_needed` | Le client Procy de l’appareil est trop ancien |
| `refused_by_device` | Le `rport.conf` de l’appareil lui-même ne le permet pas |
| `unavailable` | Les connexions directes ne fonctionnent pas sur l’appareil ; sa page dans Procy indique pourquoi |
| `refused` | Le jeton n’est pas valable |
| `relay_only` | Le tunnel est réglé pour passer uniquement par le serveur Procy |
| `wrong_device` | La réponse est venue d’un autre appareil que celui qu’attendait l’application |
| `busy`, `rate_limited` | Trop de connexions ou de tentatives. Réessayez plus tard |
| `unsupported` | Le navigateur ne peut pas établir de connexions directes, ou ses réglages les désactivent |
| `signaling` | Le serveur de Procy n’a pas pu être joint, ou la page ne fait pas partie de celles de l’organisation : le navigateur cache à une telle page le refus du serveur |

Avec `no_direct_connection`, `detail` indique ce qui bloque probablement, dans la mesure où on peut le savoir : l’UDP est bloqué
du côté du navigateur (`browser_udp`), du côté de l’appareil (`device_udp`) ou des deux (`both_udp`), ou les routeurs sont trop
stricts (`no_path`).

**Depuis le serveur de votre application**, l’[API](https://procy.sh/docs/api/) donne accès à la vérification d’un appareil. Elle demande un
utilisateur ou un jeton d’API avec l’autorisation **tunnels** :

```sh
curl -s -u "$CREDS" https://procy.sh/api/v1/clients/DEVICE_ID/direct/check           # la dernière, immédiatement
curl -s -u "$CREDS" -X POST https://procy.sh/api/v1/clients/DEVICE_ID/direct/check   # vérifier maintenant
```

La réponse contient `result` (`ready`, `depends`, `unavailable` ou `unknown`), `reason` et `checked_at`. `unavailable` signifie
qu’aucun navigateur ne pourrait passer, et `unknown` que la vérification elle-même a échoué. Les administrateurs règlent les
tunnels avec `PUT /clients/{client_id}/direct`, et les clés et les pages de l’organisation avec `PUT /organization/direct`.
