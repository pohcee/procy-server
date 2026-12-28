---
title: "Organisations et membres"
weight: 20
slug: organizations
source_hash: 0c818200273ff2d80a2348410ed3c6b4db64dbf5cac0cba668235725ffd0ec98
---
{{< toc >}}

Sur Procy hébergé, tout ce que vous gérez appartient à une organisation : ses appareils, utilisateurs, groupes, tunnels, planifications,
scripts et son coffre-fort. Cette page présente les membres, les rôles, les invitations, la façon dont les membres se connectent et la question de savoir si
l’organisation dispose de ports publics. Elle s’adresse aux administrateurs d’organisation sur procy.sh. Un serveur auto-hébergé avec
[plusieurs locataires](/docs/self-hosting/multi-tenancy/) fonctionne de la même manière.

## Organisations {#organizations}

Une organisation a un nom et un ID. Vous choisissez le nom lors de l’inscription. L’ID en est dérivé, par exemple
`acme-k3x9`, et apparaît dans le sélecteur d’organisation. Les organisations sont totalement séparées : un membre de l’une ne voit
rien d’une autre.

Un même compte (un identifiant, généralement votre adresse e-mail) peut appartenir à plusieurs organisations. Si c’est le cas du vôtre, vous choisissez
l’organisation lors de la connexion, et vous pouvez en changer avec le sélecteur d’organisation en haut de la navigation.

## Membres et rôles {#members-and-roles}

Les membres d’une organisation sont listés dans **Paramètres → Utilisateurs**. Ce que chaque membre peut faire dépend de ses
**groupes d’utilisateurs** :

- Les **Administrateurs** peuvent tout faire dans l’organisation, sur tous les appareils. Ils gèrent aussi les membres, la facturation,
  l’utilisation et les paramètres de l’organisation.
- Tout autre groupe n’accorde que les autorisations que vous lui donnez dans **Paramètres → Groupes d’utilisateurs**, sur les appareils auxquels vous
  lui permettez d’accéder.

Le [modèle d’autorisations](/docs/hosted/permissions-model/) explique comment s’articulent groupes, autorisations et accès aux appareils.
Les groupes d’un membre ne valent que pour cette organisation. Dans une autre organisation, le même compte peut avoir
d’autres groupes.

Pour modifier les groupes d’un membre, choisissez **Modifier** dans le menu d’actions du membre. Pour faire sortir quelqu’un de l’organisation,
choisissez **Retirer de l’organisation**. La personne ne peut plus s’y connecter, et ses sessions et jetons d’API dans cette organisation cessent de
fonctionner. Si son compte appartient à d’autres organisations, il y reste membre.

Un membre qui appartient aussi à une autre organisation est maître de son propre mot de passe, de ses paramètres à deux facteurs et de son identifiant. Vous
ne pouvez modifier ici que ses groupes. La liste signale ces membres par **Aussi dans d’autres organisations**.

## Inviter un membre {#invite-a-member}

1. Ouvrez **Paramètres → Utilisateurs** et choisissez **Inviter un membre**.
2. Saisissez son **E-mail ou identifiant**. Utilisez l’adresse e-mail avec laquelle la personne se connecte.
3. Choisissez ses groupes d’utilisateurs.
4. Choisissez **Inviter**.

La suite dépend de l’existence ou non d’un compte Procy pour cette adresse :

