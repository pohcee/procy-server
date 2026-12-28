---
title: "Organisations : Procy multi-locataire auto-hébergé"
weight: 70
slug: multi-tenancy
source_hash: 9fa2627356a39c75def357ac2b9c26cdcd92dbe91041f7eff08c0301ebce8861
---
{{< toc >}}

Servez plusieurs clients ou équipes distincts (des organisations) à partir d’une seule installation de Procy
auto-hébergée. Sur [procy.sh](https://procy.sh), chaque compte appartient déjà à une organisation, et [organisations et
membres](/docs/hosted/organizations/) explique comment gérer la vôtre ; cette page s’adresse à celles et ceux qui font
tourner un tel serveur eux-mêmes.

Il existe deux façons de faire :

* **Des organisations sur Postgres.** Un serveur (ou un [cluster](/docs/self-hosting/postgres/#run-several-nodes)) sur
  Postgres sert de nombreuses organisations derrière une URL pour l’interface et une autre pour les appareils. Les
  opérateurs de la plateforme créent et suspendent les organisations ; les administrateurs de chaque organisation gèrent
  leurs propres utilisateurs et appareils. C’est ce que fait tourner procy.sh.
* **Des instances séparées.** Plusieurs processus `rportd` isolés sur un même hôte, chacun avec sa propre configuration,
  son propre répertoire de données et ses propres ports. Simple, et fonctionne sur SQLite, mais rien n’est partagé :
  chaque instance a sa propre URL, ses propres utilisateurs et sa propre empreinte.

## Instances séparées {#separate-instances}

Enregistrez ce modèle systemd sous `/etc/systemd/system/rportd@.service` (le `@` est important) :

```text
[Unit]
Description=Procy server instance %i
ConditionFileIsExecutable=/usr/local/bin/rportd

[Service]
ExecStart=/usr/local/bin/rportd -c /etc/rport/instances/rportd.%i.conf
LimitNOFILE=1048576
User=rport
Restart=always
RestartSec=120

[Install]
WantedBy=multi-user.target
```

Placez un fichier de configuration par instance dans `/etc/rport/instances/`, chacun avec son propre `data_dir`, son
fichier journal, son écouteur de clients et ses ports d’API. Démarrez une instance avec `systemctl enable --now
rportd@<name>`.

## Organisations sur Postgres {#organizations-on-postgres}

Mettez d’abord en place le [stockage Postgres](/docs/self-hosting/postgres/). Sur SQLite, rien de tout cela n’existe.

Chaque organisation est un locataire : ses utilisateurs, appareils, tâches, coffre-fort et journal d’audit sont séparés
par le serveur et par la sécurité au niveau des lignes (row-level security) de Postgres. Les appareils de toutes les
organisations se connectent au même écouteur de clients. Les ID d’authentification client sont uniques sur le serveur ;
l’ID avec lequel un appareil se connecte indique donc au serveur son organisation ; créer des identifiants dont l’ID est
utilisé par une autre organisation échoue (HTTP 409).

### Opérateurs de la plateforme {#platform-operators}

Les opérateurs de la plateforme gèrent les organisations. Ce sont les administrateurs de l’organisation réservée
`_system`, que crée `rportd migrate`. Dans `_system`, ils ne voient que leur propre compte, les opérateurs, le journal
d’audit de `_system` et la console d’exploitation ; ils ne peuvent pas voir les appareils ni les données d’autres
organisations, sauf s’ils en rejoignent une, ce dont ses administrateurs sont informés (voir [Opérateurs qui rejoignent
une organisation](#operators-joining-an-organization)). Aucun appareil ne peut appartenir à `_system`.

Les opérateurs se connectent uniquement par authentification unique ; activez donc d’abord [Se connecter avec Google ou
Microsoft](/docs/self-hosting/oidc/). Ajoutez ensuite le premier opérateur par l’adresse e-mail de son compte chez un
fournisseur qui autorise les opérateurs (`operators = true`). Un opérateur qui se connecte par un fournisseur avec
`operators = false` est refusé avec `operator_provider` : définissez `operators = true` sur ce fournisseur et redémarrez
le serveur.

```shell
rportd org add-admin _system ops@example.com -c /etc/rport/rportd.conf
```

Avec `[oidc]` activé, l’opérateur n’obtient aucun mot de passe. Il ouvre l’interface, choisit le bouton de ce
fournisseur (comme **Se connecter avec Google** ou **Se connecter avec Microsoft**), et trouve la **Console
d’exploitation** : une vue d’ensemble, les organisations avec leurs membres, appareils, utilisation et activité, les
inscriptions et invitations en attente, les suppressions, l’utilisation et la facturation de la plateforme, les serveurs
d’un cluster, et le journal d’audit des opérateurs.

**Servers** liste les nœuds d’un [cluster](/docs/self-hosting/postgres/#run-several-nodes) qui détiennent des connexions
d’appareils : l’état de chaque nœud d’après son signal de vie (*live* jusqu’à une minute, *stale* jusqu’à un jour,
*gone* au-delà, toujours listé en bas), sa version, son rôle, les appareils en ligne et leurs organisations, les
connexions et déconnexions des dernières 24 heures, et son trafic du jour et sur la période. La page d’un nœud ajoute un
graphique quotidien, les organisations présentes, ses appareils et ses connexions récentes. Le trafic est compté par
nœud lorsque la [mesure de l’utilisation](/docs/self-hosting/payment-provider/) est activée, à partir de la version qui
a ajouté cette vue ; le trafic plus ancien n’est attribué à aucun nœud. Un nœud sur une version plus ancienne n’affiche
ni version ni rôle tant qu’il n’est pas mis à niveau.

Le trafic sortant, ici et dans la colonne **Out** de la vue d’ensemble, correspond aux octets des tunnels vers les
utilisateurs plus les octets de l’API, sans les octets qui se terminaient au serveur et repartaient comme octets d’API
(terminaux, bureaux et lecteurs sur le site web, `procy connect`) : ceux-ci ne comptent qu’une fois. Les serveurs en
version 0.37 et antérieure ne mesurent pas cette part ; les jours précédant la mise à niveau, ainsi que le trafic des
nœuds 0.37 dans un cluster mixte, la comptent donc encore deux fois ; les chiffres déjà affichés pour ces jours ne
changent pas.

**Platform usage** liste l’utilisation de chaque organisation pour un mois : transfert, trafic du site web et de l’API,
enregistrements stockés, et un coût estimé aux tarifs de `[metering]`, avec vos coûts mensuels fixes à part. La page
permet d’essayer d’autres tarifs et d’exporter les chiffres au format CSV. Voir [estimations de coûts pour les
opérateurs](/docs/self-hosting/payment-provider/#cost-estimates-for-operators) : elles sont réservées aux opérateurs.

### Gérer les organisations {#manage-organizations}

Depuis la ligne de commande (`--dsn` est le propriétaire du schéma ou le rôle de l’application ; par défaut `[storage] dsn`) :

```shell
rportd org add acme "Acme Corp" --device-limit 50 -c /etc/rport/rportd.conf
rportd org add-admin acme alice@example.com -c /etc/rport/rportd.conf
rportd org list -c /etc/rport/rportd.conf                     # --json pour du JSON
rportd org set-limit acme 100 -c /etc/rport/rportd.conf       # ou "unlimited"
rportd org suspend acme -c /etc/rport/rportd.conf
rportd org activate acme -c /etc/rport/rportd.conf
rportd org remove-admin acme alice@example.com -c /etc/rport/rportd.conf
```

* `add-admin` ajoute un identifiant de connexion au groupe Administrateurs de l’organisation. Un nouvel identifiant
  reçoit un mot de passe généré, affiché une seule fois, qui doit être changé à la première connexion, sauf s’il doit
  utiliser l’authentification unique (opérateurs, et organisations qui exigent l’authentification unique) : il n’en
  reçoit alors aucun. Un identifiant qui a déjà un compte est invité, et devient administrateur lorsqu’il accepte.
* `add-admin --reason "…"` donne un motif (une ligne, 500 caractères au plus) que les administrateurs de l’organisation
  voient dans l’e-mail correspondant (voir [Opérateurs qui rejoignent une
  organisation](#operators-joining-an-organization)).
* `remove-admin` supprime l’appartenance, avec ses sessions et ses jetons d’API dans cette organisation, ainsi que le
  compte lorsqu’il s’agissait de sa dernière organisation. Le dernier administrateur reste, sauf si vous ajoutez
  `--force`. L’administrateur retiré et ceux qui restent en sont informés par e-mail (voir [Opérateurs qui rejoignent
  une organisation](#operators-joining-an-organization)).
* Avec l’organisation `_system`, `add-admin` et `remove-admin` ajoutent et retirent des opérateurs : chaque opérateur en
  est informé par e-mail (voir [Les opérateurs sont informés des nouveaux
  opérateurs](#the-operators-are-told-of-new-operators)).
* `suspend` s’applique à la requête suivante : les utilisateurs de l’organisation ne peuvent plus se connecter, leurs
  sessions et jetons d’API cessent de fonctionner, et ses appareils sont refusés lorsqu’ils se connectent (ceux qui sont
  connectés le restent jusqu’à leur reconnexion). `activate` annule cela.

Les mêmes actions se trouvent dans la console d’exploitation et dans l’API des opérateurs sous `/api/v1/operator` (tag
*Operator* dans la [référence de l’API](/docs/api/)). Seuls les opérateurs peuvent l’utiliser : les autres organisations
reçoivent 404, les autres utilisateurs de `_system` 403. Chaque modification, par l’API ou la ligne de commande, est
écrite dans le journal d’audit de `_system`.

Les vues de la console sont **limitées aux métadonnées** : décomptes, utilisation, noms, versions et systèmes
d’exploitation des appareils, applications, actions, utilisateurs et adresses du journal d’audit. Jamais le contenu des
appareils, la sortie des commandes, les fichiers, les valeurs du coffre-fort, les adresses ou tags des appareils, ni les
corps des requêtes et réponses du journal d’audit.

### Opérateurs qui rejoignent une organisation {#operators-joining-an-organization}

Un opérateur qui a besoin de voir plus que les métadonnées se rend lui-même (ou rend un autre opérateur) membre de
l’organisation, généralement administrateur : dans la console, avec `POST /api/v1/operator/organizations/{id}/admins`,
ou avec `rportd org add-admin`. Un opérateur qui s’ajoute lui-même rejoint l’organisation immédiatement ; tout autre
compte existant est invité et la rejoint lorsqu’il accepte. En tant qu’administrateur, il voit alors tout dans
l’organisation.

Les administrateurs de l’organisation sont informés de chaque moyen par lequel un opérateur obtient l’accès aux données ou aux appareils de l’organisation :

* **Quand :**
  * un opérateur rejoint l’organisation (immédiatement, ou en acceptant une invitation, y compris une invitation envoyée
    par un administrateur de l’organisation), un opérateur qui en est membre obtient d’autres groupes, ou un membre de
    l’organisation devient opérateur (rejoint `_system`). Ici, tout membre de `_system` compte comme opérateur ;
  * l’API des opérateurs ou `rportd org add-admin` ajoute **n’importe quel** identifiant, opérateur ou non (un nouveau
    compte, ou un compte existant), ou en invite un : au moment où l’invitation est faite, puis de nouveau lorsqu’elle
    est acceptée. La création d’une nouvelle organisation et de son premier administrateur n’est signalée à personne (il
    n’y a personne avant lui), mais tout ajout ultérieur est signalé aux administrateurs déjà présents ;
  * un opérateur déplace un appareil hors de l’organisation (`POST
    /api/v1/operator/organizations/{id}/clients/{client_id}/move`, avec un `reason` facultatif) : l’e-mail nomme
    l’appareil et l’organisation dans laquelle il est parti. L’organisation de destination reçoit aussi un e-mail, qui
    nomme l’appareil mais pas sa provenance (« une autre organisation ») ;
  * un opérateur télécharge l’export de l’organisation (`GET /api/v1/operator/organizations/{id}/export`, avec un
    `?reason=` facultatif) : l’avis est écrit avant que l’export ne soit remis, et sans avis il n’y a pas d’export (ni
    d’entrée d’audit correspondante). Les mots de passe des comptes et les identifiants stockés sont exclus d’un export,
    mais les scripts et paramètres peuvent contenir des secrets que quelqu’un y a saisis ;
  * `rportd org remove-admin` retire un membre : le membre retiré et les administrateurs restants reçoivent un e-mail (voir [Administrateurs écartés par un opérateur](#administrators-an-operator-pushed-out)) ;
  * un opérateur qui est membre modifie les membres sur le site web ou avec l’API de l’organisation (une session
    basculée dans celle-ci, ou l’un de ses jetons d’API) : l’ajout, l’invitation, le changement de groupes et le retrait
    de membres comptent comme ceux de l’API des opérateurs. Retirer **Administrateurs** à quelqu’un lui envoie aussi un
    e-mail. Un opérateur qui quitte l’organisation ne le signale à personne (il renonce à l’accès), et l’opérateur qui
    effectue une modification n’en reçoit pas d’e-mail. Un opérateur qui est aussi un administrateur ordinaire de sa
    propre organisation peut faire tout cela comme avant : c’est signalé, pas refusé. Tant que le serveur ne peut pas
    vérifier si l’utilisateur connecté est un opérateur (la base de données ne répond pas), il refuse ces modifications
    de membres (`POST /users`, `PUT` et `DELETE /users/{id}`, `POST /organization/members`, `PUT` et `DELETE
    /user-groups/{name}`, et les modifications de connexion ci-dessous) plutôt que de les effectuer sans les signaler ;
  * un opérateur qui est membre modifie la manière dont **un autre** membre se connecte : renomme son identifiant (`PUT
    /users/{id}`), définit un nouveau mot de passe, un second facteur ou la destination de ses codes (`PUT
    /users/{id}`), change sa méthode de connexion, supprime son second facteur (`DELETE /users/{id}/totp-secret`),
    dissocie sa connexion Google, Microsoft ou autre (`DELETE /users/{id}/oidc-identity`), crée, prolonge ou révoque le
    jeton d’API d’un compte de service (`/users/{id}/tokens`), ou supprime sa clé SSH (`DELETE
    /users/{id}/ssh-keys/{key_id}`). Le membre reçoit un e-mail avec les administrateurs ; un membre renommé à
    l’ancienne et à la nouvelle adresse. L’e-mail et l’entrée d’audit indiquent ce qui a changé (`login`, `password`,
    `second_factor`, `second_factor_address`, `sign_in_method`, `identity`, `token`, `ssh_key`), jamais le mot de passe,
    le jeton, la clé ou le code eux-mêmes. Après plusieurs renommages, l’e-mail va à la première adresse, pas à celles
    intermédiaires (elles peuvent appartenir à l’opérateur, ou à un inconnu dont l’adresse a été mal saisie). Les
    modifications du propre compte de l’opérateur ne sont signalées à personne. Marquer un mot de passe comme expiré et
    mettre fin aux sessions de quelqu’un (`DELETE /users/{id}/sessions`) ne sont pas signalés : cela ne donne d’accès à
    personne.
* **E-mail :** à chaque administrateur que l’organisation avait avant la modification, à l’exception de l’identifiant
  concerné lui-même (pour un retrait ou une modification de connexion : et au membre), dont l’identifiant est une
  adresse e-mail : qui, quand, avec quels groupes (ou quel appareil vers où), qui l’a ajouté, le motif s’il en a été
  donné un, ce que cela lui permet de voir, et des liens vers la liste des membres et le journal d’audit. Les liens
  utilisent `[signup] public_url`, ou à défaut `[api] base_url` ; sans l’un ni l’autre, l’e-mail nomme les pages à la
  place. Il est envoyé par `[smtp]` et apparaît dans le journal des notifications de l’organisation. Les avis d’une même
  modification (la suppression d’un groupe comptant de nombreux membres, par exemple) partent en un seul e-mail par
  destinataire, qui les liste tous.
* **Journal d’audit :** une entrée `organization.operator_access` (`join`, `add`, `invite`, `update`, `operator`,
  `export`, `remove` ou `sign_in`) dans le journal d’audit propre à l’organisation, au nom de la personne qui a effectué
  la modification (l’opérateur, ou l’identifiant qui a accepté une invitation), avec les groupes, le motif, qui l’a
  invité et à qui l’e-mail est destiné. Elle est écrite avant le départ de l’e-mail et n’indique pas s’il est arrivé ;
  le journal des notifications, si. Un déplacement a ses propres entrées (`client.move`) dans les deux organisations.
* **Liste des membres :** `GET /api/v1/users` marque un membre qui est opérateur avec `"operator": true` et un membre
  ajouté par l’API des opérateurs avec `"added_by_operator": true` ; l’interface affiche **Opérateur de la plateforme**
  ou **Ajouté par un opérateur**. `"operator_notice": true` indique qu’un avis concernant le membre a été envoyé aux
  autres administrateurs dotés d’une adresse e-mail ; l’interface indique que les administrateurs ne reçoivent un e-mail
  que dans ce cas (pas pour le premier administrateur d’une nouvelle organisation, ni pour les membres antérieurs à
  l’arrivée de ces avis sur le serveur). Seuls les membres propres à l’organisation sont marqués ; aucune liste
  d’opérateurs n’est affichée. Si les marques ne peuvent pas être lues, la liste est fournie sans elles.

L’avis est écrit par la base de données dans la même transaction que la modification ; chaque voie d’accès (API,
console, ligne de commande, invitations, changements de groupe, déplacements, retraits) en produit donc un (un export
l’écrit avant d’être remis), et un opérateur qui repart ne l’annule pas. Le fait que la modification provienne de l’API
des opérateurs n’est connu que par sa transaction, jamais par ce qu’indique un identifiant ou une invitation (les
invitations antérieures à la mise à niveau dont l’auteur indique `operator:…` comptent comme provenant de l’API des
opérateurs). Chaque nœud d’API envoie les avis dus toutes les quelques secondes ; un avis produit alors qu’aucun nœud ne
tourne, ou perdu lors d’un redémarrage, est envoyé dès qu’un nœud tourne. L’e-mail part **au moins une fois** : un nœud
qui s’arrête entre sa remise à `[smtp]` et l’enregistrement de celle-ci peut le faire partir de nouveau. Un échec que le
serveur de messagerie a certainement refusé (pas de connexion, refus temporaire) est retenté, jusqu’à 6 envois sur
environ 9 heures, en comptant les envois perdus ; tout autre échec est immédiatement consigné comme échoué, car un
nouvel envoi pourrait le distribuer deux fois. Lorsque l’entrée du journal d’audit ne peut pas être écrite ou que le
journal des notifications ne peut pas être lu, cela compte aussi comme un essai, avec une erreur dans le journal du
serveur ; chaque avis finit donc par aboutir. La modification n’attend jamais l’e-mail, et rien ne permet de désactiver
l’e-mail.

Sans `[smtp]` utilisable, personne ne reçoit d’e-mail : le serveur le consigne au démarrage et pour chaque avis, et la
réponse donnée à l’opérateur l’indique (`access_notice.email` = `no_mail`). Une organisation sans autre administrateur
doté d’un identifiant e-mail ne reçoit que l’entrée du journal d’audit (`no_recipients`). Les serveurs autonomes n’ont
pas d’opérateurs, ni rien de tout cela.

#### Administrateurs écartés par un opérateur {#administrators-an-operator-pushed-out}

Un opérateur pourrait retirer, rétrograder ou renommer les administrateurs avant de faire autre chose, afin que personne
susceptible de s’y opposer n’en soit informé. C’est pourquoi les administrateurs qu’un opérateur a retirés, à qui il a
retiré **Administrateurs**, ou qu’il a renommés au cours des 30 derniers jours (un administrateur renommé à l’adresse
qu’il avait avant le premier renommage ; un administrateur rétrogradé puis renommé compte aussi) continuent de recevoir
les avis de l’organisation tant qu’il ne reste aucun **administrateur indépendant**. Un administrateur indépendant est
un administrateur actuel doté d’un identifiant e-mail, qui n’est pas opérateur, qu’aucun opérateur n’a jamais ajouté ni
renommé, et qui était déjà administrateur lorsque le premier de ces administrateurs a été écarté.

Tant qu’il reste un administrateur indépendant, ceux qui ont été écartés ne sont pas informés de la suite : une
organisation peut demander à un opérateur de retirer un ancien employé, qui ne doit pas continuer à recevoir ses
e-mails. L’e-mail concernant leur propre retrait, rétrogradation ou renommage leur est tout de même envoyé.

Ce que fait une personne connectée sous un autre compte ajouté par un opérateur (un compte administrateur détenu par
l’opérateur, par exemple) n’est pas traité comme une modification de l’opérateur : seul le propre compte de l’opérateur
l’est. L’ajout de ce compte est signalé, et la liste des membres le marque **Ajouté par un opérateur**.

**Pendant une mise à niveau.** Tant que tous les nœuds n’exécutent pas cette version, les opérateurs ne doivent ni
déplacer d’appareils, ni télécharger d’exports, ni ajouter ou retirer d’administrateurs : un nœud sur une version plus
ancienne qui reçoit une telle requête n’écrit aucun avis de déplacement ou d’export et ne marque pas la modification
comme provenant de l’API des opérateurs ; elle n’est donc pas signalée. Les arrivées d’opérateurs sont signalées quel
que soit le nœud qui les traite (la base de données écrit ces avis).

**Avis longtemps retenus.** Les nœuds sur une version sans cette fonction n’envoient pas d’avis (la base de données les
écrit quand même). Après un retour à une version antérieure suivi d’une nouvelle mise à niveau, ou si tous les nœuds ont
été arrêtés longtemps, les avis datant de plus de 7 jours au moment où un nœud les traite pour la première fois
reçoivent chacun leur entrée dans le journal d’audit, mais partent sous la forme d’un seul e-mail récapitulatif par
organisation au lieu d’un par avis, à destination des administrateurs du moment (et des membres dont ces avis indiquent
le retrait).

**Ce que cela ne couvre pas.** Une modification de ce qu’un groupe existant peut faire (`PUT /user-groups/{name}` : ses
autorisations et ses restrictions de tunnels ou de commandes) n’est pas signalée, même lorsqu’un opérateur l’élargit ;
elle figure dans le journal d’audit sous `auth.user.group` `update`. Les paramètres de connexion de toute l’organisation
(`PUT /organization/sign-in`), les identifiants d’appareil (`/clients-auth`) et les invitations retirées ne sont pas
signalés non plus. Une modification de connexion effectuée en plusieurs transactions (comme la suppression des clés SSH
sans phrase secrète avant la dissociation d’une identité) peut donner lieu à plusieurs e-mails.

Les personnes qui gèrent les serveurs ou la base de données peuvent contourner ce mécanisme : elles peuvent modifier
directement la base de données, exécuter des commandes `rportd` qui y écrivent (`rportd user`, `rportd tenant`), ou
modifier le code. Les avis informent une organisation de ce qui se passe par l’intermédiaire du produit, pas de ce que
fait une personne disposant de cet accès.

### Les opérateurs sont informés des nouveaux opérateurs {#the-operators-are-told-of-new-operators}

Chaque opérateur de la plateforme reçoit un e-mail lorsqu’un opérateur est ajouté, invité, renommé ou retiré, de quelque
manière que ce soit : **Add operator** et **Remove operator** dans la console, l’API des opérateurs (`POST
/api/v1/operator/organizations/_system/admins`, `DELETE /api/v1/operator/organizations/_system/admins/{username}`),
l’API des utilisateurs au sein de `_system`, l’acceptation d’une invitation, et la ligne de commande (`rportd org
add-admin` / `remove-admin _system`, `rportd user --tenant _system`). Donner le groupe **Administrateurs** à un membre
de `_system`, ou le lui retirer, compte aussi : seuls les administrateurs de `_system` sont opérateurs. Rien ne permet
de le désactiver.

* **Qui reçoit l’e-mail :** chaque opérateur sauf celui qui a effectué la modification ; l’opérateur retiré également.
  Une modification depuis la ligne de commande est envoyée à tous les opérateurs, puisqu’elle n’est le fait d’aucun
  d’eux. Le premier opérateur n’est signalé à personne.
* **Un renommage** (l’API des utilisateurs au sein de `_system`, `PUT /users/{id}` avec un nouveau `username`) est
  envoyé aux autres opérateurs et aux deux adresses, l’ancienne et la nouvelle. Le compte conserve ses pouvoirs
  d’opérateur sous le nouvel identifiant, mais pas son lien avec un compte Google ou Microsoft : la personne qui détient
  la nouvelle adresse lie le sien lors de sa première connexion, et le compte de l’ancien titulaire ne permet plus de se
  connecter. Un mot de passe du compte reste attaché à celui-ci. Renommé puis renommé à l’identique dans une même
  requête : aucun e-mail n’est envoyé.
* **Une inscription qui prend le contrôle du compte d’un opérateur.** Un compte dont personne n’a prouvé être le
  titulaire (un opérateur ou la ligne de commande l’a créé, et son titulaire ne s’est jamais connecté avec Google ou
  Microsoft ni n’a confirmé l’adresse) peut être repris par quiconque s’inscrit avec son adresse. L’appartenance d’un
  opérateur devient alors une invitation qu’il peut accepter, et les opérateurs en sont informés par e-mail. Le compte
  du dernier opérateur n’est jamais repris : l’inscription se voit indiquer que l’adresse a déjà un compte.
* **Pas par une importation :** `rportd postgres import --tenant _system` est refusé ; ajoutez les opérateurs avec `rportd org add-admin _system`.
* **Ce que dit l’e-mail :** qui, qui l’a fait (l’opérateur, ou « la ligne de commande du serveur » avec l’utilisateur
  système qui l’a exécutée), quand, le motif s’il en a été donné un, ce qu’un opérateur peut faire (pour un renommage :
  aussi l’ancien identifiant), et comment l’annuler, avec un lien vers la page **Operators** (`[signup] public_url`,
  sinon `[api] base_url`). Une invitation fait l’objet d’un e-mail lors de sa création et d’un autre lors de son
  acceptation ; son renvoi ou sa révocation, non.
* **Journal d’audit :** une entrée `organization.operator_access` (`add`, `invite`, `sign_in` pour un renommage, ou
  `remove`) dans le journal d’audit de `_system`, avec le destinataire de l’e-mail, en plus de l’entrée propre à l’API
  des opérateurs.

Cela fonctionne comme les avis aux administrateurs d’une organisation : la base de données écrit l’avis dans la
transaction de la modification, les nœuds d’API l’envoient au moins une fois par `[smtp]` (visible dans le journal des
notifications de `_system`), et sans `[smtp]` utilisable personne ne reçoit d’e-mail (le serveur le consigne, et les
boîtes de dialogue de la console n’indiquent pas que les opérateurs sont informés par e-mail). Les serveurs qui envoient
ces e-mails aux opérateurs annoncent la capacité `operator_change_emails`.

**Pendant une mise à niveau.** Les nœuds en version 0.37 qui côtoient cette version n’envoient pas ces e-mails ; les
nœuds de cette version les envoient, y compris pour les modifications effectuées par un nœud 0.37. Une modification dans
l’API des utilisateurs de `_system` sur un nœud 0.37 n’indique pas quel opérateur l’a effectuée : l’e-mail le précise et
part à tous les autres opérateurs. Lorsque seuls des nœuds 0.37 tournent, les avis attendent (et partent au bout de 7
jours sous forme d’un récapitulatif).

### Limites d’appareils {#device-limits}

La limite d’appareils d’une organisation est le nombre maximal d’appareils qu’elle peut avoir (illimité si elle n’est
pas définie). Elle compte les appareils connectés ou qui l’ont été dans le délai `keep_disconnected_clients`, sur
l’ensemble des nœuds. La liste des appareils les affiche, ainsi que les appareils d’entrée et de sortie des tunnels
entre appareils hors ligne depuis plus longtemps, qui ne sont pas comptés. Un appareil que l’organisation possède déjà
se reconnecte toujours ; un nouvel appareil est refusé une fois la limite atteinte. L’appareil d’un tunnel resté hors
ligne plus longtemps que `keep_disconnected_clients` compte comme nouveau lorsqu’il se reconnecte : à la limite, il est
refusé, y compris un appareil de sortie de secours. L’appareil consigne `connection refused: the organization's limit of
10 clients is reached` et réessaie après son `max_retry_interval`, mais pas avant une minute. Avec les [forfaits de
facturation](/docs/self-hosting/payment-provider/), la limite suit le forfait de l’organisation.

### Ports publics {#public-ports}

Les administrateurs de chaque organisation choisissent si elle dispose de [ports
publics](/docs/hosted/organizations/#public-ports) : Désactivés, Avec une liste d’IP, ou Ouverts à tous. Les opérateurs
voient le choix de chaque organisation dans la console, mais ne peuvent pas le modifier. `[public_ports] max` dans
`rportd.conf` plafonne ce que les organisations peuvent choisir, et `new_organizations` est la valeur de départ d’une
organisation créée par `rportd org add`, l’inscription ou la console (`open` sauf si vous la modifiez). La mise à niveau
ne change rien : les organisations qui existaient auparavant conservent Ouverts à tous. Un `max` abaissé ferme, au
démarrage suivant, les tunnels qu’il n’autorise plus. Voir [ports
publics](/docs/self-hosting/fine-tuning-the-server/#public-ports).

### Fonctionnalités activées par les opérateurs {#operator-enabled-features}

Certaines fonctionnalités vous coûtent, à vous les opérateurs, pour chaque organisation : vous stockez leurs données dans
votre propre bucket. Vous les activez donc pour chaque organisation, et les organisations peuvent les demander.
Serveur 0.45.0 et ultérieur. Il y en a deux :

| Fonctionnalité | Ce que c’est | Dans l’API et `procy operator` |
| --- | --- | --- |
| **Stockage Procy** | le [stockage partagé](/docs/remote-access/shared-storage/) dans votre [bucket du stockage Procy](/docs/self-hosting/fine-tuning-the-server/#procy-storage), avec une limite de taille par organisation | `procy_storage`, `procy-storage` |
| **Enregistrements de bureau** | les [enregistrements des bureaux à distance](/docs/remote-access/session-recording/#remote-desktops), conservés dans votre stockage des enregistrements de bureau | `desktop_recordings`, `desktop-recordings` |

Seul un serveur avec des opérateurs de la plateforme (un serveur Postgres avec des administrateurs dans `_system`)
fonctionne ainsi. Un serveur autonome, ou sans opérateurs, a toutes les fonctionnalités activées et ne propose jamais de
les demander. Les organisations qui enregistraient des bureaux à distance quand le serveur a été mis à jour vers la 0.45
ont les enregistrements de bureau activés ; les autres les demandent. Les enregistrements de terminaux, et les
fonctionnalités qui ne vous coûtent pas par organisation, ne nécessitent aucun opérateur.

**Activer ou désactiver une fonctionnalité.** Dans la console des opérateurs, ouvrez l’onglet **Settings** de
l’organisation : **Operator-enabled features** a un interrupteur pour chacune et, pour le stockage Procy, le
**Size limit** avec **Save limit** (vide : le `procy_default_limit` du serveur) et l’utilisation de ce mois. Ou avec
[`procy operator`](/docs/api-and-cli/cli/#procy-operator) :

```shell
procy operator org show example-org
procy operator org set example-org procy-storage on --limit 50GB
procy operator org set example-org desktop-recordings off
```

Les administrateurs de l’organisation reçoivent un e-mail quand vous activez ou désactivez une fonctionnalité.
Désactiver le **Stockage Procy** coupe aussitôt son accès, et son dossier est supprimé au bout de 30 jours. Le réactiver
d’ici là conserve le dossier si le stockage partagé de l’organisation est toujours activé dans le stockage Procy ; un
dossier n’est jamais supprimé tant que l’organisation l’utilise. Modifier seulement la limite prend aussi effet
aussitôt : l’organisation est considérée comme pleine, ou ne l’est plus, et ses appareils sont prévenus. Une limite
vaut au moins 1 octet ; dans l’API (`limit_bytes`), une valeur inférieure est refusée avec 400 `invalid`. Si une
modification est enregistrée mais que son application échoue (500 `not_applied` dans l’API), elle reste enregistrée,
et les tâches horaires du stockage Procy l’appliquent. Désactiver les **Enregistrements de bureau** n’arrête pas
l’enregistrement des bureaux qui sont enregistrés maintenant. Les administrateurs de l’organisation peuvent désactiver cet enregistrement, mais pas le
modifier autrement.

**Demandes.** Là où une fonctionnalité est désactivée, les administrateurs de l’organisation voient **Activé par les
opérateurs de Procy** et **Le demander**, avec un message facultatif. Chaque demande est envoyée par e-mail aux
opérateurs, en anglais, et listée sous **Feature requests** dans la console et par `procy operator requests`. Une
organisation a au plus une demande ouverte par fonctionnalité, et peut la retirer. Activer la fonctionnalité l’approuve ;
**Decline** prend une réponse que les administrateurs reçoivent par e-mail :

```shell
procy operator requests
procy operator requests --decline REQUEST-ID --answer "Please use your own bucket for now."
```

Chaque modification et chaque demande figurent dans le journal d’audit de l’organisation et dans celui des opérateurs
(`organization.feature` et `operator.organization.feature`). L’utilisation reste mesurée par fonctionnalité, que vous la
facturiez ou non.

### Membres de plusieurs organisations {#members-of-several-organizations}

Un identifiant de connexion (normalement une adresse e-mail) correspond à un seul **compte**, avec un mot de passe, des
paramètres d’authentification à deux facteurs et des liens d’authentification unique (au plus un par fournisseur), et
peut être **membre** de plusieurs organisations, avec ses propres groupes d’utilisateurs dans chacune. Les
administrateurs d’une organisation sont les membres de son groupe Administrateurs.

* **Connexion.** Un membre de plusieurs organisations en choisit une après le mot de passe (ou l’authentification
  unique), avant tout code 2FA. L’interface affiche un sélecteur d’organisation ; changer d’organisation ne demande pas
  de nouveau code 2FA.
* **Invitation.** Un administrateur ajoute un membre sur la page **Utilisateurs** (API : `POST
  /api/v1/organization/members`). Un nouvel identifiant obtient immédiatement un compte. Un compte existant reçoit une
  invitation en attente, que son titulaire accepte ou refuse sur la page **Invitations**.
* **Retrait.** Retirer un membre met fin à ses sessions et jetons d’API dans cette organisation ; ses autres appartenances restent.
* **Propriété.** Pour un membre de plusieurs organisations, le mot de passe, les paramètres 2FA et l’identifiant de
  connexion appartiennent à son titulaire : un administrateur ne peut modifier que ses groupes.
* **Les jetons d’API** appartiennent à l’organisation dans laquelle ils ont été créés. L’authentification HTTP basique
  avec un mot de passe ne fonctionne que pour un identifiant appartenant à une seule organisation.

`GET /api/v1/status` indique `capabilities.organizations: true` sur les serveurs Postgres.

### Langues des e-mails {#languages-of-the-emails}

Les e-mails destinés aux clients sont en anglais, allemand, français, espagnol, portugais du Brésil, japonais ou
italien : inscription et confirmation d’adresse e-mail, codes de connexion, codes à deux facteurs, invitations, demandes
d’accès, avis de facturation, avis de suppression et avis sur ce qu’un opérateur de la plateforme a modifié dans une
organisation.

* **Un membre** les reçoit dans la langue choisie dans son profil (`language` dans ses préférences : `de`, `pt-BR`, ... ; `auto` ou aucune : celle de l’organisation).
* **La langue de l’organisation** est celle des membres qui n’en ont choisi aucune et des adresses qui ne sont celles
  d’aucun membre, comme l’adresse de facturation. Les administrateurs la définissent (API : `GET`/`PUT
  /api/v1/organization/language`, `{"language": "de"}`, `""` pour l’anglais ; consigné sous `organization.language`).
  Une inscription dans une autre langue en fait la langue de la nouvelle organisation. À défaut, l’anglais.
* **Une inscription** se fait dans la langue de la page d’inscription (ou du navigateur), y compris via Google ou Microsoft.
* Les e-mails à plusieurs destinataires partent une fois par langue.

Les e-mails destinés aux opérateurs de la plateforme, le journal d’audit, les journaux du serveur et les erreurs de
l’API restent en anglais. Un serveur sans Postgres n’a pas de langue d’organisation : les membres qui n’en ont choisi
aucune reçoivent l’anglais.

## Inscription en libre-service {#self-service-signup}

Avec `[signup]` activé, les visiteurs créent leur propre organisation et en deviennent le premier administrateur.
Désactivé par défaut ; Postgres uniquement. Le désactiver ferme l’inscription sans toucher aux organisations existantes.

```toml
[signup]
  enabled = true
  public_url = "https://procy.example.com"   # l’interface web vers laquelle pointent les liens des e-mails
  require_approval = true                    # retenir les inscriptions vérifiées pour un opérateur
  # notify_email = "support@example.com"     # reçoit « New signup waiting » quand une inscription attend son approbation
  captcha = "turnstile"                      # ou "hcaptcha", ou "" (aucun)
  captcha_secret_file = "/run/secrets/turnstile"
  captcha_site_key = "0x4AAAA..."            # public, transmis à l’interface
  blocked_domains_file = "/etc/rport/disposable-domains.txt"
  # allowed_domains_file = ""                # uniquement ces domaines (serveurs privés)
  # check_mx = false                         # refuser les domaines sans serveur de messagerie
  max_per_ip_per_day = 3                     # une valeur négative désactive une limite
  max_per_domain_per_day = 10
  max_per_email_per_day = 3
  # unlimited_domains = [...]               # sans limite par domaine (par défaut : les grandes messageries publiques)
  # token_ttl = "24h"                        # durée de validité d’un lien de vérification
  # deletion_hold = "720h"                   # durée pendant laquelle une organisation supprimée reste suspendue
  # mail = "smtp"                            # "log" : uniquement consigner les e-mails et les liens (développement)
  # email_notice = "Preview: features and plans may change."  # ajouté à chaque e-mail d’inscription
```

Les e-mails passent par [`[smtp]`](/docs/self-hosting/2fa-messaging/#smtp).

Déroulement d’une inscription :

1. Le visiteur saisit une adresse e-mail et un nom d’organisation. Le captcha, les listes de domaines et les limites
   quotidiennes (comptées dans la base de données, donc valables sur tous les nœuds) sont vérifiés, puis un lien à usage
   unique est envoyé par e-mail. La réponse est la même quelle que soit l’adresse ; le formulaire ne révèle donc pas qui
   possède un compte. Un lien que le serveur de messagerie n’a pas accepté pour le moment ne compte pas pour la limite
   par adresse e-mail, seulement pour celles par adresse IP et par domaine.
2. Le visiteur ouvre le lien et choisit un mot de passe. L’organisation est créée avec un id formé à partir de son nom
   et d’un suffixe aléatoire (`acme-corp-x7k2m9`), et le visiteur en devient l’administrateur. Avec la
   [facturation](/docs/self-hosting/payment-provider/) activée, elle démarre sur l’essai défini dans le fichier des
   forfaits, ou sur le forfait gratuit.
3. Avec `require_approval`, l’inscription attend à la place dans la file **Signups** des opérateurs. La file indique
   comment l’adresse e-mail a été prouvée, si son domaine a un serveur de messagerie, s’il s’agit d’un fournisseur de
   messagerie gratuit, ainsi que les inscriptions ou refus antérieurs pour la même adresse ou le même domaine.
   L’approbation envoie un e-mail de bienvenue ; le refus envoie le motif de l’opérateur, s’il en a donné un.

Avec [`[oidc]`](/docs/self-hosting/oidc/) activé, la page d’inscription propose aussi un bouton par fournisseur, comme
**Continuer avec Google** et **Continuer avec Microsoft** : l’adresse e-mail garantie par le fournisseur remplace le
lien envoyé par e-mail (pour Google, uniquement les adresses Gmail et Google Workspace ; pour Microsoft, un domaine que
le locataire a vérifié), et le compte se connecte par authentification unique et n’a pas de mot de passe. La file des
inscriptions indique quel fournisseur a prouvé l’adresse.

Chaque étape est écrite dans le journal d’audit de `_system`. Les inscriptions expirent après `token_ttl` ; celles qui
sont vérifiées et attendent une approbation, après 30 jours.

**Confirmation de l’adresse e-mail.** L’inscription confirme l’adresse e-mail du compte. Les comptes qu’un
administrateur crée en invitant un nouvel identifiant démarrent non confirmés, et les membres confirment leur adresse
depuis leur profil. Tant que `[signup]` est activé, un compte non confirmé ne peut pas être invité dans d’autres
organisations ni accepter d’invitations, et une inscription avec son adresse le reprend : prouver la boîte aux lettres
est le titre le plus fort sur un identifiant e-mail.

### Départ {#leaving}

Les administrateurs d’une organisation peuvent, sur la page **Organisation** ou via l’API :

* **Exporter** la configuration au format JSON (`GET /api/v1/organization/export`) : utilisateurs et groupes, clients et
  groupes de clients, profils d’appareils, tunnels enregistrés, planifications et éléments de la bibliothèque. Ni mots de passe, ni secrets
  TOTP, ni jetons d’API, ni identifiants de clients, ni connexions enregistrées pour les appareils, ni valeurs du
  coffre-fort.
* **Supprimer** l’organisation (`POST /api/v1/organization/deletion`). Elle est immédiatement suspendue, ses
  administrateurs reçoivent un e-mail avec un lien d’annulation et, après `deletion_hold`, elle est supprimée avec
  toutes ses données ; sa clé de coffre-fort est détruite et son id n’est jamais réattribué. Un opérateur qui réactive
  l’organisation pendant ce délai annule la suppression. Les opérateurs peuvent lancer, annuler ou accélérer les
  suppressions dans la console.
