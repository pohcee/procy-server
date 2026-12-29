---
title: "Enregistrement des sessions de terminal et de bureau à distance"
weight: 7
slug: session-recording
source_hash: 0324b151d3d0a12799e6aecde7b8ff4dd20d3be88b44da4dc77071c90bfeef4f
---
{{< toc >}}

Une organisation peut enregistrer les [terminaux dans le navigateur](/docs/remote-access/terminal/) et les [bureaux à
distance dans le navigateur](/docs/remote-access/remote-desktop/) qu’ouvrent ses membres, et les rejouer plus tard : ce
qui s’est affiché à l’écran, à la vitesse à laquelle cela s’est affiché. Chacun est désactivé jusqu’à ce qu’un
administrateur l’active, et chacun a son propre paramètre. Cela s’applique à Procy hébergé et aux serveurs
auto-hébergés. Les bureaux à distance sont enregistrés à partir du serveur 0.38.0 (pas encore publié) ; voir [bureaux à
distance](#remote-desktops) plus bas.

Un enregistrement montre l’écran, pas les commandes. Il prouve ce qu’un terminal ou un bureau a affiché, pas tout ce qui a été fait sur un appareil.

## Ce qui est enregistré, et ce qui ne l’est pas {#what-is-recorded-and-what-is-not}

| Session | Enregistrée |
| --- | --- |
| Terminal dans le navigateur | Oui, lorsque l’organisation active l’enregistrement |
| Terminal dans le navigateur avec une approbation de [terminal enregistré](/docs/remote-access/access-requests/#recorded-terminal-only) | Toujours, même avec l’enregistrement sur **Désactivé** : pas d’enregistrement, pas de session |
| Commandes et scripts exécutés sur les appareils, la bibliothèque, les planifications | Non |
| Le panneau des fichiers du terminal (envois, téléchargements) | Non : le journal d’audit liste chaque fichier |
| [Lecteurs](/docs/remote-access/drives/) | Non |
| [Bureau à distance dans le navigateur](/docs/remote-access/remote-desktop/) (RDP) | Des images de l’écran, lorsque l’organisation active l’enregistrement des bureaux. Jamais les touches, le presse-papiers, le son ni les fichiers |
| Bureau à distance dans le navigateur avec une approbation de [bureau à distance enregistré](/docs/remote-access/access-requests/#recorded-remote-desktop-only) | Toujours, même avec l’enregistrement des bureaux sur **Désactivé** : pas d’enregistrement, pas de session |
| VNC, le [proxy RDP](/docs/remote-access/rdp-proxy/), un programme RDP via un tunnel | Non |
| [`procy connect`](/docs/remote-access/connecting-with-procy/), `procy rdp`, `procy ssh`, `ssh` via un tunnel | Non, et ce n’est pas possible |
| [Tunnels entre appareils](/docs/remote-access/tunnels-between-devices/) | Non, et ce n’est pas possible |
| Le script qui ajoute votre clé SSH à un appareil | Non |

Cela vaut aussi lorsque l’enregistrement est **Obligatoire** : Obligatoire ne s’applique qu’aux terminaux dans le
navigateur et, pour les bureaux, qu’aux bureaux à distance dans le navigateur. Les autres accès ci-dessus restent
ouverts à quiconque dispose de l’autorisation correspondante ; l’enregistrement ne les ferme pas.

Le serveur Procy gère la connexion SSH d’un terminal dans le navigateur : il voit donc ce qu’affiche le terminal et
l’enregistre à ce niveau. La personne dans le terminal ne peut pas désactiver l’enregistrement.

Les connexions via `procy connect`, `ssh` et les tunnels sont chiffrées de bout en bout : les serveurs Procy relaient ce
trafic chiffré et n’en voient pas le contenu ; ils ne peuvent donc pas l’enregistrer.

**L’enregistrement porte sur l’écran : la sortie et les tailles du terminal.** Les frappes ne sont pas enregistrées en
tant que telles, mais tout ce qui apparaît à l’écran l’est, y compris ce que vous tapez lorsque le shell l’affiche en
écho. Un mot de passe saisi à une invite sans écho n’apparaît pas à l’écran et n’est donc pas enregistré. À l’inverse,
une personne peut garder des choses hors de l’écran : désactiver l’écho, envoyer la sortie ailleurs, ou exécuter des
commandes dont elle masque la sortie. Un enregistrement contient donc tout ce qui a été affiché, secrets compris :
traitez les enregistrements comme des données sensibles. Et il ne prouve pas que rien d’autre n’a été fait.

## L’activer {#turning-it-on}

**Paramètres → Organisation → Enregistrements** (administrateurs), pour les terminaux :

* **Désactivé** : rien n’est enregistré. C’est la valeur par défaut.
* **Enregistrer si possible** : les terminaux sont enregistrés. Si un enregistrement ne peut pas démarrer ou échoue, la
  session continue sans être enregistrée, et la personne en est informée.
* **Obligatoire** : pas d’enregistrement, pas de session. Un terminal qui ne peut pas être enregistré ne démarre pas, et
  un terminal dont l’enregistrement échoue ou atteint sa taille maximale se ferme, avec « La session a pris fin parce
  qu’elle n’a pas pu être enregistrée ».
* **Conserver les enregistrements** : du minimum du serveur (1 jour, sauf si le serveur en définit un) jusqu’à son
  maximum (90 jours par défaut). Les enregistrements sont supprimés ce délai après leur fin.

Désactiver l’enregistrement, ou raccourcir la durée de conservation des enregistrements, demande une confirmation et est
consigné comme tel dans le journal d’audit. Une durée de conservation raccourcie ne supprime rien pendant 7 jours :
d’ici là, les enregistrements sont conservés aussi longtemps qu’avant, afin qu’une erreur, ou une modification destinée
à se débarrasser d’un enregistrement, puisse être remarquée et annulée.

Les personnes le voient avant et pendant une session : le terminal affiche « Cette session sera enregistrée » pendant la
connexion, et sa barre affiche **Enregistré** tant que l’enregistrement est en cours. Sur un serveur qui n’enregistre
pas, ou ne le peut pas pour le moment, le terminal n’annonce pas d’enregistrement.

Chaque modification du paramètre figure dans le journal d’audit, de même qu’un mode que le serveur rétablit à partir de
sa copie (voir plus bas), par `_system`, tant que le journal d’audit du serveur est activé (sur un serveur auto-hébergé,
`enable_audit_log` dans `[api]`).

Lorsqu’une organisation passe à **Obligatoire**, les terminaux déjà ouverts restent non enregistrés. Les paramètres
indiquent combien sont ouverts, et un administrateur peut y mettre fin. Dans un cluster, le décompte porte sur le nœud
qui répond ; y mettre fin les ferme sur tous les nœuds en 10 secondes environ, ou en moins d’une minute lorsque
l’enregistrement vient d’être rendu obligatoire.

## Bureaux à distance {#remote-desktops}

Le serveur Procy gère la connexion d’un bureau à distance dans le navigateur (via guacd) : il voit donc les images que
le bureau envoie au navigateur et les enregistre à ce niveau. Il suit le dessin sur un écran qui lui est propre et
conserve une image de ce qui a changé, au plus une fois par seconde par défaut.

* **Désactivé** : la valeur par défaut. **Enregistrer si possible** et **Obligatoire** fonctionnent comme pour les
  terminaux, avec leur propre paramètre : les bureaux peuvent être obligatoires alors que les terminaux sont désactivés,
  ou l’inverse. Les enregistrements des deux sont conservés pendant la même durée.
* La personne est informée avant que quoi que ce soit du bureau ne s’affiche (« This remote desktop is recorded. »), et
  la barre du bureau affiche **Enregistré** tant que l’enregistrement est en cours.
* **Obligatoire** : un bureau qui ne peut pas être enregistré ne s’ouvre pas. Un bureau dont l’enregistrement échoue, ou
  atteint sa taille maximale, se ferme immédiatement, et plus rien ne s’en affiche. Ce qu’il a affiché juste avant, pas
  encore stocké, peut manquer : généralement quelques secondes, et plus d’une demi-minute si le stockage est lent.
* **Lorsque l’enregistrement ne suit plus** le bureau (le stockage est lent, ou le bureau dessine plus que le serveur ne
  peut suivre) : un bureau qui doit être enregistré est ralenti au rythme que l’enregistrement peut suivre, et ne se
  ferme comme ci-dessus que lorsque l’enregistrement ne progresse plus pendant 5 secondes. Un autre n’attend jamais :
  son enregistrement s’arrête, la personne est informée que la suite n’est pas enregistrée, et l’enregistrement est
  conservé comme **failed** avec le motif de fin `recording_behind`. Un stockage qui n’accepte pas une partie en 30
  secondes arrête l’enregistrement de la même façon. Les deux cas figurent dans le journal d’audit (une entrée `failed`
  de l’enregistrement).
* **Mémoire :** un serveur n’enregistre simultanément que le nombre de bureaux que permet `desktop_memory_mb` (voir plus
  bas). Un bureau qui n’y tient pas n’est pas enregistré, ou ne s’ouvre pas s’il doit être enregistré ; la personne est
  invitée à réessayer plus tard.
* Un bureau dont la connexion tombe puis revient, y compris dans un autre onglet, se poursuit dans le même enregistrement.
* Lorsqu’une organisation passe les bureaux à **Obligatoire**, les bureaux déjà ouverts restent non enregistrés. Les
  paramètres les listent avec les terminaux, et **Les terminer** met fin aux deux, sur tous les nœuds, comme pour les
  terminaux.

**Ce qui est enregistré :** des images de l’écran, et la position du pointeur. **Ce qui ne l’est pas :** les touches
tapées, le presse-papiers (dans les deux sens), le son, les fichiers et lecteurs, l’impression. Ce qui a été tapé
n’apparaît que lorsque le bureau l’affiche, comme pour un terminal.

**Ce qui peut manquer :** quelque chose qui s’affiche moins d’une seconde (ou moins que le temps entre deux images) peut
ne pas figurer dans l’enregistrement. Les images sont stockées par parties, toutes les 10 secondes. Un serveur qui
s’arrête sans fermer un enregistrement, par exemple lors d’un plantage, perd ce qu’il n’avait pas encore stocké : avec
un stockage qui répond immédiatement, au plus les 10 dernières secondes et ce qui était encore en cours de dessin : 8
secondes au plus et, pour un bureau qui doit être enregistré, qui est ralenti à la place, environ ce que le serveur
dessine en une seconde et demie (quelque 2 secondes mesurées sous forte charge). Avec un stockage lent, les parties
attendent la précédente, et jusqu’à une minute et demie environ peut être perdue.

Activer l’enregistrement des bureaux nécessite un serveur capable d’enregistrer des bureaux : bureaux à distance
activés, enregistrement non désactivé, un [stockage pour les enregistrements de
bureau](#where-desktop-recordings-are-kept) qui a passé sa vérification et, dans un cluster, tous les nœuds en version
0.38 ou ultérieure partageant ce stockage. D’ici là, le paramètre indique pourquoi il ne peut pas être activé. Sa
modification figure dans le journal d’audit, comme le paramètre des terminaux.

**Activé par les opérateurs de Procy.** Les enregistrements de bureau sont conservés dans le stockage des opérateurs ; sur procy.sh, et sur
les autres serveurs avec des [opérateurs de la plateforme](/docs/self-hosting/multi-tenancy/#operator-enabled-features), ce sont donc les
opérateurs qui les activent pour chaque organisation. Tant qu’ils ne l’ont pas fait, le paramètre des bureaux reste sur **Désactivé** et
affiche **Activé par les opérateurs de Procy** avec **Le demander** : un administrateur envoie une demande, avec un message facultatif, et
les administrateurs reçoivent la réponse des opérateurs par e-mail. Les organisations qui enregistraient des bureaux avant cette
nouveauté (serveur 0.45.0) les gardent activés. Les enregistrements de terminaux n’ont pas besoin des opérateurs. Si les opérateurs
désactivent les enregistrements de bureau, les bureaux enregistrés actuellement le restent, mais leur enregistrement ne peut plus
qu’être désactivé, et les bureaux enregistrés ne peuvent pas être choisis pour de nouvelles
[approbations](/docs/remote-access/access-requests/). Un serveur autonome, ou sans opérateurs, les a activés pour toutes les
organisations.

## Relecture {#replaying}

**Audit → Enregistrements**, dans le menu, les liste du plus récent au plus ancien, avec l’appareil, la personne qui l’a utilisé
et sous quel compte, la date, la durée et la taille. Ouvrez-en un pour le rejouer : lecture, pause, de 1× à 8×, saut des
longues pauses, et accès à n’importe quel point. La relecture d’un bureau commence par l’image complète précédant le
point choisi.

* **Qui peut rejouer :** les administrateurs, tous les enregistrements. Les membres d’un groupe disposant de
  l’autorisation `recordings`, les enregistrements des appareils auxquels ils ont actuellement accès ; les
  enregistrements d’appareils supprimés, uniquement les administrateurs. Cette autorisation est indépendante de toutes
  les autres : pouvoir ouvrir des terminaux ne permet à personne de les regarder.
* **Enregistrements d’une approbation :** un terminal ou un bureau ouvert avec une approbation de terminal ou de bureau
  enregistré conserve l’ID de l’approbation. La page de la demande renvoie à ses enregistrements, pour les personnes
  autorisées à les rejouer (le demandeur uniquement avec l’autorisation `recordings`).
* **Qui peut supprimer :** les administrateurs. Un enregistrement encore en cours ne peut pas être supprimé. Les
  fichiers d’un enregistrement de bureau sont supprimés en premier, puis sa ligne ; si le stockage ne répond pas, il
  disparaît immédiatement de la liste et ses fichiers sont supprimés plus tard.
* **Journal d’audit :** chaque relecture depuis le début, et une entrée par personne et par enregistrement par tranche
  de 30 minutes pour les autres parties, chaque suppression, les suppressions dues à la durée de conservation, le début
  de chaque enregistrement, et l’enregistrement d’un bureau qui a échoué avant la fin de sa session. Ces entrées ne sont
  écrites que tant que le journal d’audit du serveur est activé ; sur un serveur auto-hébergé, vérifiez
  `enable_audit_log` dans `[api]` avant de vous y fier.
* **Jetons d’API :** un jeton agit en tant que son utilisateur, avec les autorisations et les appareils actuels de
  celui-ci. Un jeton en lecture seule peut rejouer ; la suppression nécessite un jeton en lecture et écriture.

### Sceau {#seal}

Lorsqu’un enregistrement se termine, le serveur le scelle : qui, quel appareil et quel compte, quand, comment il s’est
terminé, combien de blocs et d’octets, et un hachage chaîné sur ses blocs, chiffré avec la clé propre à
l’enregistrement. La relecture affiche **Scellé** lorsque l’enregistrement correspond toujours à son sceau, et
**Incomplet ou modifié** dans le cas contraire, par exemple lorsqu’une ligne ou un bloc a été modifié ou supprimé dans
la base de données. Un enregistrement dont le serveur s’est arrêté avant la fin n’a pas de sceau et affiche **Non
scellé**. C’est aussi le cas d’un enregistrement dont le sceau a été supprimé dans la base de données : une session
terminée normalement, dont l’enregistrement n’est pas scellé, mérite un examen.

Le sceau d’un enregistrement de bureau couvre sa liste de parties, avec la balise d’authentification de chacune. Lors de
la relecture, chaque partie est lue depuis le stockage, vérifiée par rapport à sa balise et ouverte avec la clé de
l’enregistrement ; une partie manquante, modifiée, tronquée ou provenant d’un autre enregistrement ou d’une autre
organisation n’est pas affichée, et la relecture la signale, ainsi que ce qui suit jusqu’à la prochaine image complète.

Le sceau révèle les modifications effectuées via la base de données. Il n’arrête pas une personne qui contrôle le
serveur : avec la clé du coffre-fort, elle peut modifier un enregistrement et le sceller de nouveau. Copiez les
enregistrements qui doivent valoir comme preuve vers un stockage que les administrateurs du serveur ne peuvent pas
modifier.

### Qui peut lire les enregistrements sur Procy hébergé {#who-can-read-recordings-on-hosted-procy}

Les administrateurs de l’organisation, et ses membres disposant de l’autorisation `recordings` comme ci-dessus. Les
opérateurs de Procy n’ont aucun moyen de lister ou de rejouer les enregistrements d’une organisation dans leurs outils.
Un opérateur peut se faire administrateur d’une organisation : cela apparaît dans les membres et le journal d’audit de
l’organisation, et chaque relecture figure dans le journal d’audit comme celle de n’importe qui. Lorsque les clés du
coffre-fort proviennent d’un service de gestion de clés, comme dans un cluster configuré ainsi, la base de données
seule, ou une copie de celle-ci, ne révèle pas les enregistrements.

La relecture traite l’enregistrement comme non fiable : les liens qu’il contient ne sont pas ouverts, il ne peut ni
écrire dans votre presse-papiers ni modifier le titre de la fenêtre, et rien de ce que vous tapez n’est transmis nulle
part.

## États {#states}

| État | Signification |
| --- | --- |
| recording | La session est en cours. |
| complete | Enregistré jusqu’à la fin. |
| truncated | Il a atteint sa taille maximale ; la suite manque. |
| failed | Il n’a pas pu être stocké ; la suite manque. |
| interrupted | Son serveur s’est arrêté sans le fermer, par exemple lors d’un plantage. Au plus les 5 dernières secondes manquent (10 pour un bureau). |

Un serveur arrêté ou mis à niveau normalement ferme d’abord ses enregistrements. Les terminaux ouverts se ferment alors, comme toujours.

## Stockage, limites et suppression {#storage-limits-and-deletion}

Les enregistrements sont conservés dans la base de données du serveur : `recordings.db` dans le répertoire de données
d’un serveur autonome, la base de données Postgres d’un cluster. N’importe quel nœud d’un cluster peut rejouer n’importe
quel enregistrement. La sortie est compressée et stockée en blocs de 64 Kio au plus, au moins toutes les 5 secondes ; un
bloc contient au plus 4 Mio de sortie, de sorte qu’une sortie qui se compresse très bien produit peu de blocs. La sortie
d’un terminal se compresse bien : une heure de travail typique occupe de 50 à 500 Ko, et l’affichage d’un journal de 100
Mo environ 15 Mo ; 64 Mo de `yes` occupent 17 blocs et environ 350 Ko.

* **Par session :** 50 Mo stockés par défaut, et 1 Go de sortie avant compression. Au-delà de l’un ou l’autre,
  l’enregistrement est tronqué : avec **Obligatoire**, la session se termine.
* **Par organisation :** 1 Go stocké par défaut. Chaque bloc compte un demi-kilo-octet de plus que ce qu’il stocke, pour
  le coût d’une ligne. Lorsque l’espace est plein, les sessions obligatoires ne peuvent pas démarrer et les autres ne
  sont pas enregistrées jusqu’à ce que des enregistrements soient supprimés ou que la durée de conservation soit
  raccourcie.

Sur procy.sh, les limites sont de 25 Mo par session et de 250 Mo par organisation.

Les enregistrements de bureau sont comptés à part des terminaux, avec leurs propres limites : 1 Go par session et 10 Go
par organisation par défaut. Chaque partie compte 256 octets de plus que ce qu’elle stocke. Au-delà de la moitié de sa
limite, un enregistrement de bureau prend une image toutes les 2 secondes au plus, au-delà de 80 % toutes les 5
secondes, de sorte qu’un écran qui change en permanence atteint la limite plus tard. Une heure de bureau occupe de
quelques Mo (travail de bureau) à quelques centaines de Mo (vidéo ou défilement constant).

Chaque enregistrement est chiffré avec une clé qui lui est propre (AES-256-GCM), et cette clé avec la clé du coffre-fort
de l’organisation. Sur un serveur auto-hébergé doté d’un coffre-fort à phrase secrète, aucun enregistrement ne peut être
fait ni rejoué tant que le coffre-fort est verrouillé : avec **Obligatoire**, les terminaux ne démarrent alors pas.

Supprimer un enregistrement, à la main ou du fait de la durée de conservation, supprime ses blocs et sa clé (ainsi que
les fichiers d’un enregistrement de bureau). Un serveur autonome écrase immédiatement l’espace qu’ils occupaient dans
`recordings.db`. Postgres le libère à son prochain vacuum, qui s’exécute de lui-même. Les sauvegardes de la base de
données conservent un enregistrement jusqu’à l’expiration de ces sauvegardes.

Le serveur compte ce que chaque organisation stocke au fil de l’écriture et de la suppression des enregistrements, et
vérifie ce décompte par rapport aux enregistrements eux-mêmes toutes les heures ; un écart est corrigé et consigné.

### Un recordings.db endommagé {#a-damaged-recordingsdb}

Un serveur autonome dont le `recordings.db` ne peut pas être ouvert démarre quand même, car il assure aussi l’accès à
distance. Il fonctionne alors sans enregistrements : rien n’est enregistré ni rejoué, les paramètres ne peuvent pas être
modifiés, son journal affiche `RECORDINGS ARE UNAVAILABLE` avec la raison, et les paramètres d’enregistrement de
l’organisation affichent le problème.

Les terminaux ne sont refusés que là où l’enregistrement ne doit pas être omis. Le serveur conserve une copie du mode de
chaque organisation, avec la date à laquelle il a été choisi, à côté de la base de données : `recording-modes.json`,
écrit à chaque modification d’un paramètre et toutes les heures, et toutes les minutes tant que son écriture échoue (les
paramètres l’affichent aussi). Lorsque la base de données est illisible :

| La copie indique | Terminaux |
| --- | --- |
| Obligatoire | refusés |
| Activé | ouverts, non enregistrés, avec un avertissement |
| Désactivé, ou l’organisation n’y figure pas | ouverts, comme avant |
| rien : la copie est absente ou endommagée | refusés, car le mode ne peut pas être connu |

Une copie absente ne signifie « désactivé » que lorsque `recordings.db` n’a jamais été utilisé : il n’existait pas, est
vide, ou n’a jamais reçu ses tables (sa création a échoué, par exemple sur un disque plein). Un serveur écrit une copie
vide avant de créer `recordings.db` pour la première fois.

Pour récupérer, restaurez `recordings.db` à partir d’une sauvegarde, ou déplacez-le ailleurs pour repartir sans
enregistrements, puis redémarrez le serveur. Avant d’accepter un terminal, le serveur compare la base de données avec la
copie : pour chaque organisation, le mode choisi en dernier l’emporte ; ni une nouvelle base de données ni une
sauvegarde plus ancienne ne désactivent donc **Obligatoire**, et une modification effectuée après la sauvegarde n’est
pas annulée. Lorsqu’ils ne peuvent pas être départagés par la date, le mode le plus strict l’emporte. Un mode rétabli de
cette façon figure dans le journal (`RECORDING MODE RESTORED`) et dans le journal d’audit.

Ce contre quoi la copie ne protège pas : **supprimer à la fois** `recordings.db` et `recording-modes.json`, ou revenir à
une version du serveur antérieure à l’enregistrement, fait repartir toutes les organisations sur **Désactivé**.
Conservez les deux fichiers dans vos sauvegardes, et vérifiez le paramètre après un tel changement.

## Paramètres du serveur {#server-settings}

Les serveurs auto-hébergés peuvent modifier les limites dans `rportd.conf` :

```toml
[recordings]
  ## Ce serveur n’enregistre rien. Les organisations qui exigent l’enregistrement n’obtiennent aucun terminal ici ;
  ## les enregistrements faits auparavant peuvent toujours être rejoués et supprimés.
  #disabled = false
  ## Le maximum qu’un enregistrement stocke, en Mio.
  #max_session_mb = 50
  ## Le maximum de sortie d’une session qui est enregistré, en Mio, avant compression.
  #max_session_output_mb = 1024
  ## Le maximum que stockent tous les enregistrements d’une organisation, en Mio.
  #max_organization_mb = 1024
  ## La durée maximale pendant laquelle une organisation peut conserver ses enregistrements, en jours.
  #max_retention_days = 3650
  ## La durée de conservation d’une organisation qui n’en a pas choisi, en jours.
  #default_retention_days = 90
  ## La durée de conservation minimale qu’une organisation peut choisir, en jours : ce que vos règles imposent de conserver.
  #min_retention_days = 1
  ## Images d’un bureau par seconde au maximum : de 0.1 à 2.
  #desktop_rate = 1
  ## Le maximum qu’un enregistrement de bureau stocke, en Mio.
  #max_desktop_session_mb = 1024
  ## Le maximum que stockent tous les enregistrements de bureau d’une organisation, en Mio.
  #max_desktop_organization_mb = 10240
  ## La mémoire que peuvent occuper tous les enregistrements de bureau de ce serveur, en Mio. Par défaut : un quart de la
  ## mémoire de la machine, 256 au minimum.
  #desktop_memory_mb = 0
```

### Où sont conservés les enregistrements de bureau {#where-desktop-recordings-are-kept}

Serveur 0.38.0 et ultérieur. Les enregistrements de bureaux à distance ne sont pas conservés dans la base de données :
une heure peut occuper des centaines de Mo. Chaque partie est chiffrée avec la clé propre à l’enregistrement avant
d’être écrite ; quiconque peut lire le stockage ne voit donc que des fichiers chiffrés.

```toml
[recordings]
  ## "directory", "gcs" ou "none".
  #desktop_store = "directory"
  ## Pour "directory" : un chemin absolu.
  #desktop_directory = "/var/lib/rport/desktop-recordings"
  ## Pour "gcs" : le bucket.
  #desktop_bucket = "<bucket>"
```

* **Un répertoire** est la valeur par défaut sur un serveur autonome : `desktop-recordings` dans le répertoire de
  données. Les fichiers et répertoires sont créés lisibles uniquement par l’utilisateur du serveur.
* **Un cluster** (`[storage] backend = "postgres"`) ne conserve aucun enregistrement de bureau tant qu’aucun stockage
  n’est défini. Avec `"directory"`, définissez `desktop_directory`, et donnez à chaque nœud le même répertoire partagé à
  ce chemin, par exemple un montage NFS. Le stockage contient un ID aléatoire (le fichier `store-id`), créé par le
  premier nœud qui le cherche, afin de repérer un nœud qui ne partage pas le répertoire.
* **Un bucket Google Cloud Storage** (`"gcs"`) : le serveur utilise le compte de service propre à la machine et ne
  stocke aucune clé. Le compte a besoin de `storage.objects.create`, `get`, `list` et `delete` sur le bucket, par
  exemple avec le rôle Storage Object User. Gardez le bucket privé.

Le serveur écrit une partie au plus toutes les 10 secondes tant que l’écran change, et plus souvent seulement lorsque
plus de 2 Mio changent en 10 secondes : environ 360 écritures par heure enregistrée, environ 600 pendant un défilement
sans pause, aucune lorsque rien ne change. Dans un bucket, cela représente au plus quelques dixièmes de centime par
heure enregistrée en opérations d’écriture. Toutes les 6 heures, un nœud liste le stockage pour supprimer les fichiers
qu’aucun enregistrement ne référence (au bout d’un jour) et terminer les suppressions restées en suspens.

Lorsqu’une organisation est supprimée, les fichiers de ses enregistrements de bureau sont supprimés avant ses lignes.

Au démarrage, le serveur écrit, lit et supprime un fichier de test dans le stockage. Si cela échoue, il consigne une
erreur qui indique ce qui a échoué, et les bureaux ne peuvent pas être enregistrés sur ce serveur tant que le problème
n’est pas corrigé et le serveur redémarré.

L’enregistrement d’un bureau occupe de la mémoire pendant qu’il tourne : jusqu’à environ 100 Mio pour du 1920x1080 et
315 Mio pour du 3840x2160, la majeure partie uniquement pendant l’arrivée d’une image aussi grande que l’écran. En
mesure, un bureau de 1920x1080 occupait environ 40 Mio, trois environ 105 Mio, et un de 4096x2160 environ 140 Mio. Le
serveur réserve le maximum pour chaque bureau qu’il enregistre, le restitue à la fin de l’enregistrement (y compris un
enregistrement qui échoue alors que son bureau reste ouvert), et n’enregistre pas plus que ce qui tient dans
`desktop_memory_mb` : un serveur doté de 2 Go de mémoire enregistre par défaut cinq bureaux de 1920x1080 simultanément.
Un écran plus grand que 4096x2160 (plus que ce que demande le site web) n’est pas enregistré.

Toutes les minutes, chaque nœud d’un cluster écrit l’ID de son stockage dans la base de données et le compare aux ID
écrits par les autres nœuds actifs. Un nœud qui n’en écrit aucun (tout juste démarré, stockage ayant échoué à sa
vérification, pas de stockage, ou version 0.37) ne compte pas. Lorsque les ID diffèrent, par exemple avec un nœud ajouté
plus tard avec son propre répertoire, les nœuds qui voient le stockage vu par la majorité des nœuds continuent
d’enregistrer ; en cas d’égalité, le choix se porte sur un stockage, de la même façon sur chaque nœud. Les autres
consignent de quels nœuds ils diffèrent, n’enregistrent aucun bureau et n’ouvrent aucun bureau qui doit être enregistré,
jusqu’à ce que le problème soit corrigé. Si la base de données ne répond pas, un nœud conserve sa dernière réponse.

Dans un cluster, mettez à jour chaque nœud avant d’activer l’enregistrement : les nœuds d’une version plus ancienne
n’enregistrent pas, et ne refusent pas les terminaux ou bureaux qui doivent être enregistrés. Le paramètre des bureaux
ne peut pas être activé tant qu’un nœud exécute une version antérieure, ou qu’un nœud voit un autre stockage. Un nœud
qui n’exécute que le processus de l’API ne figure pas parmi les nœuds actifs et ne peut donc pas être comparé :
donnez-lui le même stockage. Un terminal reste sur le nœud qui l’a ouvert ; avec l’affinité de session du répartiteur de
charge, une connexion interrompue y revient (voir [le terminal](/docs/remote-access/terminal/)).