- **Nouvelle adresse.** Un compte est créé et devient membre immédiatement. Si l’organisation
  [exige l’authentification unique](#require-single-sign-on), le compte n’a pas de mot de passe : la personne se connecte avec le
  compte Google ou Microsoft de cette adresse. Sinon, la boîte de dialogue affiche un mot de passe à usage unique. Transmettez-le de manière sûre. Il n’est affiché
  qu’une seule fois, et la personne doit le changer à sa première connexion. S’il est perdu, retirez le membre et invitez-le
  de nouveau.
- **Compte existant.** La personne reçoit une invitation. Elle devient membre lorsqu’elle l’accepte. D’ici là, l’invitation figure
  dans **Invitations en attente** sur la page Utilisateurs, où vous pouvez la retirer.

Procy envoie un e-mail à la personne lorsque l’identifiant est une adresse e-mail : un nouveau membre reçoit un e-mail « Vous avez été ajouté à … »
qui explique comment se connecter (jamais de mot de passe), et un compte existant reçoit un e-mail « Invitation à rejoindre … » avec un
lien vers sa page Invitations. La boîte de dialogue indique si l’e-mail est parti ; si ce n’est pas le cas, prévenez la personne vous-même.

### Accepter une invitation {#accept-an-invitation}

Si une autre organisation vous invite, un lien **Invitations** apparaît dans votre menu utilisateur. Sur la page Invitations,
choisissez **Accepter** ou **Refuser**. Accepter fait de vous un membre avec les groupes prévus par l’invitation. Votre mot de passe et
vos paramètres à deux facteurs restent les mêmes. Vous passez ensuite à la nouvelle organisation avec le sélecteur d’organisation.

Pour accepter une invitation, l’adresse e-mail de votre compte doit être confirmée. Si elle ne l’est pas, la page Invitations et votre
**Profil** indiquent comment la confirmer. Une connexion avec Google ou Microsoft la confirme également.

## Comment les membres se connectent {#how-members-sign-in}

Les organisations créées par une inscription sur procy.sh exigent l’authentification unique dès le départ (voir
[ci-dessous](#require-single-sign-on)), si bien que leurs membres se connectent toujours avec Google ou Microsoft. Dans les autres
organisations, les membres peuvent se connecter avec un mot de passe, avec Google ou Microsoft, ou les deux. Un compte Google ou Microsoft
est lié à un identifiant la première fois que quelqu’un se connecte avec lui en utilisant l’adresse e-mail de cet identifiant. La liste Utilisateurs indique
ceux qui sont liés, par exemple **Google lié** ou **Google et Microsoft liés**.

Un identifiant peut avoir un compte Google et un compte Microsoft : ce sont deux moyens de se connecter en tant que même utilisateur, et l’un comme l’autre
fonctionne. Un membre ajoute le second dans **Paramètres → Profil → Moyens de connexion**. Avant toute liaison, Procy indique quel compte il
ajouterait et à quel identifiant, et demande une confirmation lorsque l’adresse du compte n’est pas
l’identifiant. Un compte qui sert déjà à se connecter en tant qu’autre utilisateur ne peut pas être ajouté.

Chaque membre choisit sa façon de se connecter dans **Paramètres → Profil → Comment vous vous connectez** : **Mot de passe et SSO**,
**Mot de passe uniquement** ou **SSO uniquement**. « SSO uniquement » est disponible dès qu’un compte Google ou
Microsoft est lié. Les administrateurs peuvent aussi définir la méthode de connexion d’un membre lorsqu’ils modifient ce membre.

Si quelqu’un lie le mauvais compte, choisissez **Moyens de connexion** dans le menu d’actions du membre et dissociez-le. Sa
prochaine connexion avec ce fournisseur en liera un de nouveau. Cela supprime aussi les
[clés SSH](/docs/remote-access/terminal/#who-can-use-a-key) du membre qui n’ont pas de phrase secrète, comme le fait la réinitialisation du mot de passe.

Procy ne demande pas son propre code à deux facteurs après une connexion avec Google ou Microsoft. Le second facteur du fournisseur
protège ces connexions : la validation en deux étapes de Google ou l’authentification multifacteur de Microsoft. Les administrateurs de Google Workspace
et de Microsoft 365 peuvent l’imposer à leur organisation.

### Exiger l’authentification unique {#require-single-sign-on}

Les administrateurs peuvent faire de la connexion avec Google ou Microsoft le seul moyen d’accéder à l’organisation. C’est le paramètre
recommandé : personne n’a de mot de passe à perdre ou à réutiliser.

1. Ouvrez **Paramètres → Organisation**.
2. Sous **Connexion**, activez **Exiger la connexion avec Google ou Microsoft** et confirmez.

À partir de ce moment :

- Les membres se connectent avec le compte Google ou Microsoft de leur adresse e-mail. Les mots de passe ne fonctionnent pas dans cette
  organisation.
- Les sessions ouvertes par mot de passe se terminent immédiatement, et les membres qui n’ont qu’un mot de passe ne
  peuvent pas se connecter tant qu’ils n’utilisent pas Google ou
  Microsoft.
- Les nouveaux membres que vous invitez ne reçoivent pas de mot de passe.
- Les [jetons d’API](/docs/api-and-cli/api-authentication/) continuent de fonctionner.

Le paramètre appartient à l’organisation. Si un membre appartient aussi à une autre organisation qui autorise les mots de passe, il
peut toujours y utiliser son mot de passe.

## Ports publics {#public-ports}

Un [tunnel de port](/docs/remote-access/managing-tunnels/) est un port public : n’importe qui sur Internet peut essayer de s’y
connecter, et seule sa liste d’IP les tient à l’écart. Personne dans votre organisation n’en a besoin pour utiliser `procy` ou le site web :
[`procy forward`](/docs/remote-access/connecting-with-procy/), `procy ssh`, `procy rdp`, le terminal du navigateur et le
bureau à distance passent tous par une connexion à Procy. Dans **Paramètres → Organisation → Ports publics**, vous choisissez si votre
organisation dispose ou non de ports publics :

| Ports publics | Ce que cela signifie |
| --- | --- |
| **Désactivé** | Aucun port public. Les personnes se connectent avec procy ou le site web. |
| **Avec une liste d’IP** | Chaque tunnel nécessite une liste d’adresses, aucune plus large que /8 (en IPv6, /32). |
| **Ouverts à tous** | Comme avant : un tunnel peut être ouvert à n’importe quelle adresse. |

Tous les membres voient ce paramètre. Seuls les administrateurs peuvent le modifier.

**Les organisations qui existaient avant l’apparition du paramètre gardent Ouverts à tous** jusqu’à ce qu’un administrateur le modifie. Les nouvelles
organisations commencent avec **Désactivé** : les personnes se connectent via leur connexion à Procy. La page web d’un appareil, comme la page
d’administration d’un routeur, s’ouvre avec `procy forward` sur votre ordinateur, et un port UDP nécessite toujours un port public ; dans ces cas, un
administrateur active les ports. Tant que les ports sont activés, la page suggère de les désactiver, et le signale lorsque personne n’a
ouvert de port public au cours des 30 derniers jours.

Le paramètre couvre toutes les façons dont un port s’ouvre : le formulaire de tunnel, l’API, `procy tunnel`, les tunnels enregistrés, une liste d’IP modifiée,
les tunnels qu’un appareil ouvre lui-même (ses `remotes`) et les tunnels qu’il récupère lorsqu’il se reconnecte. Il est vérifié sur
le serveur qui gère l’appareil, juste avant l’ouverture du port. Un appareil se connecte toujours, quel que soit le paramètre :
seuls ses tunnels refusés sont laissés de côté.

Une liste d’IP autorise par adresse. Toute personne dont la connexion provient d’une adresse autorisée entre. Lorsque l’adresse NAT de votre bureau
figure dans une liste, tous les ordinateurs qui se trouvent derrière y figurent aussi.

**Lorsque les ports sont désactivés**, le site web affiche à la place du formulaire de tunnel la commande `procy` qui fonctionne : `procy ssh NAME` pour un
terminal sur un appareil qui n’est pas sous Windows, `procy rdp NAME` pour un bureau à distance et pour tout appareil Windows, et
`procy forward NAME PORT` pour tout le reste. L’UDP n’est pas possible sans port public.

### Restreindre les ports publics {#turning-public-ports-down}

Passer de Ouverts à tous à Avec une liste d’IP, ou à Désactivé, affiche d’abord ce qui change :

- **les tunnels ouverts qui vont se fermer**, avec l’appareil, le port, la personne qui l’a ouvert et ses connexions ouvertes ;
- **les tunnels enregistrés qui ne démarreront pas** ;
- **les appareils dont les propres tunnels** (`remotes`) ne s’ouvriront plus ;
- **les personnes et les scripts qui ont ouvert des ports publics** au cours des 30 derniers jours, pour que vous sachiez qui prévenir.

Les rubriques vides sont omises. Lorsque vous confirmez, les tunnels qui ne sont plus autorisés se ferment immédiatement, avec
leurs connexions ouvertes ; l’[activité des tunnels](/docs/remote-access/tunnel-activity/#why-a-connection-ended) les affiche comme
« Fermée : les ports publics ont été restreints ». Les tunnels enregistrés restent, marqués comme ne pouvant pas
démarrer. Si quelque chose a changé pendant que la
liste était ouverte, comme un nouveau tunnel, Procy affiche « Quelque chose a changé depuis l’ouverture. » et présente la nouvelle liste à
confirmer. Élargir le paramètre ne demande aucune confirmation et n’ouvre rien de lui-même.

Le journal d’audit enregistre chaque modification : application `organization.public_ports`, action `update`, avec le paramètre avant et
après et le nombre de tunnels fermés. Chaque tunnel fermé a sa propre entrée, `client.tunnel` `delete`, avec le motif
`public_ports`.

Sur un serveur auto-hébergé, son administrateur peut autoriser moins que Ouverts à tous ; les choix au-delà sont affichés mais
ne peuvent pas être sélectionnés, avec « Votre serveur autorise au plus … ». Voir
[les ports publics sur votre propre serveur](/docs/self-hosting/fine-tuning-the-server/#public-ports).

Par l’API, tout membre lit le paramètre avec `GET /api/v1/organization/public-ports`. Les administrateurs voient ce qu’une
modification fermerait avec `GET /api/v1/organization/public-ports/impact?mode=off`, et la modifient avec
`PUT /api/v1/organization/public-ports` et `{"mode": "off", "confirm": "<etag>"}`, où `etag` provient de l’impact.
Sans lui, une modification qui ferme quelque chose reçoit la réponse `409` et `ERR_CODE_PUBLIC_PORTS_CONFIRM`, avec l’impact.

## Déplacer un appareil vers une autre organisation {#move-a-device-to-another-organization}

Si vous appartenez à plusieurs organisations, vous pouvez déplacer un appareil de l’une à l’autre, par exemple d’une organisation de test
vers la production. Vous devez être **Administrateur** des deux. Ouvrez l’appareil et choisissez **Déplacer vers une
organisation…**, ou utilisez l’action dans la liste des appareils, puis choisissez l’organisation cible.

L’appareil continue de fonctionner sans aucune modification sur l’appareil lui-même : ses identifiants le suivent, et il se reconnecte de lui-même
dans l’organisation cible. Un appareil connecté perd sa connexion un instant. Il se reconnecte en une trentaine de secondes environ.

Ce qui est déplacé :

- l’appareil, avec son nom, ses tags et les informations qu’il a remontées
- son identifiant de client (ID et mot de passe du client)
- ses tunnels enregistrés

Ce qui reste dans l’ancienne organisation à titre d’historique :

- les résultats des commandes et des scripts, les planifications et l’historique des tâches
- les données de supervision, l’activité des tunnels et l’historique des connexions
- l’utilisation jusqu’au déplacement, et le journal d’audit

Les règles d’accès de l’appareil (les groupes d’utilisateurs autorisés à y accéder) sont effacées, car elles désignent les groupes de l’ancienne
organisation. Redéfinissez-les dans l’organisation cible. Les groupes d’appareils de l’ancienne organisation ne l’incluent plus.
Ses [identifiants](/docs/remote-access/terminal/#credentials) enregistrés et les clés d’hôte SSH mémorisées sont supprimés. Ajoutez de nouveau les
identifiants dans l’organisation cible.
Les journaux d’audit des deux organisations enregistrent le déplacement. Lorsqu’un opérateur de la plateforme déplace l’appareil, l’entrée dans
l’organisation de destination n’indique pas de quelle organisation il vient.

Le déplacement est refusé lorsque :

- l’organisation cible est suspendue, ou a atteint sa limite d’appareils
- l’organisation cible a déjà un appareil portant le même ID
- d’autres appareils se connectent avec les mêmes identifiants. Des identifiants ne suivent qu’un seul appareil : donnez d’abord à l’appareil des
  identifiants qui lui sont propres.

Les opérateurs de la plateforme peuvent déplacer un appareil entre deux organisations quelconques avec l’API des opérateurs.

L’appel d’API est `POST /api/v1/clients/{client_id}/move` avec `{"organization": "<target id>"}`. Il nécessite une
session de connexion : les jetons d’API appartiennent à une seule organisation et ne peuvent pas déplacer d’appareils.

## Opérateurs de la plateforme {#platform-operators}

Les opérateurs de la plateforme exploitent le service : sur procy.sh, l’équipe Procy ; sur un serveur auto-hébergé, ses opérateurs. Sans être
membres de votre organisation, ils ne voient que des **métadonnées**, dans leur console : son nom, son statut, son nombre d’appareils et sa limite,
son utilisation, les membres avec leurs groupes et leurs méthodes de connexion, les noms des appareils, leurs versions,
systèmes d’exploitation et leur état en ligne, les invitations en attente, et qui a fait quoi dans le journal d’audit, sans le
contenu. Ils ne voient jamais par ce biais le contenu des appareils, la sortie
des commandes, les fichiers, les valeurs du coffre-fort, les adresses des appareils ni les tags. La seule exception est le
[stockage Procy](/docs/remote-access/shared-storage/#security-and-privacy) : ses fichiers sont conservés dans un bucket que les
opérateurs gèrent, et ils peuvent les lire. Ils peuvent suspendre ou réactiver l’organisation, définir
sa limite d’appareils, exiger l’authentification unique, ajouter ou retirer des administrateurs, déplacer un appareil vers une autre organisation et
télécharger l’export de l’organisation (la configuration sans les mots de passe des comptes ni les identifiants enregistrés ; les scripts et
paramètres peuvent toutefois contenir des secrets que quelqu’un y a saisis).

Pour vous aider sur quelque chose à l’intérieur de l’organisation, un opérateur doit en devenir membre, généralement
administrateur. Il voit alors et peut faire tout ce que peut un administrateur, y compris les enregistrements de terminal lorsqu’ils sont
activés. **Chaque fois qu’un opérateur obtient un accès aux données ou aux appareils de votre organisation, vous en êtes informé :**

- lorsqu’un opérateur rejoint l’organisation, accepte une invitation (y compris l’une des vôtres), obtient des groupes
  supplémentaires, ou que l’un de vos membres devient
  opérateur ;
- lorsqu’un opérateur ajoute quelqu’un à votre organisation, opérateur ou non, ou l’invite : au moment de l’invitation, puis de nouveau lorsque
  la personne accepte. Seul le premier administrateur d’une nouvelle organisation est ajouté sans prévenir personne, puisqu’il n’y a encore
  personne ;
- lorsqu’un opérateur déplace l’un de vos appareils vers une autre organisation, déplace un appareil dans votre organisation (l’e-mail
  nomme l’appareil, pas sa provenance) ou télécharge l’export de votre organisation ;
- lorsqu’un opérateur retire l’un de vos administrateurs ou lui enlève **Administrateurs**, y compris sur le site web
  en tant que membre de votre organisation : cet administrateur reçoit lui aussi l’e-mail ;
- lorsqu’un opérateur membre de l’organisation ajoute, invite ou modifie des membres sur le site web ou avec les jetons d’API de votre
  organisation, comme avec les outils des opérateurs. Le départ d’un opérateur de votre organisation ne donne pas lieu à un e-mail ;
- lorsqu’un opérateur membre de l’organisation modifie la façon dont l’un de vos membres se connecte : renomme son identifiant, définit un nouveau
  mot de passe, un second facteur ou une méthode de connexion, supprime son second facteur, dissocie sa connexion Google ou Microsoft,
  crée ou révoque le jeton d’API d’un compte de service, ou supprime sa clé SSH. Ce membre reçoit lui aussi l’e-mail (à sa première et à sa nouvelle
  adresse s’il a été renommé), qui indique ce qui a changé mais jamais le mot de passe, le jeton ni la clé.

**Si un opérateur évince vos administrateurs.** Les administrateurs qu’un opérateur a retirés, rétrogradés ou renommés au cours des
30 derniers jours (un administrateur renommé, à l’adresse qu’il avait au départ) continuent de recevoir ces e-mails tant qu’il ne vous reste aucun **administrateur
indépendant** : un administrateur actuel avec un identifiant de type adresse e-mail, qui n’est pas opérateur, qu’aucun opérateur n’a jamais ajouté ni
renommé, et qui était déjà administrateur lorsque le premier d’entre eux a été évincé. Tant que vous en avez
un, les administrateurs évincés ne reçoivent que l’e-mail concernant leur propre retrait, rétrogradation ou changement de nom, et pas ce qui
suit ; vous pouvez ainsi demander à un opérateur de retirer un ancien employé.

Ce que fait une personne connectée avec un autre compte qu’un opérateur a ajouté (un compte que l’opérateur détient, par exemple) n’est pas considéré comme
une modification de l’opérateur. L’ajout de ce compte fait l’objet d’un e-mail, et **Paramètres → Utilisateurs** le marque **Ajouté par un opérateur**.

Une modification de ce qu’un groupe peut faire ne donne pas lieu à un e-mail, même lorsqu’un opérateur l’effectue ; elle figure dans le journal d’audit.

Chaque administrateur que l’organisation avait auparavant, hormis la personne ajoutée, reçoit un e-mail (un seul pour l’ensemble des
avis d’une même modification) : qui, quand, avec quels
groupes (ou quel appareil est allé où), la raison donnée par l’opérateur, ce que cela lui permet de voir, et où vérifier et
retirer des membres. Le journal d’audit de l’organisation l’enregistre (`organization.operator_access`, ou `client.move` pour un déplacement),
et **Paramètres → Utilisateurs** marque les membres comme **Opérateur de la plateforme** ou **Ajouté par un opérateur** (avec la mention que des
administrateurs ont été prévenus par e-mail uniquement lorsqu’un avis a été envoyé à certains d’entre eux).

Cela se produit même si l’opérateur repart aussitôt, et les opérateurs ne peuvent pas le désactiver. Si vous ne vous y attendiez pas,
retirez-les avec **Retirer de l’organisation** et répondez à l’e-mail. L’e-mail est envoyé au moins une fois ; vous ne le recevez pas
si le serveur ne peut pas envoyer d’e-mails, si la remise échoue définitivement ou si votre organisation n’a aucun administrateur avec un
identifiant de type adresse e-mail. Le journal d’audit contient l’entrée dans tous les cas (un déplacement, dans ses
propres entrées). Pendant la mise à jour du service,
il existe quelques minutes durant lesquelles un déplacement, un export ou l’ajout d’un administrateur peut ne pas être
signalé ; il est demandé aux opérateurs de ne pas
les effectuer à ce moment-là. Comme toute personne qui exploite les serveurs et la base de données, les opérateurs pourraient contourner cela en dehors du
produit ; l’e-mail vous informe de ce qui passe par le produit.

## Exporter votre organisation {#export-your-organization}

Dans **Paramètres → Organisation**, **Télécharger l’export** vous fournit la configuration de l’organisation au format JSON : les utilisateurs et
leurs groupes, les groupes d’utilisateurs, les appareils, les groupes d’appareils, les profils d’appareils, les tunnels enregistrés, les planifications et la bibliothèque de scripts.

L’export exclut les mots de passe des comptes et les identifiants enregistrés : mots de passe, secrets à deux facteurs, jetons d’API, identifiants
d’appareil, clés SSH et valeurs du coffre-fort. Les scripts et les paramètres peuvent toutefois contenir des secrets que quelqu’un y a saisis.
Chaque export est enregistré dans le journal d’audit de la plateforme.

## Supprimer votre organisation {#delete-your-organization}

Dans **Paramètres → Organisation**, **Supprimer cette organisation** demande l’ID de l’organisation pour confirmer. Ensuite :

- L’organisation est suspendue immédiatement. Personne ne peut se connecter, et ses appareils cessent de se connecter.
- La facturation s’arrête, et tout abonnement est résilié.
- Chaque administrateur disposant d’une adresse e-mail reçoit un lien pour annuler la suppression dans les 30 jours.
- Au bout de 30 jours, tout est supprimé définitivement, et la clé du coffre-fort de l’organisation est détruite. L’ID n’est plus jamais
  attribué.
- Les fichiers du [stockage Procy](/docs/remote-access/shared-storage/#when-the-organization-is-deleted) sont supprimés 30 jours
  plus tard. Les fichiers de vos propres buckets Google Cloud Storage ne sont jamais supprimés par Procy.

Téléchargez d’abord un export si vous souhaitez conserver la configuration. Pour annuler, utilisez le lien de l’e-mail avant la
date de suppression.
