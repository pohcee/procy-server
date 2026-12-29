---
title: "Bureau à distance dans le navigateur"
weight: 6
slug: remote-desktop
source_hash: 6875b6253802b0891ca54e3142373c059d7af3533a0ea56d6c16639a671609df
---
{{< toc >}}

Utilisez le bureau d’un appareil Windows, ou d’un appareil Linux doté de `xrdp`, depuis n’importe quel navigateur, y compris sur un téléphone. Vous n’avez besoin d’aucune application, extension ni tunnel, et l’appareil n’a besoin d’aucun port ouvert.

Procy hébergé propose cette fonction là où elle est disponible. Un serveur auto-hébergé a besoin de `guacd` une fois pour toutes, voir [bureaux à distance sur votre propre serveur](/docs/self-hosting/remote-desktop/).

## Ouvrir un bureau à distance {#open-a-remote-desktop}

Ouvrez l’appareil et cliquez sur **Bureau à distance**. **Autre connexion…**, dans le menu à côté, sert pour un autre port, un autre nom d’utilisateur ou une autre machine du réseau de l’appareil.

Sous Linux et macOS, le bouton ouvre un terminal. Le menu y propose alors **Bureau à distance** si l’appareil dispose d’identifiants RDP, et **Autre connexion…** le propose toujours comme type.

