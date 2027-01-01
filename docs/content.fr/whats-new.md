---
title: "Nouveautés"
weight: 5
slug: whats-new
source_hash: 82585d8ed390b2e087ca8227098ca4934004b81926919f8e529c7662d18c1cd9
---
{{< toc >}}

Les principaux changements de Procy, du plus récent au plus ancien. Chacun renvoie à la page qui donne les détails. Les anciens clients et appareils continuent
de fonctionner avec chacun des changements listés ici : lorsqu’une fonctionnalité nécessite un client plus récent, c’est indiqué.

## Janvier 2027 {#january-2027}

### Connexions directes : plus rapides, et Procy montre où elles fonctionnent (bêta) {#direct-connections-faster-and-procy-shows-where-they-work-beta}

Les [connexions directes](/docs/devices/direct-connections/) sont plusieurs fois plus rapides sur de longues distances et quand des
paquets se perdent, et environ deux fois plus rapides dans un réseau local rapide. Dans la liste des appareils et sur la carte, une
icône indique quels appareils peuvent se connecter en direct. Procy se sert de ce qu’il a appris pour perdre moins de temps quand il
n’y a pas de voie directe. Un **test de débit** compare les deux voies depuis votre navigateur.

Les tunnels depuis des pages web peuvent maintenant passer par Procy quand il n’y a pas de voie directe, chiffrés de bout en bout, si
vous et l’application l’autorisez tous les deux. Et une telle application peut configurer elle-même ses tunnels : vous l’approuvez une
fois, et ne saisissez aucune clé.

Il faut le client Procy 0.53.0 sur les appareils, `procy` 1.18.0 sur votre ordinateur, et le serveur 0.53.0 si vous l’hébergez
vous-même.

## Décembre 2026 {#december-2026}

### Connexions directes : des tunnels sans serveur intermédiaire (bêta) {#direct-connections-tunnels-without-a-server-in-between-beta}

Les données d’un tunnel peuvent maintenant aller directement d’une extrémité à l’autre, chiffrées de l’une à l’autre, sans
passer par le serveur Procy. Procy ne fait que mettre les deux en relation. Cela fonctionne pour les tunnels entre appareils,
pour `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp` et `forward`, et pour un nouveau type de tunnel : depuis les pages de votre
propre application web vers un programme d’un appareil.

Vous le choisissez pour chaque tunnel, et pour `procy` au niveau de l’organisation ou dans une commande : par le serveur comme
toujours, en direct si possible, ou uniquement en direct. Tout se règle dans Procy, rien sur les appareils. La carte montre les
connexions directes par un trait droit entre les deux extrémités, et chaque appareil peut être vérifié et testé depuis votre
navigateur. La plupart des réseaux n’ont besoin d’aucun changement ; pour les autres, un port UDP peut être redirigé vers
l’appareil. Rien ne change tant que vous ne l’avez pas choisi.

Il faut le client Procy 0.52.0 sur les appareils, `procy` 1.17.0 sur votre ordinateur, et le serveur 0.52.0 si vous
l’hébergez vous-même. Voir [connexions directes](/docs/devices/direct-connections/).

### Moins d’entrées de menu et d’onglets d’appareil {#fewer-menu-items-and-device-tabs}

Ce que vous utilisez ensemble se trouve désormais au même endroit. Dans le menu, **Commandes** réunit Exécuter,
Planifications et la Bibliothèque de scripts ; **Tunnels**, les tunnels et leur activité ; **Audit**, le journal d’audit et
les Enregistrements ; **Utilisation et facturation** forme une seule entrée. La page d’un appareil compte 7 onglets au lieu
de 12 : **Fichiers** réunit l’envoi de fichiers, Lecteurs et Stockage cloud ; **Commandes** contient aussi les
Planifications ; **Paramètres** contient les identifiants et métadonnées de l’appareil ; **Vue d’ensemble** montre ce que
montrait l’onglet Inventaire. La console d’opérateur et la page Paramètres sont organisées de la même façon. Les anciens
liens et favoris continuent de fonctionner.

### Sauvegardes : copier les sauvegardes que font les appareils, et en garder une par semaine (bêta) {#backups-copy-the-backups-that-devices-make-and-keep-one-per-week-beta}

