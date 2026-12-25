---
title: "Demandes d’accès : approuver l’accès aux appareils"
weight: 13
slug: access-requests
source_hash: a92503241853b4ccdab5af53b17a5666f65b6048c8002ba5260f56ec17419a4c
---
{{< toc >}}

Les demandes d’accès permettent à un site de décider quand quelqu’un peut atteindre ses appareils. Activez-les pour un [groupe d’appareils](/docs/devices/client-groups/) (un « client group » dans l’API), désignez le groupe d’utilisateurs dont les membres approuvent, et dès lors les personnes qui ne sont pas administrateurs n’atteignent ces appareils que tant qu’un membre de ce groupe a approuvé une demande : pour une durée fixée, pour un motif qu’elles ont indiqué, et avec chaque étape consignée dans le journal d’audit.

Cela convient aux appareils qu’un fournisseur ou une équipe de support entretient mais qui appartiennent au site, par exemple des machines dans une usine ou une agence bancaire : le fournisseur garde son compte et ses droits habituels, et le site garde la main sur le moment où il s’en sert.

## L’activer pour un groupe d’appareils {#turn-it-on-for-a-client-group}

Les administrateurs ouvrent **Paramètres → Groupes d’appareils**, modifient un groupe et activent **Approbation requise** avec :

- **Qui approuve** : le groupe d’utilisateurs dont les membres statuent sur les demandes. Les administrateurs peuvent toujours statuer eux aussi. Laissez ce champ vide et seuls les administrateurs statuent.
- **Approbation la plus longue** : la durée maximale qu’une approbation peut accorder, de 5 minutes à 7 jours (4 heures si vous ne la modifiez pas).
- **Sessions enregistrées uniquement** (facultatif) : les approbations des appareils du groupe autorisent un terminal enregistré dans le navigateur, un bureau à distance enregistré sur le site web, ou les deux, et rien d’autre. Voir [Terminal enregistré uniquement](#recorded-terminal-only) et [Bureau à distance enregistré uniquement](#recorded-remote-desktop-only).

Les groupes sans ce paramètre se comportent exactement comme avant. Un appareil qui appartient à plusieurs groupes dotés du paramètre n’a besoin que d’une seule approbation ; c’est la plus courte des approbations les plus longues de ces groupes qui s’applique, et seule une personne membre du groupe d’approbateurs de chacun d’eux (ou un administrateur) peut statuer. Seules ces personnes reçoivent l’e-mail.

Seuls les administrateurs voient qui sont les approbateurs d’un groupe et qui a défini le paramètre ; les autres voient quels groupes nécessitent une approbation et pour quelle durée au maximum.

### Faire correspondre le groupe sur ce que l’appareil ne peut pas changer {#match-the-group-on-something-the-device-cant-change}

Les groupes d’appareils sélectionnent les appareils d’après ce que ceux-ci indiquent sur eux-mêmes (nom, nom d’hôte, système d’exploitation, adresses, version du client) ou d’après ce que Procy conserve (ID client, identifiants d’appareil, tags et libellés). Un accès à l’appareil entier (un shell, des commandes, une approbation pour SSH ou le bureau à distance) permet de modifier ce qu’un appareil indique, par exemple son nom d’hôte. Les tags et libellés sont [conservés par Procy](/docs/devices/attributes/) : le fichier d’attributs de l’appareil ne les définit qu’à sa première connexion, et le modifier ensuite ne change rien. Pour un groupe qui nécessite une approbation, **faites correspondre sur les ID clients, les identifiants d’appareil, les tags ou les libellés**, et non sur le nom, le nom d’hôte, le système d’exploitation, les adresses ou la version. L’éditeur de groupes d’appareils avertit lorsqu’un groupe qui nécessite une approbation ne fait correspondre que sur ce que les appareils indiquent.

Procy ne laisse pas un tel changement sortir un appareil du groupe. Dès qu’un appareil a correspondu à un groupe qui nécessite une approbation, il continue d’en nécessiter une selon le paramètre de ce groupe, même lorsque ce qu’il indique ne correspond plus, jusqu’à ce qu’un administrateur le libère. Cela vaut à travers les reconnexions, les redémarrages du serveur et les nœuds, pour un appareil qui était hors ligne au moment du changement, et pour un appareil supprimé qui revient avec le même ID client. Le serveur enregistre ce à quoi un appareil correspond lorsqu’il se connecte, avant d’ouvrir un port public et toutes les minutes ; un appareil qui entre dans un groupe puis en ressort entre deux de ces vérifications est donc lui aussi retenu.

Les identifiants de l’appareil (son ID d’authentification client) le retiennent également. Une personne disposant des droits root sur un appareil retenu pourrait démarrer le client sous un nouvel ID client avec les mêmes identifiants, comme un appareil qui ne correspond à rien, et un appareil réinstallé sous un nouvel ID client se connecte de la même façon. Un appareil ajouté plus tard avec les identifiants d’un appareil de ce groupe est retenu jusqu’à ce qu’un administrateur le libère : c’est le cas de chaque ID client qui se connecte pour la première fois avec ces identifiants après que l’appareil est devenu membre, dès sa première vérification. Des identifiants que d’autres appareils utilisaient déjà lorsque l’appareil a rejoint le groupe ne retiennent personne : Procy ne peut pas distinguer ces appareils. Donnez à chaque appareil d’un groupe qui nécessite une approbation ses propres identifiants. **Ajouter un appareil** sur le site web le fait : il crée de nouveaux identifiants pour chaque appareil. Des identifiants sont partagés lorsque vous installez avec des identifiants existants (**Installer** sur des identifiants dans Identifiants d’appareil), lorsque vous utilisez l’unique `auth =` de la configuration du serveur (voir [authentification des clients](/docs/self-hosting/client-authentication/)), ou lorsque vous installez de nombreux appareils à partir d’un script avec les mêmes identifiants. L’éditeur de groupes d’appareils vous le rappelle lorsque vous activez l’approbation. Plusieurs appareils retenus par les mêmes identifiants peuvent être libérés ensemble dans l’éditeur de groupes d’appareils.

Toutes les minutes, le serveur recherche les appareils qui ne correspondent plus à un groupe dans lequel ils sont retenus, ou qui sont retenus par des identifiants. Il consigne chacun d’eux dans le journal d’audit (`client.access_request` `hold`, 10 entrées par jour au plus par appareil et par groupe, pour un appareil qui ne cesse de basculer) et envoie un e-mail aux administrateurs à ce sujet : un e-mail par vérification listant les appareils, et chaque appareil et groupe au plus une fois par jour. Les administrateurs voient ces appareils dans l’éditeur de groupes d’appareils et sur la carte **Accès** de l’appareil (« ne correspond plus au groupe et nécessite toujours une approbation »), avec **Libérer** : l’appareil ne nécessite ensuite une approbation dans ce groupe que tant qu’il y correspond. La libération est consignée sous `release`. Un appareil qui correspond de nouveau au groupe n’a pas besoin d’être libéré.

Ce que les administrateurs modifient eux-mêmes prend effet immédiatement, sans libération, partout où Procy peut le distinguer d’un changement effectué par l’appareil :

- **modifier les règles du groupe** : un appareil qui correspondait aux anciennes règles et ne correspond pas aux nouvelles quitte le groupe. Un appareil qui avait déjà cessé de lui-même de correspondre aux anciennes règles reste retenu ;
- **les tags et libellés qu’un administrateur modifie sur le site web ou via l’API** : l’appareil quitte les groupes auxquels il correspondait avant le changement et ne correspond plus après ;
- **désactiver le paramètre, ou supprimer le groupe** : tous les appareils le quittent. Le réactiver repart des appareils qui correspondent à ce moment-là.

Ces deux modifications consignent les appareils qu’elles libèrent dans le journal d’audit sous `release`. Tout autre motif qui fait qu’un appareil cesse de correspondre, comme un nouveau nom, un nouveau nom d’hôte ou une nouvelle adresse, compte comme un changement effectué par l’appareil.

Par Procy lui-même, une personne qui n’est pas administrateur ne peut pas modifier les tags ou libellés d’un appareil de sorte qu’il quitte un groupe qui nécessite une approbation : le serveur refuse la modification. La liste propre des groupes d’utilisateurs de l’appareil, ses identifiants d’appareil, les groupes d’appareils et le déplacement d’un appareil vers une autre organisation sont réservés aux administrateurs.

Un groupe qui fait correspondre sur l’état de connexion nécessite toujours une approbation pour ses appareils lorsqu’ils sont hors ligne. Les demandes d’accès ne tiennent pas compte de l’état de connexion ; un groupe dont la seule règle est l’état de connexion couvre donc tous les appareils de l’organisation : l’éditeur de groupes d’appareils avertit à ce sujet.

Sur un serveur à plusieurs nœuds, mettez à jour chaque nœud et accordez au rôle des appareils son nouveau droit avec `rportd migrate --grant-device-to` (voir [Postgres](/docs/self-hosting/postgres/#upgrades)) avant d’activer le paramètre : d’ici là, le serveur refuse de l’enregistrer, car un nœud incapable de le lire ne le vérifierait pas. Le serveur apprend en une minute environ que le dernier nœud a été mis à jour ; les nœuds d’une version antérieure ne vérifient pas les approbations et n’enregistrent pas ce à quoi correspondent les appareils.

Les processus des appareils servent les appareils de toutes les organisations ; le droit du rôle des appareils prend donc l’organisation en argument : il lit quels groupes de clients d’une organisation nécessitent une approbation et si un appareil est retenu, et il enregistre qu’un appareil correspond à un tel groupe. Il ne lit jamais les demandes ni les approbations, ne met jamais fin à une appartenance et ne libère jamais un appareil. Un processus d’appareil compromis pourrait tout au plus faire nécessiter une approbation à des appareils d’une autre organisation, jusqu’à ce qu’un administrateur les libère.

## Ce qui nécessite une approbation {#what-needs-an-approval}

Pour une personne qui n’est pas administrateur, sur un appareil qui nécessite une approbation, le serveur vérifie qu’une approbation est en cours avant chacune des actions suivantes :

- les sessions à distance dans le navigateur (terminal, bureau à distance, VNC), les lecteurs et le panneau des fichiers ;
- `procy connect` et tout ce qui repose dessus (`procy ssh`, `procy scp`, `procy rdp`, `procy forward`, `procy mount`) ;
- les commandes, scripts et éléments de la bibliothèque exécutés sur l’appareil, et les envois de fichiers vers celui-ci ;
- les paramètres de tunnel de l’appareil et les autres actions sur l’appareil ;
- les valeurs conservées dans le coffre-fort pour l’appareil (ses mots de passe) : une personne qui n’est pas administrateur ne les voit, ne les modifie ou ne les ajoute qu’avec une approbation de l’appareil entier. Les valeurs qui ne concernent aucun appareil, et celles des autres appareils, restent comme avant. Tant qu’un groupe de clients de l’organisation nécessite une approbation, les valeurs conservées pour un appareil qui n’existe plus sont réservées aux administrateurs, si l’appareil était retenu dans un groupe ou faisait l’objet d’une demande ; celles des autres appareils restent comme avant.

Les personnes voient toujours l’appareil dans leur liste et ses détails, afin de pouvoir demander l’accès. Rien d’autre ne change pour elles : une approbation n’ouvre que ce que leurs droits habituels et leur accès aux appareils permettent déjà ; elle n’ajoute jamais de droits.

Une approbation portant sur un service permet à son titulaire de se connecter à ce service, y compris avec un mot de passe enregistré pour l’appareil, mais pas d’enregistrer un mot de passe ni d’accepter une clé d’hôte pour l’appareil : cela nécessite une approbation de l’appareil entier. Cela inclut la première clé d’hôte (ou le premier certificat de bureau à distance) que Procy voit pour un service : une approbation d’un seul service ne peut pas lui faire confiance, la session s’arrête donc et l’indique. Faites d’abord se connecter un administrateur une fois à l’appareil, pour que Procy connaisse la clé, ou demandez l’appareil entier. Une approbation pour SSH ou le bureau à distance équivaut en pratique à un accès à l’appareil entier, puisqu’elle donne un shell ou un bureau sur l’appareil.

Certaines fonctions ne peuvent pas vérifier d’approbation ; elles sont donc refusées sur les appareils qui en nécessitent une :

- **Les tunnels publics** (un port sur le serveur ouvert à toute personne figurant dans son ACL, connectée ou non) sont désactivés pour ces appareils, pour tout le monde, administrateurs compris, de même que les tunnels demandés par la configuration propre d’un appareil. Activer le paramètre ferme ceux qui sont déjà ouverts (la réponse les liste), et le serveur ferme en moins d’une minute ceux qui s’ouvrent plus tard, par exemple lorsqu’un appareil rejoint le groupe. Chacun figure dans le journal d’audit sous `client.tunnel` `delete` avec le motif `access_requests`. Utilisez plutôt `procy forward` ou `procy connect`, qui vérifient l’approbation à chaque connexion.
- **Les planifications** créées par des personnes qui ne sont pas administrateurs ne peuvent pas cibler ces appareils, et une planification qui en atteint un est refusée au moment où elle devrait s’exécuter et en consigne la raison.

Les [tunnels entre appareils](/docs/remote-access/tunnels-between-devices/) mis en place par des administrateurs continuent de fonctionner : il s’agit d’une connexion permanente entre deux appareils, et non de l’usage d’une personne. Mais quiconque atteint l’entrée d’un tunnel atteint le service situé derrière un appareil qui nécessite une approbation sans rien demander. Activer le paramètre liste ces tunnels (`doors_into_devices`), et Procy affiche un avertissement sur ceux-ci et lorsque vous en créez un nouveau. Examinez-les. Un tunnel avec [basculement](/docs/remote-access/tunnels-between-devices/#failover-several-entry-or-exit-devices) est listé dès que l’un de ses appareils de sortie nécessite une approbation, y compris un appareil supplémentaire (`exit_client_ids`).

Les administrateurs conservent leur accès sans demande, à l’exception des tunnels publics.

## Terminal enregistré uniquement {#recorded-terminal-only}

Une approbation peut porter sur un **terminal enregistré uniquement**. Avec elle, la personne peut ouvrir le terminal de l’appareil dans le navigateur, et rien d’autre sur l’appareil : ni panneau des fichiers, ni commandes, scripts, éléments de la bibliothèque, planifications, envois de fichiers, lecteurs, bureau à distance ou VNC, ni `procy connect` (ni `procy ssh`, `procy scp`, `procy forward`, `procy mount`), ni tunnels, ni valeurs du coffre-fort de l’appareil, ni affichage ou enregistrement d’un mot de passe, ni confiance accordée à une nouvelle clé d’hôte, ni le script qui ajoute une clé SSH. Le terminal peut se connecter avec un mot de passe enregistré pour l’appareil, sans l’afficher, ou avec la clé SSH personnelle de la personne, comme n’importe quel terminal. Une approbation de l’appareil entier permet au terminal enregistré d’atteindre tout serveur SSH accessible depuis l’appareil dont un administrateur a déjà approuvé la clé d’hôte pour cet appareil ; une approbation pour un serveur SSH, uniquement ce serveur.

Le terminal est toujours [enregistré](/docs/remote-access/session-recording/), quel que soit le paramètre d’enregistrement de l’organisation, même lorsqu’il est sur **Désactivé**. Si l’enregistrement ne peut pas démarrer (le coffre-fort est verrouillé, l’espace des enregistrements est plein, leur stockage ne répond pas), le terminal ne démarre pas ; si l’enregistrement s’arrête, le terminal se ferme. Un enregistrement conserve l’ID de l’approbation, et la page de la demande renvoie à ses enregistrements pour les personnes autorisées à les rejouer.

Demandez-le sur la page de l’appareil (**Demander l’accès**, puis **Terminal enregistré uniquement**), pour l’appareil entier ou pour un serveur SSH. Un approbateur qui reçoit une demande portant sur l’appareil entier peut l’approuver en terminal enregistré uniquement ; jamais l’inverse. Un groupe d’appareils peut l’exiger (**Terminal enregistré uniquement** dans son paramètre) : chaque demande pour ses appareils porte alors sur un terminal enregistré. Les demandes portant sur l’appareil qui sont en attente ou en cours sur ses appareils sont réécrites en terminaux enregistrés lorsque le paramètre est enregistré, et en moins d’une minute pour un appareil qui rejoint le groupe plus tard ; chacune figure dans le journal d’audit sous `narrow`, par `(procy-server)`, et la personne le voit sur la page de l’appareil. Désactiver de nouveau le paramètre ne les élargit pas : les personnes refont une demande. Un appareil qui appartient à plusieurs groupes y est soumis dès que l’un d’eux l’exige.

Une personne qui détient à la fois une approbation de l’appareil et une approbation de terminal enregistré obtient la plus large des deux, sauf si un groupe exige des terminaux enregistrés. Lorsque l’approbation la plus large prend fin et que seule celle du terminal enregistré subsiste, un terminal ouvert sous l’approbation la plus large se ferme (il n’était pas enregistré) ; ouvrez-en un nouveau.

Sachez ce que cela fait et ne fait pas. Cela limite les accès via Procy à un seul terminal enregistré. Un enregistrement montre l’écran, pas tout ce qui est fait : une personne disposant d’un shell sur l’appareil peut lancer d’autres programmes, garder des choses hors de l’écran ou ouvrir son propre accès depuis l’appareil, ce que Procy ne voit pas. Le terminal dans le navigateur passe par le serveur Procy, qui voit ce qu’il affiche : c’est ainsi qu’il est enregistré. Les administrateurs conservent leur accès sans demande, comme partout ailleurs sur cette page.

Sur un serveur à plusieurs nœuds, les approbations de terminal enregistré, et les groupes qui les exigent, ne peuvent être utilisés qu’une fois que tous les nœuds exécutent cette version : d’ici là, le serveur répond `409` (`ERR_CODE_NODES_UPDATING`), comme pour le paramètre lui-même. Un nœud d’une version antérieure lit une approbation de terminal enregistré comme une absence d’approbation, y compris une approbation réécrite parce qu’un groupe l’exige ; revenir en arrière n’élargit donc jamais une approbation. Une version antérieure ne connaît pas le paramètre lui-même : les nouvelles demandes portant sur l’appareil y redeviennent des demandes de l’appareil entier. Les approbations de terminal enregistré restent dans une base de données Postgres, où une version antérieure ne les lit pas ; le retour à une version antérieure avec SQLite les supprime.

## Bureau à distance enregistré uniquement {#recorded-remote-desktop-only}

Une approbation peut porter sur un **bureau à distance enregistré uniquement** : la personne peut ouvrir le [bureau à distance](/docs/remote-access/remote-desktop/) de l’appareil sur le site web, enregistré, et rien d’autre sur l’appareil. Cela exclut, comme pour un terminal enregistré, le terminal, les fichiers, les commandes, les scripts, les planifications, les envois de fichiers, les lecteurs, les valeurs du coffre-fort, les tunnels, `procy connect`, `procy rdp` et `procy forward` : ces connexions sont chiffrées jusqu’à l’appareil, Procy ne peut donc pas les enregistrer. VNC n’est pas enregistré non plus : il est refusé avec un message qui l’indique. Le presse-papiers est désactivé dans les deux sens, puisqu’il n’est pas enregistré : rien n’est copié vers le bureau ni collé depuis celui-ci. Le son fonctionne et n’est pas enregistré ; les lecteurs et l’impression sont désactivés. Le bureau peut se connecter avec un mot de passe enregistré pour l’appareil, sans l’afficher, ou avec un mot de passe que la personne saisit ; faire confiance à un nouveau certificat reste réservé à un administrateur.

Le bureau est toujours [enregistré](/docs/remote-access/session-recording/#remote-desktops), quel que soit le paramètre de l’organisation, même lorsqu’il est sur **Désactivé**. Si l’enregistrement ne peut pas démarrer (le serveur n’a pas d’emplacement pour les enregistrements de bureau, le coffre-fort est verrouillé, l’espace des enregistrements est plein), le bureau ne s’ouvre pas et la personne en est informée, avant de se connecter ; si l’enregistrement s’arrête, le bureau se ferme. Il se ferme aussi à la fin de l’approbation.

Une approbation de **sessions enregistrées** autorise les deux : un terminal enregistré et un bureau à distance enregistré. Demandez-la sous **Terminal et bureau enregistrés uniquement**. Deux approbations de types différents pour le même appareil ne donnent pas plus que chacune d’elles : un terminal enregistré et un bureau enregistré n’autorisent que ces deux-là, et jamais un tunnel.

Un groupe d’appareils autorise des **terminaux enregistrés**, des **bureaux à distance enregistrés** ou **les deux** (son paramètre **Sessions enregistrées uniquement**). Une demande pour ses appareils est alors de ce type, ou d’une partie de celui-ci. Une approbation de l’appareil compte comme une approbation de ce type, et les demandes portant sur l’appareil qui sont en attente ou en cours sont réécrites dans ce type, comme pour les terminaux enregistrés. Un appareil qui appartient à plusieurs groupes obtient ce que tous autorisent : un groupe de terminaux enregistrés et un groupe de bureaux enregistrés n’autorisent rien ensemble, et la page de l’appareil l’indique. Lorsque les groupes d’un appareil n’autorisent aucun terminal enregistré, les approbations de terminal enregistré pour celui-ci prennent fin et leurs demandes sont annulées. Les groupes qui exigeaient des terminaux enregistrés avant cette version continuent d’exiger des terminaux enregistrés.

Les bureaux et sessions enregistrés ne peuvent être choisis que là où ils peuvent fonctionner maintenant : le serveur ouvre des bureaux à distance, les enregistre (l’enregistrement des bureaux n’est pas désactivé dans sa configuration), dispose d’un emplacement fonctionnel pour les conserver que tous les nœuds partagent, et tous les nœuds exécutent cette version. Sinon, le choix est grisé avec la raison, et l’API répond `409` (`desktop_recording_unavailable`). Les agents IA n’obtiennent rien d’aucune approbation enregistrée.

Un nœud en version 0.37 ou antérieure lit les approbations de bureau enregistré ou de sessions enregistrées comme une absence d’approbation, et un groupe de bureaux enregistrés, ou des deux, comme un groupe de terminaux enregistrés uniquement. Pour revenir en arrière, voir [Postgres](/docs/self-hosting/postgres/#going-back-from-038-to-037) et [SQLite](/docs/self-hosting/quick-start/#going-back-from-038-to-037).

## Demander l’accès {#ask-for-access}

Sur la page de l’appareil, **Demander l’accès** demande l’appareil entier ou un service sur celui-ci (un hôte et un port, comme le port du bureau à distance), ou bien un terminal enregistré, un bureau à distance enregistré ou les deux, pour une durée allant jusqu’à l’approbation la plus longue, avec un motif. Les approbateurs reçoivent un e-mail, si le serveur peut envoyer des e-mails (la section `[smtp]` de la configuration du serveur, voir [E-mails et messages 2FA](/docs/self-hosting/2fa-messaging/)), et la demande apparaît sur leur page **Demandes d’accès**.

Une seule demande ouverte à la fois par appareil et par service, 10 au plus en attente de décision et 30 par jour et par personne. Une demande sur laquelle personne ne statue dans les 24 heures expire. L’hôte du service doit être un nom d’hôte ou une adresse IP. Écrivez un nom d’hôte contenant des caractères hors ASCII sous sa forme punycode (`xn--…`), telle que le DNS la connaît. L’e-mail ne contient pas le motif : les approbateurs le lisent dans Procy.

## Approuver ou refuser {#approve-or-deny}

Les approbateurs ouvrent la demande dans Procy dans le navigateur, connectés, et l’approuvent ou la refusent. L’e-mail ne fait que renvoyer à la demande ; il ne peut rien approuver à lui seul, pas plus qu’un jeton d’API, un mot de passe envoyé avec la demande ou une session `procy login` : statuer exige toujours une personne connectée sur le site web. (Les sessions antérieures à cette version peuvent devoir se reconnecter.) Un approbateur peut accorder moins de temps que demandé, peut approuver une demande portant sur l’appareil en terminal ou bureau enregistré uniquement (et une demande de sessions enregistrées en l’un des deux), et peut ajouter un commentaire que le demandeur voit. Personne ne peut approuver sa propre demande.

L’approbation court à partir du moment où elle est accordée. Si, à ce moment-là, le demandeur n’est plus un utilisateur, ou n’a plus accès à l’appareil par ses groupes, elle ne peut pas être approuvée. Retirer quelqu’un plus tard met fin à son accès immédiatement, approbation ou non.

## Quand elle prend fin {#when-it-ends}

Une approbation prend fin :

- **à son heure de fin** : les sessions et les connexions `procy connect` qu’elle a ouvertes se ferment à ce moment-là, quel que soit le nœud sur lequel elles tournent. L’heure est tenue par la base de données ; elle reste donc valable lorsqu’un nœud redémarre ou que son horloge est un peu décalée ;
- **lorsqu’un approbateur la révoque, ou que le demandeur y met fin plus tôt** : les sessions ouvertes se ferment en moins d’une demi-minute ;
- **lorsque la personne perd l’accès** d’une autre manière, comme avant ;
- **lorsque l’utilisateur est supprimé ou renommé, ou que l’appareil est supprimé ou déplacé vers une autre organisation** : leurs demandes sont annulées et les approbations terminées, de sorte qu’un nouvel utilisateur portant le même nom, ou un appareil ayant le même ID, commence sans aucune. Le serveur vérifie aussi toutes les minutes les demandes et approbations d’appareils qui n’existent plus, par exemple supprimés pendant qu’un nœud était arrêté, et y met fin : uniquement lorsque la base de données indique que l’appareil n’existe pas, lors de deux vérifications espacées d’au moins une minute. Une vérification qui échoue ne met fin à rien.

Si le serveur ne peut pas vérifier une approbation à son heure de fin (la base de données ne répond pas), la session ou la connexion prend fin : elle n’est pas maintenue ouverte sur la foi d’une vérification qui ne peut pas trancher.

Une commande ou un script lancé pendant l’approbation n’est pas interrompu ; il s’exécute jusqu’à son propre délai d’expiration.

## Quand le paramètre ne peut pas être lu {#when-the-setting-cant-be-read}

Chaque vérification lit les paramètres des groupes de l’organisation. Si la base de données ne répond pas :

- si des paramètres ont été lus depuis le démarrage du nœud, il décide d’après les derniers qu’il a lus (et le consigne) ;
- si aucun n’a encore été lu, un appareil qui n’appartient à aucun groupe de clients ne peut pas nécessiter d’approbation et est autorisé ; pour un appareil d’un groupe, la vérification échoue comme toute vérification qui échoue : les sessions la réessaient, une demande reçoit la réponse `503` (`access_request_unknown`), et un tunnel public demandé par la configuration propre de l’appareil est ignoré et retenté toutes les 30 secondes.

Un nœud qui n’a encore rien lu ne connaît pas non plus les appareils retenus dans un groupe auquel ils ne correspondent plus : tant que sa base de données ne répond pas, un tel appareil, qui n’appartient désormais à aucun groupe de clients, y est autorisé. Un nœud lit les paramètres lors de sa première vérification ; cela ne concerne donc qu’un nœud qui a démarré pendant que sa base de données était indisponible, et seulement pour une personne qui pouvait encore s’y connecter.

Toutes les minutes, le serveur revérifie aussi ce qu’il a vérifié à l’activation du paramètre (tous les nœuds sur cette version, le droit accordé au rôle des appareils), et consigne une erreur bien visible pour chaque organisation dont le paramètre est activé alors que ce n’est pas le cas.

## Journal d’audit {#audit-log}

Chaque étape figure dans le journal d’audit sous `client.access_request` : `create`, `approve`, `deny`, `cancel`, `use` (la première fois qu’une approbation est utilisée), `end` (terminée plus tôt, à échéance, ou avec l’utilisateur ou l’appareil) et `expire` (une demande sur laquelle personne n’a statué). Ce que le serveur fait de lui-même est consigné sous le nom `(procy-server)`. Les modifications du paramètre de groupe sont consignées sous `update` et `delete`. Un appareil qui ne correspond plus à un groupe dans lequel il est retenu est consigné sous `hold`, et sa libération sous `release`, tous deux avec l’ID `member:{group_id}/{client_id}`.

## API {#api}

| Méthode et chemin                                                  | Ce qu’elle fait                                                                          |
|--------------------------------------------------------------------|------------------------------------------------------------------------------------------|
| `GET /api/v1/access-requests/policies`                             | les groupes de clients qui nécessitent une approbation (approbateurs et auteur du paramètre : administrateurs uniquement) |
| `PUT /api/v1/access-requests/policies/{group_id}`                  | l’activer ou le modifier (administrateurs) : `closed_public_tunnels`, `doors_into_devices` |
| `GET /api/v1/access-requests/doors`                                | les tunnels entre appareils menant à des appareils qui nécessitent une approbation (administrateurs) |
| `DELETE /api/v1/access-requests/policies/{group_id}`               | le désactiver (administrateurs)                                                          |
| `GET /api/v1/access-requests/held`                                 | les appareils qui ne correspondent plus à un groupe dans lequel ils sont retenus (administrateurs) |
| `POST /api/v1/access-requests/held/{group_id}/{client_id}/release` | libérer un appareil retenu (administrateurs) ; `409` tant qu’il correspond encore au groupe |
| `GET /api/v1/access-requests/devices`                              | les appareils que vous voyez et qui nécessitent une approbation, et votre approbation    |
| `GET /api/v1/access-requests/kinds`                                | les types d’approbation qui peuvent être choisis maintenant, et pourquoi pas les autres  |
| `GET /api/v1/access-requests?state=pending`                        | vos demandes et celles sur lesquelles vous pouvez statuer (`pending`, `active`, `all`)   |
| `POST /api/v1/access-requests`                                     | demander : `client_id`, `service` facultatif (`host`, `port`) et `kind`, `reason`, `minutes` |
| `GET /api/v1/access-requests/{id}`                                 | une demande                                                                              |
| `POST /api/v1/access-requests/{id}/approve`                        | approuver, connecté : `minutes`, `comment`, `kind` facultatifs (uniquement plus restreint) |
| `POST /api/v1/access-requests/{id}/deny`                           | refuser, connecté : `comment` facultatif                                                 |
| `POST /api/v1/access-requests/{id}/end`                            | annuler une demande en attente, ou mettre fin plus tôt à une approbation en cours        |

Une action refusée répond `403` avec le code d’erreur `access_request_required` ; trop de demandes répondent `429`. `kind` vaut `device` (par défaut), `recorded_terminal`, `recorded_desktop` ou `recorded_session` (les deux). Le champ `recorded_terminal_only` d’une règle exige des sessions enregistrées, et son `recorded_kind` indique lesquelles (`recorded_terminal` s’il est vide) ; un client qui n’envoie que `recorded_terminal_only` conserve le type. Les enregistrements d’une approbation sont listés par `GET /api/v1/recordings?access_request_id={id}`.