Si l’appareil dispose d’[identifiants](/docs/remote-access/terminal/#credentials) enregistrés de type RDP, vous êtes connecté immédiatement. Sinon, Procy demande un nom d’utilisateur et un mot de passe, et propose **Enregistrer pour cet appareil** si vous avez l’autorisation `vault`. Écrivez un compte de domaine sous la forme `DOMAIN\name` ou `name@domain`. Les [clés SSH](/docs/remote-access/terminal/#your-own-ssh-keys) ne servent qu’aux terminaux : elles ne permettent pas de se connecter à un bureau à distance.

**Vous avez besoin de :** l’autorisation `tunnels` et un accès à l’appareil (voir [autorisations](/docs/hosted/permissions-model/)).

**L’appareil a besoin de :**

* **Windows :** le Bureau à distance activé (**Paramètres → Système → Bureau à distance**). Windows Famille ne le propose pas. Le compte doit être autorisé à se connecter à distance et avoir un mot de passe.
* **Linux :** `xrdp`.
* Le client Procy doit autoriser la connexion : son paramètre `tunnel_allowed` s’applique comme pour les tunnels.

Un appareil dont le `rport.conf` contient `accept_from_server = false` ne laisse pas entrer le site web (voir [ce que l’appareil accepte](/docs/devices/install-and-run-a-client/#what-the-device-accepts)). Sa page affiche alors **Bureau à distance** désactivé, avec la commande à utiliser à la place depuis votre ordinateur : `procy rdp NAME`. Elle ouvre votre propre application de bureau à distance et ne nécessite SSH ni sur votre ordinateur ni sur l’appareil. Un bureau refusé malgré tout affiche « NAME doesn’t accept connections made by the Procy server, so the website can’t open a terminal, desktop or files there. From your computer: procy rdp NAME. ». Voir [se connecter avec procy](/docs/remote-access/connecting-with-procy/).

Windows a un bureau par utilisateur : si vous vous connectez sous le nom de quelqu’un qui est connecté ailleurs, y compris devant la machine elle-même, vous prenez la main sur ce bureau.

## Clavier, souris et presse-papiers {#keyboard-mouse-and-clipboard}

* **Taille.** Le bureau suit la taille de votre fenêtre. Une taille fixe se règle dans les paramètres ; **Taille réelle**, dans le menu, l’affiche sans mise à l’échelle.
* **Touches.** Les touches sont envoyées au bureau. Celles que votre navigateur ou votre système garde pour lui, comme Ctrl+Alt+Suppr, Alt+Tab et la touche Windows, se trouvent dans le menu du bouton clavier. Sur un Mac, Commande avec C, V, X, A ou Z fonctionne comme Ctrl.
* **Disposition du clavier.** La disposition choisie dans les paramètres doit être celle du bureau à distance. Le premier choix se fait d’après la langue de votre navigateur. Une disposition indiquée dans les identifiants est prioritaire.
* **Quitter le bureau** au clavier seul : appuyez simultanément sur Ctrl, Alt et Maj, puis relâchez. Le focus passe à la barre du haut.
* **Presse-papiers.** Collez avec Ctrl+V : le texte de votre presse-papiers n’est envoyé au bureau qu’à ce moment-là. Lorsque du texte est copié sur le bureau, Procy demande avant de remplacer votre presse-papiers. **Toujours** arrête de demander jusqu’à la fermeture de l’onglet. Texte uniquement, jusqu’à 256 Ko ; les fichiers et les images ne sont pas copiés.
* **Le son** est désactivé jusqu’à ce que vous l’activiez dans les paramètres.

### Sur un téléphone ou une tablette {#on-a-phone-or-tablet}

| Geste | Déplacer le pointeur (par défaut) | Toucher direct |
| --- | --- | --- |
| déplacer un doigt | déplace le pointeur, comme sur un pavé tactile | déplace l’image, ou fait défiler si vous la voyez en entier |
| toucher | clique là où se trouve le pointeur | clique à cet endroit |
| appui long, ou toucher à deux doigts | clic droit | clic droit |
| appui long, puis déplacement | fait glisser | fait glisser |
| deux doigts | défilement, ou zoom en pinçant | défilement, ou zoom en pinçant |

La barre du bas contient le clavier, le mode de pointage et les touches qu’un téléphone n’a pas.

## Paramètres {#settings}

Le bouton des paramètres modifie la fenêtre ouverte. **Enregistrer par défaut** les conserve pour toutes les fenêtres ; les valeurs par défaut se trouvent aussi sous **Paramètres → Profil → Préférences**.

## Quand la connexion tombe {#when-the-connection-drops}

L’onglet se reconnecte de lui-même, de même lorsque vous le rechargez. Procy se reconnecte pour cela, pendant 5 minutes au plus, avec le mot de passe que vous avez utilisé. Celui-ci n’est conservé que dans la mémoire du serveur. S’il s’agissait d’identifiants enregistrés qui ont été modifiés ou supprimés entre-temps, ou que vous ne pouvez plus utiliser, la session se termine à la place.

Les programmes du bureau continuent généralement de tourner après la fin d’une session, car la machine conserve le bureau. Pour les fermer, déconnectez-vous sur le bureau lui-même.

Une session se termine lorsque :

* vous cliquez sur **Déconnecter** ou vous vous déconnectez sur le bureau ;
* quelqu’un d’autre se connecte au même bureau ;
* vous vous déconnectez de Procy, perdez l’autorisation ou l’accès à l’appareil, ou votre organisation est suspendue (en moins d’une minute) ;
* rien n’a changé à l’écran et personne n’a rien fait pendant 30 minutes, ou vous n’avez rien fait pendant 12 heures ;
* le serveur redémarre, ou l’appareil passe hors ligne.

Les terminaux et les bureaux à distance sont comptés ensemble : chaque utilisateur peut en avoir 10 ouverts. Le serveur a aussi une limite pour les bureaux à distance, et un utilisateur ou une organisation n’en obtient qu’une partie. Lorsqu’elle est atteinte, Procy l’indique. Un bureau dont l’onglet a été fermé libère alors la place pour un nouveau au bout de 30 secondes.

## Est-ce vraiment cette machine ? {#is-it-really-that-machine}

Les machines dotées du Bureau à distance ont un certificat. Procy le mémorise la première fois, comme pour les clés d’hôte SSH, et le vérifie **avant** d’envoyer un mot de passe. S’il est différent, Procy s’arrête et affiche les deux empreintes.

Windows renouvelle son certificat de lui-même, par défaut tous les 6 mois ; cela se produira donc sans qu’il y ait d’attaque. Comparez la nouvelle empreinte avec celle de la machine : exécutez ceci sur celle-ci dans PowerShell en tant qu’administrateur.

```powershell
$t = (Get-CimInstance -Namespace root/cimv2/TerminalServices Win32_TSGeneralSetting).SSLCertificateSHA1Hash
$c = Get-ChildItem Cert:\LocalMachine -Recurse | Where-Object Thumbprint -eq $t | Select-Object -First 1
[BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash($c.RawData)).Replace('-', ':').ToLower()
```

Accepter le nouveau certificat nécessite l’autorisation `vault`. Un certificat émis par votre propre autorité de certification, que vous renouvelez vous-même, évite les surprises.

### Authentification au niveau du réseau (NLA) {#network-level-authentication-nla}

Avec NLA, le mot de passe est prouvé à la machine et vérifié avant qu’un bureau ne soit démarré. Windows l’utilise, sauf si quelqu’un l’a désactivée. Procy l’exige pour Windows et pour les machines situées derrière un appareil, et n’envoie pas le mot de passe sans elle.

`xrdp` n’a pas de NLA. Le mot de passe passe alors par la connexion chiffrée vers la machine dont le certificat a été vérifié. Procy l’accepte pour un appareil Linux. Pour une autre machine, ou un Windows sans NLA, autorisez-le dans les identifiants (**Autoriser une machine sans NLA**) ou dans **Autre connexion…**. Activer NLA est préférable.

Sans NLA, Procy ne peut pas savoir si un mot de passe que vous avez saisi était correct. Si vous l’enregistrez et qu’il était erroné, le bureau le redemande : modifiez-le dans l’onglet **Paramètres → Identifiants et métadonnées** de l’appareil. Pour la même raison, un tel mot de passe ne remplace jamais un mot de passe déjà enregistré.

Les machines qui ne proposent que l’ancien chiffrement RDP, sans TLS, sont refusées.

{{< hint type=tip >}}
Une personne qui contrôle l’appareil peut capturer un mot de passe saisi sur son bureau et, sans NLA, également un mot de passe qui lui est envoyé. Utilisez un compte doté uniquement des droits nécessaires.
{{< /hint >}}

## Avec une approbation de bureau enregistré {#with-an-approval-of-a-recorded-desktop}

Sur un appareil qui nécessite [une demande d’accès approuvée](/docs/remote-access/access-requests/), une approbation de [bureau à distance enregistré](/docs/remote-access/access-requests/#recorded-remote-desktop-only) ouvre le bureau ici, et seulement ici : il est toujours enregistré, même là où l’organisation n’enregistre pas les bureaux, et vous en êtes informé avant que quoi que ce soit ne s’affiche. Si le serveur ne peut pas l’enregistrer pour le moment, le bureau ne s’ouvre pas et vous voyez pourquoi. Il se ferme lorsque l’enregistrement s’arrête ou que l’approbation prend fin. Le presse-papiers est désactivé dans les deux sens, puisqu’il n’est pas enregistré. VNC, `procy rdp` et les tunnels restent fermés avec une telle approbation.

## Journal d’audit {#audit-log}

Le journal d’audit consigne le début et la fin de chaque session, avec l’utilisateur, l’appareil et les identifiants. Ce qui a été tapé n’est jamais enregistré ; ce qui a été affiché n’est enregistré que lorsque l’organisation [enregistre les bureaux à distance](/docs/remote-access/session-recording/#remote-desktops). La connexion figure aussi dans l’[activité des tunnels](/docs/remote-access/tunnel-activity/) avec votre adresse IP.

## Si cela ne fonctionne pas {#if-it-doesnt-work}

* **Aucun bureau à distance n’a répondu :** vérifiez que le Bureau à distance est activé, que le port est le bon (3389), et que le pare-feu de l’appareil et le `tunnel_allowed` du client laissent passer la connexion.
* **Connexion refusée :** vérifiez le nom d’utilisateur, le domaine et le mot de passe. Le compte doit faire partie du groupe « Utilisateurs du Bureau à distance » ou être administrateur, et ne pas avoir de mot de passe vide ou expiré. `xrdp` affiche sa propre fenêtre de connexion au lieu de ce message.
* **Pas d’authentification au niveau du réseau :** activez NLA sur la machine, ou voir ci-dessus.
* **Les mauvais caractères :** le clavier choisi dans les paramètres doit correspondre à la disposition du bureau à distance.
* **Le serveur est occupé :** la limite de bureaux à distance du serveur est atteinte. Réessayez plus tard, ou demandez à la personne qui gère le serveur.

### Ce qui n’est pas pris en charge {#what-isnt-supported}

Les machines qui transfèrent la connexion à une autre machine ou en demandent une seconde : les fermes avec un service Broker pour les connexions, et la connexion à distance de GNOME (`gnome-remote-desktop`). Ouvrez directement la machine finale, ou utilisez votre propre application.

Pour utiliser plutôt votre propre application, choisissez **Ouvrir dans mon application de bureau à distance** dans le menu de l’appareil.