La nouvelle section **Sauvegardes** copie la sauvegarde la plus récente qu’un appareil fait déjà dans un dossier, comme
une sauvegarde nocturne, vers votre propre bucket Google Cloud Storage, selon une planification. Procy attend que la
sauvegarde soit terminée, vérifie dans le bucket que chaque fichier est arrivé, garde par défaut une sauvegarde par
semaine sur 4 semaines (ou les quelques plus récentes), et ne supprime que les sauvegardes qu’il a copiées lui-même. Rien
n’est supprimé tant que la sauvegarde la plus récente est plus petite que d’habitude, jusqu’à ce qu’un administrateur
l’accepte. Les administrateurs reçoivent un e-mail quand les sauvegardes n’arrivent plus. Les sauvegardes vont dans un
emplacement de stockage **en ajout seul** : les appareils peuvent y ajouter des fichiers, mais jamais en modifier ni en
supprimer un. Pour l’accès d’un emplacement, vous pouvez aussi choisir désormais **Le compte Google de Procy** au lieu
d’une clé : vous donnez à ce compte l’accès à votre bucket et vous étiquetez le bucket avec l’identifiant de votre organisation. Les
planifications peuvent désormais s’exécuter dans leur propre fuseau horaire, avec `CRON_TZ=`. Procy copie les
sauvegardes ; il ne les fait pas. Il faut le client Procy 0.50.0 sur les appareils, et le serveur 0.50.0 si vous
l’hébergez vous-même. Voir [sauvegardes](/docs/devices/backups/) et
[planifications](/docs/automation/schedules/#time-zones).

### Profils d’appareils : des copies et des lecteurs cloud pour chaque appareil {#device-profiles-copies-and-cloud-drives-for-each-device}

Un [profil d’appareils](/docs/devices/device-profiles/#cloud-storage) peut désormais donner à chacun de ses appareils des copies
vers le stockage cloud et des lecteurs cloud : configurés une seule fois, pour tous les appareils d’un groupe et ceux qui le
rejoignent plus tard. Chaque appareil qui écrit a son propre dossier dans l’emplacement de stockage. Cela nécessite le serveur
0.49.0 si vous l’hébergez vous-même, et le client Procy 0.44.0 sur les appareils.

### Profils d’appareils : un tunnel pour chaque appareil {#device-profiles-a-tunnel-for-each-device}

Un [profil d’appareils](/docs/devices/device-profiles/#tunnels) peut désormais donner à chacun de ses appareils un tunnel entre
appareils : depuis chaque appareil vers un service situé ailleurs, ou depuis un site vers un service sur chaque appareil ou
derrière lui. Procy crée les tunnels, attribue à chacun son adresse et son port, suit les changements, et fait de même pour les
appareils qui rejoignent un groupe plus tard. Cela nécessite le serveur 0.48.0 si vous l’hébergez vous-même, et le client
Procy 0.46.0 sur les appareils (0.47.0 pour écouter sur l’adresse réseau propre à chaque appareil).

### Profils d’appareils : des paramètres pour de nombreux appareils à la fois {#device-profiles-settings-for-many-devices-at-once}

La façon dont les appareils sont surveillés se définit désormais dans Procy plutôt que dans le `rport.conf` de chaque appareil. Un
**profil d’appareils** contient les paramètres et indique à quels groupes et appareils il s’applique ; Procy le leur envoie en
quelques secondes, sans redémarrage, ainsi qu’aux appareils qui rejoignent un groupe plus tard. Le nouvel onglet **Paramètres**
d’un appareil montre chaque valeur et d’où elle vient, et les administrateurs peuvent définir autre chose pour cet appareil seul.
Les profils peuvent aussi mesurer la carte réseau de la route par défaut, quel que soit son nom sur chaque appareil. Cela nécessite
le client Procy 0.47.0 sur les appareils, et le serveur 0.47.0 si vous l’hébergez vous-même ; les appareils dotés de clients plus
anciens continuent d’utiliser leur fichier. `settings_from_server = false` sous `[client]` refuse les paramètres du serveur. Voir
[profils d’appareils](/docs/devices/device-profiles/).

### Les tunnels entre appareils se configurent dans Procy seul {#tunnels-between-devices-are-set-up-in-procy-alone}

Créer ou modifier un tunnel entre appareils ne demande plus de lignes dans `rport.conf` ni de redémarrage sur l’un ou l’autre
appareil : vous le saisissez une fois, et Procy le met en place sur les deux appareils en quelques secondes. Cela nécessite le client
Procy 0.46.0 sur les appareils, et le serveur 0.46.0 si vous l’hébergez vous-même. Les appareils dotés de clients plus anciens
continuent de fonctionner avec leurs lignes, et en ont toujours besoin pour les nouveaux tunnels. Un appareil qui n’accepte ni
commandes ni connexions de Procy n’en accepte pas non plus de tunnels entre appareils, et `from_server = false` sous `[doors]` fige
les tunnels d’un appareil dans son propre fichier. Voir [tunnels entre appareils](/docs/remote-access/tunnels-between-devices/).

### Un stockage partagé pour toute l’organisation (bêta) {#shared-storage-for-the-whole-organization-beta}

Un seul lieu de stockage pour tous les sites et toutes les personnes d’une organisation. Les appareils y copient des dossiers, chacun
dans son propre dossier, et chacun l’ouvre comme lecteur sur son propre ordinateur Windows ou Linux avec `procy mount shared`, au lieu
de connecter un lecteur sur chaque appareil. Les administrateurs donnent aux groupes d’utilisateurs un accès en lecture seule ou en
lecture et écriture à des dossiers, voient qui l’a ouvert et peuvent les déconnecter, et restaurent les fichiers supprimés ou écrasés.
Il se trouve dans votre propre bucket Google Cloud Storage, ou dans le **Stockage Procy**, un dossier dans un bucket que Procy gère,
avec une limite de taille, pour les organisations sans compte Google Cloud ; les opérateurs de Procy l’activent, et les
administrateurs peuvent le demander. Comme pour le stockage cloud, les fichiers passent directement entre les appareils ou les
ordinateurs des personnes et Google, jamais par Procy. Il nécessite le serveur 0.45.0 si vous l’hébergez vous-même, et `procy` 1.16.0.
Voir [stockage partagé](/docs/remote-access/shared-storage/).

### Des fonctionnalités que les opérateurs activent {#features-that-the-operators-turn-on}

Les fonctionnalités qui coûtent aux opérateurs pour chaque organisation, le stockage Procy et les enregistrements de bureaux à
distance, sont désormais activées par eux pour chaque organisation. Les organisations qui enregistrent déjà des bureaux à distance
continuent de le faire. Là où une telle fonctionnalité est désactivée, les administrateurs voient **Activé par les opérateurs de
Procy** et peuvent la demander. Les opérateurs répondent dans la console ou avec `procy operator`. Les serveurs auto-hébergés sans
opérateurs ont toutes les fonctionnalités activées. Voir
[fonctionnalités activées par les opérateurs](/docs/self-hosting/multi-tenancy/#operator-enabled-features).

### Copies vers Google Cloud Storage, et un bucket comme lecteur (bêta) {#copy-folders-to-google-cloud-storage-and-use-a-bucket-as-a-drive-beta}

Les appareils peuvent désormais copier un dossier, ou un lecteur partagé de leur réseau, vers un bucket de votre propre Google Cloud Storage : dans un
sens, ou dans les deux sens avec les suppressions, selon une planification, et dans une plage horaire quotidienne si
vous le souhaitez. Une première copie volumineuse ne pose pas de problème :
les fichiers inchangés ne sont jamais renvoyés, les envois interrompus reprennent là où ils se sont arrêtés, et une exécution qui supprimerait beaucoup de
fichiers, ou tout parce qu’un dossier est soudain vide, s’arrête et demande d’abord. Les copies ne suppriment jamais que des fichiers qu’elles ont
elles-mêmes copiés, et deux copies ou lecteurs qui écrivent ne peuvent pas partager un dossier d’un bucket. Un appareil peut aussi avoir un **lecteur
cloud**, une lettre de lecteur ou un dossier dont le contenu est un bucket, avec un cache local comme gcsfuse, si bien que ses programmes enregistrent
dans le cloud sans être modifiés. Le contenu des fichiers passe directement entre votre appareil et votre bucket Google Cloud Storage ; les serveurs Procy ne le
reçoivent jamais. Configurez-les sous **Paramètres → Stockage cloud** et dans l’onglet **Stockage cloud** de l’appareil.
La page Tunnels montre désormais les lecteurs connectés,
les lecteurs cloud et les copies sur la carte, ainsi que dans une liste **Lecteurs**.
Il faut le client Procy 0.44.0 sur l’appareil (et le serveur 0.44.0 si vous l’hébergez vous-même) ; `procy` 1.15.0 ajoute `procy
storage`. Les anciens clients continuent de fonctionner et ne l’obtiennent pas. Voir [le stockage cloud](/docs/remote-access/cloud-storage/) et [le
côté appareil](/docs/devices/cloud-storage/).

### Des connexions qui survivent à un redémarrage {#connections-that-survive-a-restart}

`procy ssh`, `scp`, `rsync`, `rdp`, `forward` et `connect` continuent désormais après une courte coupure : le serveur redémarre pour une
mise à jour, l’appareil se reconnecte ou votre ordinateur change de réseau. Le shell reste le même et une copie reprend là où
elle en était. L’appareil garde la connexion ouverte pendant 90 secondes, durée que ses paramètres peuvent modifier ou désactiver. À chaque fois,
votre accès est vérifié de nouveau comme pour une nouvelle connexion. Il faut `procy` 1.13.0 et le client Procy 0.42.0 sur l’appareil, ou
des versions plus récentes ; avec des versions plus anciennes, les connexions fonctionnent comme avant. Les lecteurs,
les terminaux et les bureaux sur le site web, ainsi que les tunnels entre
appareils, ne reprennent pas encore. Voir [les connexions qui reprennent après une
coupure](/docs/remote-access/connecting-with-procy/#connections-that-go-on-after-a-break).

### procy réessaie tout seul {#procy-tries-again-by-itself}

Lorsque le serveur ou l’appareil est absent un instant, `procy` 1.13.0 attend jusqu’à une minute au lieu d’échouer, et
`procy forward` reste à l’écoute. Un shell perdu est rouvert comme un nouveau shell, et une copie recommence. Une commande n’est jamais
exécutée une seconde fois. Cela fonctionne avec n’importe quel serveur et n’importe quel appareil. Voir [lorsque le serveur ou l’appareil est
absent](/docs/remote-access/connecting-with-procy/#when-the-server-or-the-device-is-away-for-a-moment).

### Les tunnels reviennent sur un cluster {#tunnels-come-back-on-a-cluster}

Sur un cluster, un tunnel ouvert sur le site web ou par l’API revient désormais lorsque son appareil se reconnecte après le
redémarrage d’un processus côté appareils, par exemple pendant une mise à jour, ou lorsque l’appareil passe sur un autre nœud. Auparavant, il fallait le
rouvrir. Il garde son port quand c’est possible, et il est vérifié de nouveau comme s’il était ouvert maintenant : un tunnel qui a été fermé,
qui a expiré ou que les ports publics de l’organisation n’autorisent plus reste fermé. Voir [lorsque l’appareil se
reconnecte](/docs/remote-access/managing-tunnels/#when-the-device-reconnects).

### Procy dans votre langue {#procy-in-your-language}

Le site web, la connexion, le portail et les commandes des visionneuses existent désormais aussi en allemand, en français, en espagnol, en portugais du
Brésil, en japonais et en italien. Procy démarre dans la langue de votre navigateur ; choisissez-en une autre sur la page de connexion
ou dans **Profil**, et elle vous suit dans vos autres navigateurs. Cette documentation existe dans les mêmes langues, sauf la
référence de l’API. La ligne de commande et les programmes installés sur vos appareils restent en anglais.

Les e-mails de Procy suivent aussi : inscription, codes de connexion et à deux facteurs, invitations, demandes d’accès, facturation et avis
de suppression. Chaque membre reçoit la langue de son profil ; les administrateurs définissent la langue de l’organisation pour tous
les autres, et une inscription dans une autre langue commence avec celle-ci. Voir [langues des
e-mails](/docs/self-hosting/multi-tenancy/#languages-of-the-emails).

### Voir qui peut accéder à un appareil, et donner l’accès en deux clics {#see-who-can-reach-a-device-and-give-access-in-two-clicks}

L’onglet Vue d’ensemble de chaque appareil comporte une carte **Accès** : qui peut accéder à l’appareil et pourquoi (administrateurs, groupes d’utilisateurs
via un groupe d’appareils, ou la liste propre de l’appareil), avec **Donner l’accès** pour ajouter un groupe d’utilisateurs à la liste propre de l’appareil.
La carte **Groupes d’appareils** indique pourquoi l’appareil fait partie de chaque groupe, et permet aux administrateurs de l’ajouter aux
groupes dont les appareils sont choisis un par un, ou de l’en retirer. Les personnes qui ne sont pas administrateurs voient comment elles y accèdent. Voir
[Qui peut accéder à un appareil](/docs/devices/who-can-reach-a-device/).

### Groupes d’appareils et d’utilisateurs, modifiables là où vous les cherchez {#device-groups-and-user-groups-edited-where-youd-look-for-them}

Les groupes de clients s’appellent désormais **Groupes d’appareils** sur le site web (l’API garde « client groups »). L’éditeur d’un groupe
choisit les appareils un par un, par tag ou par règles, y compris la nouvelle règle sur les libellés, et affiche un aperçu des appareils correspondants
avant que vous enregistriez. La page d’un groupe d’utilisateurs affiche et modifie ses membres, ses autorisations et les groupes d’appareils auxquels il peut accéder.
Supprimer un groupe d’utilisateurs le retire de tous les groupes d’appareils et de tous les appareils. **Accès client** s’appelle désormais **Identifiants d’appareil**.
Voir [Groupes d’appareils](/docs/devices/client-groups/).

### Les tags et libellés sont conservés par Procy {#tags-and-labels-are-kept-by-procy}

Vous pouvez modifier les tags et libellés d’un appareil pendant qu’il est hors ligne. Le fichier d’attributs d’un appareil ne fournit plus ses tags et
libellés qu’à sa première connexion ; ensuite, Procy les conserve, et modifier le fichier sur l’appareil ne les change plus.
Vos appareils n’ont besoin d’aucune mise à jour. Voir [Tags et libellés](/docs/devices/attributes/).

### procy ssh se connecte avec vos clés SSH conservées dans Procy {#procy-ssh-signs-in-with-your-ssh-keys-in-procy}

`procy ssh`, `procy scp` et `procy rsync` peuvent se connecter avec une clé SSH que vous conservez dans Procy, de sorte
qu’un ordinateur n’a besoin d’aucune copie de
la clé privée. Activez **Utiliser avec procy ssh** pour la clé : c’est activé pour les clés générées et désactivé pour les clés importées. La
clé reste sur le serveur, qui ne signe qu’une connexion à un appareil auquel vous pouvez vous connecter à ce moment-là, et enregistre chaque
signature dans le journal d’audit. Il faut `procy` 1.12.0 ou plus récent, connecté avec `procy login` ; les jetons d’API ne peuvent pas utiliser vos
clés. Vos appareils n’ont besoin d’aucune mise à jour. Voir [Utiliser avec procy ssh](/docs/remote-access/terminal/#use-with-procy-ssh).

### Enregistrement des bureaux à distance {#recordings-of-remote-desktops}

Une organisation peut enregistrer les bureaux à distance ouverts sur le site web et les y rejouer, comme elle le fait pour les terminaux : désactivé,
si possible ou obligatoire. Un enregistrement contient des images de l’écran, environ une par seconde, et le pointeur ; les touches
saisies, le presse-papiers et le son ne sont pas enregistrés. La personne voit que le bureau est enregistré. Les enregistrements sont chiffrés
avec la clé propre de l’organisation et supprimés après la durée que vous définissez. C’est désactivé tant qu’un administrateur ne l’active pas, et
vos appareils n’ont besoin d’aucune mise à jour. Les connexions avec `procy rdp`, les tunnels et VNC ne sont pas enregistrés. Voir
[Enregistrer les bureaux à distance](/docs/remote-access/session-recording/#remote-desktops).

### Approbations pour un bureau à distance enregistré {#approvals-for-a-recorded-remote-desktop}

Une approbation peut désormais porter sur un bureau à distance enregistré sur le site web, ou à la fois sur un terminal enregistré et un
bureau enregistré. Le bureau est toujours enregistré, même là où l’organisation n’enregistre pas les bureaux, et se termine lorsque
l’enregistrement s’arrête ou que l’approbation prend fin. Son presse-papiers est désactivé dans les deux sens, puisqu’il
n’est pas enregistré. Rien d’autre ne s’ouvre avec
lui : ni tunnel, ni VNC, ni `procy rdp`. Un groupe d’appareils peut autoriser
les terminaux enregistrés, les bureaux enregistrés ou les deux. Voir [Bureau à distance enregistré
uniquement](/docs/remote-access/access-requests/#recorded-remote-desktop-only).

### Les opérateurs sont informés des nouveaux opérateurs {#operators-are-told-of-new-operators}

Lorsqu’un opérateur de la plateforme est ajouté, invité, renommé ou retiré, sur le site web, par l’API ou sur la
ligne de commande du serveur, tous les autres opérateurs reçoivent un e-mail : qui l’a fait, pour qui, quand et comment l’annuler. L’opérateur retiré
est informé aussi, et un opérateur renommé l’est à ses deux adresses. Cela ne peut pas être désactivé. Une inscription ne reprend jamais le compte du dernier
opérateur. Voir [les opérateurs sont informés des nouveaux
opérateurs](/docs/self-hosting/multi-tenancy/#the-operators-are-told-of-new-operators).

Le champ **Out** de la vue d’ensemble des opérateurs et le trafic de chaque serveur comptent désormais une seule fois,
et non deux, les terminaux, bureaux et lecteurs du
site web. Les chiffres d’avant la mise à niveau restent tels quels.

### Les opérateurs voient ce que coûte chaque organisation {#operators-see-what-each-organization-costs}

La vue d’ensemble des opérateurs estime le coût mensuel de chaque organisation à partir de son trafic et de son stockage, enregistrements compris,
avec les prix que vous définissez, et l’exporte au format CSV. Voir [Estimations de coût pour les
opérateurs](/docs/self-hosting/payment-provider/#cost-estimates-for-operators).

### Google et Microsoft, côte à côte {#google-and-microsoft-side-by-side}

Tout ce que vous pouvez faire avec un compte Google, vous pouvez le faire avec un compte Microsoft professionnel ou scolaire : vous inscrire, vous connecter, accepter
une invitation et administrer un serveur en tant qu’opérateur de la plateforme. Votre profil liste vos **Moyens de connexion**, où vous pouvez ajouter un
second compte qui ouvre le même utilisateur Procy. Les comptes Microsoft personnels ne sont pas acceptés. Les opérateurs ajoutent et retirent désormais
d’autres opérateurs sur le site web. Voir [Se connecter avec Google ou Microsoft](/docs/self-hosting/oidc/).

### Des agents IA, dans les limites que vous fixez {#ai-agents-within-limits-you-set}

Un agent IA, comme Claude ou un assistant dans votre éditeur, peut faire quelques actions choisies sur vos appareils, et rien d’autre.
Un administrateur lui publie des scripts et des requêtes web, sur des appareils choisis un par un. Les appels risqués attendent l’approbation
d’une personne, chaque appel figure dans le journal d’audit, et un seul interrupteur arrête tous les agents. C’est
désactivé tant qu’un administrateur ne l’active pas.
Voir [Agents IA](/docs/automation/agent-access/).

### Les tunnels entre appareils peuvent basculer {#tunnels-between-devices-can-fail-over}

Un tunnel peut avoir plusieurs appareils d’entrée et de sortie. Quand l’un tombe en panne, les nouvelles connexions passent par un autre ; les connexions qui
étaient ouvertes à travers lui se terminent, et l’application doit se reconnecter. Il faut le client 0.36.0 ou plus récent sur les
appareils du tunnel. Voir [Basculement](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices).

### Approbations pour un terminal enregistré uniquement {#approvals-for-a-recorded-terminal-only}

Pour un groupe d’appareils qui exige une approbation, les administrateurs peuvent n’autoriser qu’un terminal enregistré dans le navigateur : sans
enregistrement, pas de session. Voir [Terminal enregistré uniquement](/docs/remote-access/access-requests/#recorded-terminal-only).

### Demandes d’accès : un accès approuvé et limité dans le temps {#access-requests-time-limited-approved-access}

Les administrateurs peuvent exiger une approbation pour les appareils d’un groupe d’appareils. Les personnes qui ne sont pas administrateurs demandent alors
l’accès en donnant une raison, une personne du groupe des approbateurs l’autorise pour une durée définie, et l’accès prend fin de lui-même lorsque cette durée
est écoulée. Cela couvre le site web et les commandes `procy`. Les ports publics sont fermés sur ces appareils, et chaque demande et
chaque décision figure dans le journal d’audit. Les tunnels entre appareils mis en place par les administrateurs continuent de fonctionner.

Les groupes sans ce paramètre fonctionnent comme avant. Voir [Demandes d’accès](/docs/remote-access/access-requests/).

### Enregistrement des terminaux du navigateur {#recordings-of-browser-terminals}

Une organisation peut enregistrer les terminaux que ses membres ouvrent sur le site web et les rejouer plus tard. C’est désactivé tant qu’un
administrateur ne l’active pas : **Enregistrer si possible**, ou **Obligatoire** (sans enregistrement, pas de terminal). La personne voit que la
session est enregistrée.

Les enregistrements montrent ce qui était affiché à l’écran. Les connexions par `procy` et les tunnels sont chiffrés jusqu’à l’appareil et ne peuvent pas être
enregistrés. Voir [Enregistrer les terminaux et les bureaux à distance](/docs/remote-access/session-recording/).

### Vous êtes informé lorsqu’un opérateur obtient un accès {#you-are-told-when-an-operator-gets-access}

Lorsqu’un opérateur de la plateforme (sur procy.sh, les personnes qui l’exploitent) rejoint votre organisation, ajoute ou retire un administrateur,
y fait entrer ou en fait sortir un appareil, ou télécharge son export, vos administrateurs reçoivent un e-mail. Les opérateurs ne peuvent pas le désactiver. Voir
[Organisations](/docs/hosted/organizations/).

### Plusieurs fournisseurs de connexion sur un même serveur {#several-sign-in-providers-on-one-server}

Un serveur auto-hébergé peut proposer plus d’un fournisseur de connexion, par exemple Google, Microsoft et le vôtre, et une même
organisation peut avoir des membres de chacun. Voir [Se connecter avec OpenID Connect](/docs/self-hosting/oidc/).

### Des connexions via votre connexion à Procy, par défaut {#connections-through-your-sign-in-by-default}

Accéder à un appareil ne nécessite plus de port sur Internet. `procy ssh`, `scp`, `rsync`, `sshfs`, `rdp`,
[`procy forward`](/docs/remote-access/connecting-with-procy/#forward-a-port) et `procy connect` passent par votre connexion
à Procy, uniquement par le port sortant 443, y compris à travers un proxy. Procy vérifie qui vous êtes, votre organisation et votre
accès à l’appareil pour chaque connexion.

- Avec un appareil doté du client 0.31.0 ou plus récent, la connexion est chiffrée depuis `procy` sur votre ordinateur jusqu’à
  l’appareil : les serveurs Procy relaient ce trafic chiffré et n’en voient pas le contenu. Cela ne s’applique pas au terminal ni au
  bureau à distance du site web, aux lecteurs ou aux tunnels de port. `--end-to-end` refuse tout autre type de connexion.
- [L’activité des tunnels](/docs/remote-access/tunnel-activity/#person-and-encryption) indique qui s’est connecté et si la
  connexion était chiffrée jusqu’à l’appareil.

Voir [Se connecter avec procy](/docs/remote-access/connecting-with-procy/).

### Ports publics : à vous de choisir, par organisation {#public-ports-your-choice-per-organization}

Un tunnel de port est un port public : n’importe qui peut essayer de s’y connecter, et seule sa liste d’IP les tient à l’écart. Les administrateurs
choisissent désormais dans **Paramètres → Organisation → Ports publics** si leur organisation en a ou non : **Désactivé**,
**Avec une liste d’IP** ou **Ouverts à tous**.

- Sur procy.sh, **les nouvelles organisations commencent avec Désactivé** : les personnes se connectent via leur connexion à Procy. Les organisations qui existaient
  auparavant gardent leur paramètre jusqu’à ce qu’un administrateur le modifie.
- Lorsque les ports sont désactivés, le site web affiche la commande `procy` qui fonctionne à la place du formulaire de tunnel.

Voir [Ports publics](/docs/hosted/organizations/#public-ports).

### Les appareils décident de ce qu’ils acceptent {#devices-decide-what-they-accept}

La configuration propre d’un appareil peut refuser les connexions que le serveur établit pour lui, ou les connexions venant de personnes. Procy respecte
ce choix et en donne la raison, et les commandes `procy` s’arrêtent sans essayer d’entrer par un autre moyen. `procy status --switches` montre ce qu’un
ordinateur autorise : se connecter vers l’extérieur, accepter des connexions, être géré. Voir
[Ce que l’appareil accepte](/docs/devices/install-and-run-a-client/#what-the-device-accepts).

### Tunnels entre appareils {#tunnels-between-devices}

La page Tunnels propose désormais deux types de tunnel : **Vers un appareil**, comme avant, et **Entre appareils**. Un tunnel entre
appareils permet à des programmes d’un site d’atteindre un service sur un autre, par exemple des terminaux d’un entrepôt qui accèdent à leur serveur ERP, au moyen
des clients Procy des deux côtés. Les serveurs Procy relaient ce trafic chiffré et n’en voient pas le contenu. Rien ne s’ouvre
sur Internet, et les configurations des deux appareils doivent concorder.

Les tunnels entre appareils sont activés par défaut avec le client 0.34.0 ou plus récent, dès que la configuration d’un appareil contient les
lignes d’un tunnel. Voir [Tunnels entre appareils](/docs/remote-access/tunnels-between-devices/) et l’[exemple
détaillé](/docs/remote-access/tcp-tunnel/).

### Un seul programme `procy` {#one-procy-program}

Toutes les commandes `procy` forment désormais un seul programme, sous Linux, macOS, FreeBSD et Windows, avec les mêmes noms, options et codes de
sortie qu’auparavant.

- Il n’a plus besoin de `jq` ni de `curl`, et le programme d’installation n’installe d’autres paquets que si vous le demandez.
- Il fonctionne à travers les proxys, y compris SOCKS5 et les proxys qui inspectent le HTTPS.
- Sous Windows, `procy.exe` dispose de toutes les commandes sauf `rsync` et `sshfs`. Le bureau à distance, la redirection et les lecteurs ne nécessitent
  pas SSH, ni sur votre ordinateur ni sur l’appareil.
- `procy service` gère le client Procy de l’ordinateur sur lequel il s’exécute : état, démarrage et arrêt, journaux, mise à jour et
  désinstallation.

Voir [procy-cli](/docs/api-and-cli/cli/) et [procy sur un appareil](/docs/devices/procy-on-a-device/).

### Lecteurs (bêta) {#drives-beta}

`procy mount` monte un dossier d’un appareil, ou un partage Windows qu’un appareil peut atteindre, comme un lecteur sur votre propre ordinateur,
sous Linux et Windows. Rien n’a besoin d’être partagé sur Internet. Voir [Lecteurs](/docs/remote-access/drives/).

### Plus fiable {#more-reliable}

- Un appareil connecté n’apparaît plus hors ligne après la reprise de sa connexion (serveur 0.33.1).
- La liaison entre le serveur et les appareils est plus rapide (serveur 0.30.4).
- Les identifiants des appareils n’apparaissent plus dans l’API ni dans les journaux (serveur 0.30.4).
