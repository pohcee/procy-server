---
title: "Terminal SSH dans le navigateur"
weight: 5
slug: terminal
source_hash: e49020e767853b84725760de4a11215920a95751cf32ef572b29b4666905ee09
---
{{< toc >}}

Ouvrez un terminal sur un appareil depuis n’importe quel navigateur, y compris sur un téléphone. Vous n’avez besoin d’aucun client SSH, d’aucune extension ni application, et d’aucun port ouvert : la connexion utilise celle que le client Procy maintient déjà ouverte.

## Ouvrir un terminal {#open-a-terminal}

Ouvrez l’appareil et cliquez sur **Terminal**. La session s’ouvre dans un nouvel onglet du navigateur, ou en plein écran dans le même onglet sur un téléphone. Si l’une de [vos clés SSH](#your-own-ssh-keys) ou des identifiants enregistrés fonctionnent, vous êtes connecté immédiatement. Sinon, Procy demande un nom d’utilisateur et un mot de passe, et propose **Enregistrer pour cet appareil** si vous avez l’autorisation `vault`.

Si le serveur SSH demande davantage, comme un code à usage unique ou un nouveau mot de passe pour remplacer un mot de passe expiré, Procy affiche sa question. Un mot de passe enregistré n’est fourni qu’en réponse à une demande de mot de passe.

Le menu à côté du bouton propose **Autre connexion…** pour un autre port, un autre nom d’utilisateur, l’une de vos clés SSH ou une autre machine du réseau de l’appareil.

Les appareils Windows ont [**Bureau à distance**](/docs/remote-access/remote-desktop/) comme bouton principal. La plupart n’ont pas de serveur SSH ; **Terminal** n’apparaît donc dans le menu à côté que si des identifiants SSH sont enregistrés pour l’appareil.

**Vous avez besoin de :** l’autorisation `tunnels` et un accès à l’appareil (voir [autorisations](/docs/hosted/permissions-model/)). **L’appareil a besoin** d’un serveur SSH en fonctionnement. Sous Windows, il s’agit de la fonctionnalité facultative « Serveur OpenSSH ». Le client Procy doit autoriser la connexion : son paramètre `tunnel_allowed` s’applique aux terminaux comme aux tunnels.

Un appareil dont le `rport.conf` contient `accept_from_server = false` ne laisse pas entrer le site web (voir [ce que l’appareil accepte](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Sa page affiche alors **Terminal** et **Fichiers** désactivés, ainsi que l’accès depuis votre ordinateur, à copier : `procy ssh NAME`, ou `procy rdp NAME` pour un appareil Windows. Un terminal refusé malgré tout affiche « NAME doesn't accept connections made by the Procy server, so the website can't open a terminal, desktop or files there. From your computer: … » et n’est pas retenté. Voir [se connecter avec procy](/docs/remote-access/connecting-with-procy/).

Les serveurs SSH très anciens, comme ceux qui ne connaissent que `diffie-hellman-group1-sha1` ou les chiffrements CBC, sont refusés parce que leur chiffrement peut être cassé. Mettez-les à jour, ou atteignez-les depuis une autre machine.

### Utiliser plutôt votre propre client SSH {#use-your-own-ssh-client-instead}

Choisissez **Ouvrir dans mon application SSH** dans le même menu. Procy ouvre un tunnel pour votre adresse IP et démarre votre client SSH avec le nom d’utilisateur enregistré ; voir [ouvrir un appareil dans votre propre application](/docs/remote-access/managing-tunnels/#open-a-device-in-your-own-app). Pour que **Terminal** fasse cela, réglez **Ouvrir les sessions dans** sous **Paramètres → Profil → Préférences**.

## Identifiants {#credentials}

Les informations de connexion d’un appareil se trouvent dans son onglet **Paramètres → Identifiants et métadonnées**, sur la carte **Identifiants** : un nom d’utilisateur avec un mot de passe ou une clé privée, ou seulement un nom d’utilisateur.

| Vous voulez | Il vous faut |
| --- | --- |
| ouvrir un terminal avec des identifiants enregistrés | `tunnels`, un accès à l’appareil, et faire partie du groupe d’utilisateurs des identifiants s’ils en ont un |
| voir un mot de passe enregistré, ou ajouter, modifier ou supprimer des identifiants | `vault`, et le groupe d’utilisateurs des identifiants s’ils en ont un |

* **Utiliser n’est pas voir.** Une personne disposant de `tunnels` peut se connecter avec un mot de passe enregistré sans qu’il lui soit montré.
* **Chaque fois qu’un mot de passe est affiché**, c’est consigné dans le journal d’audit. Les clés privées peuvent être remplacées, mais jamais affichées.
* **Un mot de passe enregistré n’est jamais envoyé qu’à sa propre adresse :** l’appareil lui-même, ou l’hôte et le port enregistrés avec les identifiants. Le mot de passe d’une autre adresse est toujours demandé.
* **Les identifiants par défaut sont essayés en premier**, puis les autres, trois tentatives au maximum. Vos propres clés SSH passent avant eux et ne comptent pas comme des tentatives. Si vous choisissez vous-même des identifiants ou une clé, seuls ceux-ci sont essayés.
* **Une première commande** enregistrée avec des identifiants (dans l’API : `first_command`) n’est tapée dans le shell que si l’appareil n’a rien demandé d’autre que le mot de passe ou la clé privée propres à ces identifiants. Elle ne s’exécute pas lorsque vous vous êtes connecté avec votre propre clé, avez saisi un mot de passe ou un code à usage unique, ou qu’on vous a demandé autre chose. Procy ne peut pas savoir si l’appareil a vérifié le mot de passe tout en attendant aussi votre approbation sur un téléphone sans le dire : dans ce cas, la commande s’exécute.
* Les identifiants sont supprimés avec l’appareil, et lorsque l’appareil est déplacé vers une autre organisation.

{{< hint type=tip >}}
Une personne qui contrôle l’appareil peut capturer un mot de passe qui lui est envoyé. Une clé privée n’a pas ce problème : préférez donc les clés.
{{< /hint >}}

### Transférer les entrées `ssh-user` et `ssh-pass` {#move-ssh-user-and-ssh-pass-entries}

Les versions antérieures conservaient le nom d’utilisateur SSH dans une entrée du [coffre-fort](/docs/automation/vault/) appelée `ssh-user`. Elle fonctionne toujours : un appareil sans identifiants SSH l’utilise. S’il existe aussi une entrée `ssh-pass`, elle n’est utilisée que pour les personnes disposant de l’autorisation `vault`.

Pour les convertir en identifiants, choisissez **Transférer vers les identifiants** dans l’onglet **Paramètres → Identifiants et métadonnées** de l’appareil. Pour toute l’organisation, utilisez l’API. Examinez d’abord le résultat d’une simulation :

```shell
curl -s -u "$CREDS" -X POST "$PROCY/credentials/convert-legacy" \
  -H 'Content-Type: application/json' --data-raw '{"dry_run": true}' | jq
```

Exécutez-la ensuite avec `"dry_run": false`. Les appareils qui ont des identifiants SSH sont ignorés ; vous pouvez donc la relancer. Les anciennes entrées restent jusqu’à ce que vous les supprimiez.

{{< hint type=important >}}
Transférer un mot de passe permet à plus de personnes de l’utiliser : de celles qui disposent de l’autorisation `vault` à toutes celles qui peuvent ouvrir des tunnels vers l’appareil. Définissez un groupe d’utilisateurs sur les identifiants pour limiter cela.
{{< /hint >}}

## Fichiers {#files}

Dans un terminal ouvert, cliquez sur **Fichiers** pour voir les fichiers de l’appareil à côté. Vous pouvez ouvrir des dossiers, envoyer et télécharger des fichiers, créer des dossiers, renommer et supprimer. Pour envoyer, choisissez des fichiers ou déposez-les sur le panneau. Un chemin peut aussi être saisi, comme `/var/log` ou `~/backup`.

Le panneau utilise la connexion SSH propre au terminal (SFTP) : vous êtes donc le même utilisateur que dans le terminal, avec les mêmes droits ; `sudo` dans le terminal ne change pas ce que le panneau des fichiers peut faire. Le serveur SSH de l’appareil doit proposer SFTP, comme le fait généralement OpenSSH.

* **Les fichiers peuvent être de n’importe quelle taille.** Jusqu’à 4 transferts se déroulent en même temps, et le terminal reste utilisable pendant ce temps.
* **Gardez le terminal ouvert.** Un transfert s’arrête lorsque son terminal se ferme, y compris pour un téléchargement que votre navigateur affiche dans sa propre liste. Un transfert arrêté ne peut pas être repris, seulement recommencé.
* **Un envoi est complet ou absent.** Tant qu’il n’est pas terminé, c’est un fichier masqué qui se termine par `.part`, à côté de son emplacement final. Si le terminal se ferme ou que l’appareil passe hors ligne en cours de route, ce fichier reste ; supprimez-le vous-même. L’exception : là où vous pouvez écrire un fichier mais pas son dossier, c’est le fichier lui-même qui est écrit, et il est incomplet si l’envoi s’arrête.
* **Le remplacement d’un fichier est d’abord demandé.** Le nouveau fichier conserve les permissions de l’ancien. Renommer ne remplace jamais rien.
* **Seuls les dossiers vides peuvent être supprimés.** Pour un dossier entier, utilisez `rm -r` dans le terminal.

Les transferts comptent dans la limite de transfert de votre forfait, comme les données du terminal lui-même.

## Vos propres clés SSH {#your-own-ssh-keys}

Avec une clé personnelle, vous vous connectez en votre propre nom, et aucun mot de passe n’est partagé. Vous la conservez sous **Paramètres → Profil → Clés SSH**, et elle fonctionne dans le terminal sur tout appareil qui connaît sa partie publique.

1. Choisissez **Générer une clé**, ou **Importer une clé** que vous possédez, au format OpenSSH ou PEM. Une clé PuTTY (`.ppk`) doit d’abord être convertie : dans PuTTYgen, choisissez **Conversions → Export OpenSSH key**. Une clé RSA doit faire au moins 2048 bits.
2. Donnez-lui un nom. Un **nom d’utilisateur** n’est nécessaire que si vous vous connectez partout avec le même. Sans lui, Procy prend celui que vous avez utilisé en dernier sur l’appareil, puis celui des identifiants par défaut de l’appareil.
3. Placez la clé publique sur vos appareils. Ouvrez un terminal avec des identifiants enregistrés et choisissez **Ajouter ma clé à cet appareil** dans son menu : cela ajoute la clé au `~/.ssh/authorized_keys` du compte auquel vous êtes connecté. Ou copiez la clé publique et ajoutez-la vous-même, par exemple sous Windows, ou là où `sshd_config` désigne un autre fichier.

Une clé à vous qui a fonctionné récemment sur l’appareil est essayée en premier, sinon votre clé par défaut, puis une autre de vos clés, puis les identifiants de l’appareil. Si votre clé n’a pas été acceptée, le terminal l’indique, ainsi que la connexion qui a fonctionné. Pendant les cinq minutes suivantes, Procy peut ignorer cette clé avec ce nom d’utilisateur sur cet appareil : un appareil peut bloquer une personne refusée trop souvent. Pour la même raison, il ignore vos clés pendant quelques secondes lorsque plusieurs connexions à un appareil viennent d’échouer. Choisissez la clé dans le formulaire de connexion pour l’essayer malgré tout. Cette tentative, comme un mot de passe que vous saisissez, peut alors attendre jusqu’à 15 secondes avant d’être envoyée.

### Utilisation avec procy ssh {#use-with-procy-ssh}

Une clé dont **Utiliser avec procy ssh** est activé sert aussi à se connecter avec `procy ssh` sur votre ordinateur. La clé privée reste sur le serveur : lorsque votre client SSH se connecte, Procy signe cette seule demande pour lui. Une clé générée a cette option activée ; une clé importée, que vous utilisez peut-être aussi ailleurs, l’a désactivée jusqu’à ce que vous l’activiez. Procy ne signe qu’une demande de connexion à un appareil auquel vous pouvez vous connecter à ce moment-là, 20 par minute au plus et par clé, et consigne chacune dans le journal d’audit. Pour une clé dotée d’une phrase secrète, `procy ssh` la demande.

### Qui peut utiliser une clé {#who-can-use-a-key}

Vous seul, lorsque vous êtes connecté à Procy. La clé privée est conservée chiffrée sur le serveur et n’est jamais affichée ni envoyée à qui que ce soit, ni à vous ni aux appareils. Les jetons d’API ne peuvent pas utiliser vos clés.

* **Les administrateurs** peuvent voir le nom, l’empreinte et la date de dernière utilisation d’une clé, et peuvent la supprimer (**Paramètres → Utilisateurs → Clés SSH**). Ils ne peuvent pas l’utiliser.
* **Si quelqu’un d’autre a pu se connecter en votre nom, vos clés sans phrase secrète disparaissent.** Procy les supprime lorsque :
  * un administrateur réinitialise votre mot de passe, modifie vos paramètres d’authentification à deux facteurs, ou dissocie votre compte Google ou Microsoft ;
  * un administrateur vous laisse conserver un mot de passe que vous deviez changer ;
  * votre identifiant de connexion change, même si vous le changez vous-même ;
  * vous changez votre mot de passe ou vos paramètres d’authentification à deux facteurs avec un jeton d’API ou une authentification basique, sans être connecté ;
  * vous changez un mot de passe que quelqu’un d’autre vous a donné, ou que vous avez choisi avant que votre serveur ne dispose de cette fonction, dans une autre session que celle qui a ajouté les clés. Le formulaire de mot de passe de votre profil nomme les clés que cela supprime, et indique combien il en supprime dans vos autres organisations.
* **Examinez les clés qui restent** après avoir changé un mot de passe que quelqu’un vous a donné. La personne qui s’est connectée avec peut avoir ajouté une clé avec une phrase secrète à elle. Supprimez ce que vous ne connaissez pas, et ne l’ajoutez jamais à un appareil.
* **Une phrase secrète peut vous être nécessaire.** Quelqu’un d’autre peut connaître votre mot de passe si un administrateur vous l’a donné, ou si vous l’avez choisi avant que votre serveur ne dispose de cette fonction : Procy refuse alors une clé sans phrase secrète. Donnez-en une à la clé, ce qui conserve aussi les clés que vous avez. Ou changez d’abord le mot de passe et ajoutez la clé avant de vous déconnecter ; cela supprime vos clés antérieures sans phrase secrète, dans toutes vos organisations. Après une nouvelle connexion, la même règle s’applique à la clé suivante : Procy ne peut pas savoir si vous avez choisi le mot de passe vous-même ou si quelqu’un vous l’a donné.
* **Votre première clé sans phrase secrète met fin à vos autres sessions.** Si Procy indique que vous vous êtes connecté avant que votre mode de connexion ne soit modifié, déconnectez-vous et reconnectez-vous. C’est aussi le message affiché si le serveur n’a pas pu enregistrer votre mode de connexion, ce que son journal indique.
* **Une phrase secrète** protège la clé même dans ce cas, ainsi que dans une copie volée des données du serveur. Procy ne la stocke pas : le terminal la demande, et peut la retenir jusqu’à ce que vous fermiez ou rechargiez l’onglet. Elle ne peut être ni récupérée ni modifiée. Si vous l’oubliez, supprimez la clé et ajoutez-en une nouvelle.
* **Chaque organisation a sa propre copie.** Avec **Ajouter aussi à mes autres organisations**, vous l’ajoutez à toutes en une fois. Vos clés dans une organisation sont supprimées lorsque vous la quittez.

Supprimez les utilisateurs dans l’interface web ou avec l’API. Sur un serveur autonome, `rportd user delete`, ou la suppression d’un utilisateur directement dans la base de données des utilisateurs, n’atteint pas ses sessions et ses clés, que trouverait une personne obtenant plus tard le même nom d’utilisateur.

Supprimer une clé ne ferme pas les terminaux ouverts, ni leurs panneaux de fichiers, et les appareils conservent la clé publique jusqu’à ce que vous la retiriez de leur `authorized_keys`.

## Paramètres {#settings}

La taille de police, les couleurs, le curseur, l’historique de défilement, la copie à la sélection et la prise en charge des lecteurs d’écran se trouvent dans les paramètres propres au terminal et, comme valeur par défaut pour tous les terminaux, sous **Paramètres → Profil → Préférences**.

## Quand la connexion tombe {#when-the-connection-drops}

Une session continue pendant 5 minutes sans votre navigateur, par exemple lorsqu’un téléphone se verrouille ou change de réseau. L’onglet se reconnecte de lui-même et reprend là où il en était, de même lorsque vous le rechargez.

Une session se termine lorsque :

* vous cliquez sur **Déconnecter** ou quittez le shell ;
* vous vous déconnectez, perdez l’autorisation ou l’accès à l’appareil, ou votre organisation est suspendue (en moins d’une minute) ;
* rien n’a été envoyé dans un sens ou dans l’autre pendant 30 minutes, ou vous n’avez rien tapé pendant 12 heures ;
* le serveur redémarre, ou l’appareil passe hors ligne.

Chaque utilisateur peut avoir 10 sessions ouvertes, terminaux et bureaux à distance confondus. Utilisez `screen` ou `tmux` sur l’appareil pour un travail qui doit survivre à une session.

## Quand l’identité de l’appareil a changé {#when-the-devices-identity-changed}

Procy mémorise la clé d’hôte SSH de chaque appareil lors de la première connexion. Si la clé est différente par la suite, Procy s’arrête avant d’envoyer un mot de passe et affiche les deux empreintes. C’est normal après une réinstallation de l’appareil. Si ce n’est pas le cas, cherchez d’abord pourquoi. Accepter la nouvelle clé nécessite l’autorisation `vault`.

## Enregistrement {#recording}

Une organisation peut enregistrer ses terminaux dans le navigateur : ce qu’affiche l’écran, y compris le texte tapé que le shell affiche en écho, et les tailles du terminal. Le terminal l’indique avant de se connecter, et sa barre affiche **Enregistré**. Les commandes, scripts, le panneau des fichiers, les lecteurs, les bureaux à distance et les connexions via `procy connect`, `ssh` ou un tunnel ne sont pas enregistrés. Voir [enregistrer les sessions de terminal](/docs/remote-access/session-recording/).

## Journal d’audit {#audit-log}

Le journal d’audit consigne le début et la fin de chaque session, avec l’utilisateur, l’appareil et les identifiants ou l’empreinte de la clé SSH. L’ajout, l’utilisation et la suppression d’une clé SSH sont aussi consignés. Ce qui a été tapé ou affiché n’est pas consigné. Chaque fichier envoyé, téléchargé, renommé ou supprimé dans le panneau des fichiers est listé avec son chemin et sa taille, même si le transfert a échoué ; son contenu n’est pas enregistré. La connexion figure aussi dans l’[activité des tunnels](/docs/remote-access/tunnel-activity/) avec votre adresse IP.

## Paramètres en auto-hébergement {#self-hosted-settings}

Le terminal ne nécessite aucune configuration. Pour modifier la durée pendant laquelle les sessions peuvent rester inutilisées, définissez dans la section `[server]` de `rportd.conf` :

```toml
[server]
  ## fermer une session après cette durée sans trafic dans un sens ou dans l’autre
  remote_session_idle_timeout = "30m"
  ## fermer une session après cette durée sans saisie
  remote_session_input_timeout = "12h"
```

Derrière un proxy inverse, laissez les websockets sous `/api/v1/ws/` ouverts longtemps, par exemple avec `proxy_read_timeout 24h;` dans nginx. Un proxy qui les coupe plus tôt ne provoque qu’une brève reconnexion.

Pour le panneau des fichiers, le proxy doit transmettre les fichiers au fil de l’eau, sans limite de taille ni copie propre. Dans nginx :

```nginx
location /api/v1/remote-sessions/ {
  proxy_pass http://127.0.0.1:3000;
  client_max_body_size 0;
  proxy_request_buffering off;
  proxy_buffering off;
}
```

Avant de mettre à niveau un serveur qui conserve ses données dans SQLite, copiez `clients.db` et `api_sessions.db` depuis son répertoire de données : une version plus ancienne ne démarre pas avec les fichiers mis à niveau.

Sur un serveur autonome, le [coffre-fort](/docs/automation/vault/#self-hosted-initialize-unlock-and-lock) doit être déverrouillé pour utiliser ou enregistrer des mots de passe et des clés, y compris vos propres clés SSH. Tant qu’il est verrouillé, Procy demande le mot de passe.

Si vous modifiez le mot de passe ou l’adresse d’authentification à deux facteurs d’un utilisateur avec la commande `rportd user` ou dans la base de données des utilisateurs, les clés SSH sans phrase secrète de cet utilisateur deviennent inutilisables dès lors, dans toutes les organisations, et sont supprimées la prochaine fois qu’elles sont consultées. Activer ou désactiver la connexion à deux facteurs dans la configuration a le même effet sur les utilisateurs qui ont une adresse ou une application d’authentification enregistrée.

Dans un [cluster](/docs/self-hosting/postgres/), mettez à niveau les processus des appareils avant les processus de l’API. D’ici là, le terminal indique que le serveur est en cours de mise à jour. Mettez à niveau tous les processus de l’API avant que les personnes n’ajoutent des clés SSH : un processus plus ancien ne les supprime pas lorsqu’il réinitialise un mot de passe. Avec plusieurs processus d’API, le répartiteur de charge doit envoyer un navigateur toujours vers le même (affinité par cookie), sinon une session interrompue ne peut pas être reprise et le panneau des fichiers ne trouve pas son terminal.
