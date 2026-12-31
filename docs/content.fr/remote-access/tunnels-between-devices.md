---
title: "Tunnels entre appareils : relier deux sites sans VPN"
weight: 11
slug: tunnels-between-devices
source_hash: 16e87d839d4aad681313a2852186851cfa7b4e728fe884dbe9b1f55e28832263
---
{{< toc >}}

{{< hint type=note >}}
**Bêta.** Les tunnels entre appareils sont une nouveauté. Avec la version 0.46.0 ou ultérieure du client Procy sur les deux appareils, ainsi que du serveur Procy si vous l’hébergez vous-même, vous les configurez dans Procy seul. Les clients à partir de la version 0.33.0 fonctionnent aussi, mais ont besoin de [lignes dans leur `rport.conf`](#lines-in-rportconf).
{{< /hint >}}

Un tunnel entre appareils permet à une machine qui ne peut pas exécuter Procy, comme un terminal d’entrepôt ou un contrôleur, d’atteindre **un** service situé sur un autre site. La machine se connecte à une adresse sur un appareil proche. La connexion ressort sur un second appareil, qui la transmet au service.

```text
LAN machine ─────────▶ entry device ═════════▶ Procy ═════════▶ exit device ─────────▶ target
192.0.2.31             192.0.2.20:11112                                                127.0.0.1:11112
       not encrypted               encrypted from the entry               not encrypted
       by Procy                    device to the exit device              by Procy
```

| Nom | Ce que c’est |
| --- | --- |
| **Appareil d’entrée** | l’appareil où commence le tunnel : il écoute pour les machines du réseau local |
| **Appareil de sortie** | l’appareil qui se connecte à la cible |
| **Cible** | l’unique `host:port` auquel mène le tunnel, vu depuis l’appareil de sortie |
| **Sources autorisées** | les adresses des machines du réseau local qui peuvent utiliser le tunnel |

La machine du réseau local n’a besoin d’aucun logiciel, VPN ni mot de passe. Vous lui donnez seulement une autre adresse à laquelle se connecter. Un tunnel entre appareils transporte n’importe quel protocole TCP sans le modifier, et uniquement du TCP. Les deux appareils doivent appartenir à la même organisation.

`rport.conf`, `rportd.conf` et l’API appellent ces tunnels des *doors* : `[doors]`, `[[doors.entry]]`, `/doors`.

Pour atteindre un appareil depuis votre propre ordinateur, utilisez plutôt un [tunnel vers un appareil](/docs/remote-access/managing-tunnels/) ou [`procy`](/docs/remote-access/connecting-with-procy/). Pour un exemple complet, lisez d’abord cette page, puis [Une application via un tunnel](/docs/remote-access/tcp-tunnel/).

## Ce qui est chiffré {#what-is-encrypted}

Les serveurs Procy relaient ce trafic chiffré et n’en voient pas le contenu. Avec le [chemin des données](#how-the-data-goes), il peut aussi aller directement d’un appareil à l’autre, chiffré de la même façon. Procy ne chiffre pas les deux autres parties du trajet : de la machine du réseau local à l’appareil d’entrée, et de l’appareil de sortie à la cible.

| Partie du trajet | Chiffrée |
| --- | --- |
| Machine du réseau local → appareil d’entrée | uniquement si l’application le fait |
| Appareil d’entrée → Procy → appareil de sortie | oui, avec TLS 1.3 d’appareil à appareil |
| Appareil de sortie → cible | uniquement si l’application le fait |

Gardez les deux parties non chiffrées aussi courtes que possible :

* **Exécutez le client de l’appareil de sortie sur la machine cible elle-même**, avec une cible comme `127.0.0.1:11112`. Cette partie ne quitte alors jamais la machine.
* **Placez l’appareil d’entrée sur le même commutateur ou VLAN que la machine du réseau local.** Si la machine émettrice peut exécuter le client Procy, faites-en l’appareil d’entrée et écoutez sur `127.0.0.1`.

Le serveur voit bien quel tunnel est utilisé, l’adresse source, les horaires et le nombre d’octets.

### Ce que cela ne couvre pas {#what-this-doesnt-cover}

Un tunnel entre appareils protège le trafic qui le traverse. Il ne ferme pas les autres accès aux deux appareils. Une personne qui contrôle le serveur Procy, ou le compte d’un administrateur, pourrait utiliser ceux-ci :

* **Commandes, scripts et réception de fichiers**, là où ils sont activés. Ils s’exécutent sous le même utilisateur que le client et pourraient donc lire la clé de l’appareil ou modifier sa configuration.
* **Connexions enregistrées.** Une connexion SSH ou Windows enregistrée dans Procy, ou utilisée par son intermédiaire, ouvre l’appareil lui-même.
* **Tunnels vers l’appareil et autres connexions** vers la même cible, si l’appareil les accepte.
* **Mises à jour du client** qui passent par Procy.
* **Le tunnel lui-même.** Procy indique aux appareils où mène un tunnel ; on pourrait donc changer sa cible, ou le diriger vers un autre appareil.

Pour les fermer, faites ceci sur **les deux** appareils :

1. Désactivez ce dont vous n’avez pas besoin, et refusez les autres connexions, dans `rport.conf` :

   ```toml
   [remote-commands]
     enabled = false
   [remote-scripts]
     enabled = false
   [file-reception]
     enabled = false
   [connections]
     accept_from_server = false
     accept_people = false
   ```

   Modifiez ces sections là où elles existent déjà dans le fichier ; une section ne peut apparaître qu’une fois. Les tunnels entre appareils continuent de fonctionner avec tout cela désactivé. Le terminal, le bureau à distance, les lecteurs, les tunnels vers l’appareil et `procy`, non.
2. Figez le tunnel dans le fichier : placez `from_server = false` sous `[doors]`, et ajoutez les [lignes](#lines-in-rportconf) du tunnel. Procy ne peut alors ni ouvrir un autre tunnel entre appareils sur cet appareil, ni diriger celui-ci ailleurs. Avec les commandes ou les connexions désactivées, comme ci-dessus, `false` est la valeur par défaut.
3. Si vous laissez les connexions activées, définissez `tunnel_allowed` sur une liste qui exclut la cible du tunnel. Ce paramètre ne s’applique pas aux tunnels qui ont des lignes.
4. Supprimez de Procy les connexions enregistrées de l’appareil.
5. Lisez les clés des appareils sur les appareils eux-mêmes, comme dans [lire les clés des appareils](#read-the-device-keys).
6. Installez les mises à jour du client sur l’appareil lui-même.

## Mettre en place un tunnel entre appareils {#set-up-a-tunnel-between-devices}

{{< anchor "set-up-a-door" "1-prepare-the-server-and-the-devices" >}}

Vous devez être **administrateur** dans Procy. Vous saisissez le tunnel une seule fois, dans Procy, et Procy le met en place sur les deux appareils. Il n’y a rien à modifier ni à redémarrer sur ceux-ci.

Les exemples utilisent un appareil d’entrée `warehouse-gateway` d’adresse `192.0.2.20`, des machines du réseau local dans `192.0.2.0/28`, et un appareil de sortie `erp-gateway` qui tourne sur la machine cible.

### 1. Mettre à jour les deux clients {#1-update-both-clients}

[Mettez à jour le client](/docs/devices/client-pairing/#updating-clients) sur les deux appareils vers la version 0.46.0 ou ultérieure. Il n’y a rien à activer. Si vous ne pouvez pas mettre à jour un appareil, ou si son `rport.conf` désactive les commandes ou les connexions venant de Procy, il a besoin de [lignes dans son `rport.conf`](#lines-in-rportconf) ; la page du tunnel dans Procy l’indique.

### 2. Créer le tunnel dans Procy {#2-create-the-tunnel-in-procy}

{{< anchor "2-create-the-door-in-procy" >}}

Ouvrez **Tunnels**, choisissez **Nouveau tunnel**, et faites-le partir d’une adresse sur un appareil. Saisissez :

* **Nom** : de 1 à 100 caractères.
* **Appareil d’entrée**, **adresse** et **port** : l’une des adresses IP propres à l’appareil et un port libre, par exemple `192.0.2.20` et `11112`. Les noms ne sont pas acceptés ici.
* **Sources autorisées** : au moins une adresse ou un réseau, par exemple `192.0.2.31` ou `192.0.2.0/28`. Pour un tunnel qui écoute sur `127.0.0.1`, utilisez `127.0.0.1`. Les réseaux plus larges que `/8` (IPv4) ou `/32` (IPv6) sont refusés.
* **Appareil de sortie**, **cible** et **port** : par exemple `127.0.0.1` et `11112`. Un nom d’hôte est autorisé comme cible ; l’appareil de sortie le résout. Si l’appareil de sortie a une liste `tunnel_allowed` dans son `rport.conf`, elle doit autoriser la cible.

Dans l’API et dans `rport.conf`, l’adresse et le port forment une seule valeur, avec les adresses IPv6 entre crochets : `[2001:db8::20]:11112`.

* **Chemin des données** : par le serveur Procy, sauf si vous choisissez autre chose. Voir [plus bas](#how-the-data-goes).

Les appareils prennent en compte le tunnel en quelques secondes. Vous pouvez aussi le créer [via l’API](#api).

Si de nombreux appareils ont besoin du même tunnel, configurez-le une seule fois dans un [profil d’appareils](/docs/devices/device-profiles/#tunnels) : Procy en crée alors un pour chacun de ses appareils, y compris ceux qui le rejoignent plus tard.

### 3. Laisser l’appareil d’entrée écouter {#3-let-the-entry-device-listen}

{{< anchor "5-let-the-entry-device-listen" >}}

Le système d’exploitation de l’appareil d’entrée peut encore bloquer les machines du réseau local. Si vous pouvez exécuter des commandes sur l’appareil via Procy, vous pouvez faire cette étape depuis Procy.

**Windows : ouvrez le pare-feu** sur l’appareil d’entrée, uniquement pour le port du tunnel et les machines du réseau local. Dans PowerShell en tant qu’administrateur :

```powershell
New-NetFirewallRule -DisplayName 'Procy tunnel 11112' -Direction Inbound -Protocol TCP `
  -LocalPort 11112 -RemoteAddress 192.0.2.0/28 -Action Allow
```

**Linux :** si l’appareil d’entrée a un pare-feu, autorisez la même chose.

**Linux avec un port inférieur à 1024**, comme 515 : le client ne s’exécute pas en root ; systemd doit donc l’y autoriser. Exécutez `sudo systemctl edit rport` et ajoutez :

```ini
[Service]
AmbientCapabilities=CAP_NET_BIND_SERVICE
```

Redémarrez ensuite le client : `sudo systemctl restart rport`. Windows n’a pas besoin de cette étape.

L’appareil de sortie n’a besoin d’aucun port ouvert, pas plus que le serveur Procy : les tunnels entre appareils fonctionnent aussi lorsque votre organisation a désactivé les [ports publics](/docs/hosted/organizations/#public-ports).

### 4. Vérifier le tunnel {#4-check-the-tunnel}

{{< anchor "7-check-the-door" "7-check-the-tunnel" >}}

1. Le statut du tunnel dans Procy est **En écoute**. Sinon, voir [statut](#status).
2. Connectez la machine du réseau local à l’adresse de l’appareil d’entrée, ici `192.0.2.20:11112`. Pour tester uniquement le port depuis une machine Windows faisant partie des sources autorisées :

   ```powershell
   Test-NetConnection 192.0.2.20 -Port 11112
   ```

   Cela montre que l’appareil d’entrée répond, pas la cible.
3. Examinez la connexion dans l’[activité des tunnels](/docs/remote-access/tunnel-activity/). `allowed` signifie que l’appareil de sortie a atteint la cible.

## Chemin des données {#how-the-data-goes}

Les données d’un tunnel peuvent aller directement de l’appareil d’entrée à l’appareil de sortie, sans le serveur Procy entre les deux. C’est souvent plus rapide, et cela ne compte pas comme trafic de votre organisation. Choisissez-le dans le formulaire du tunnel :

| Choix | Effet |
| --- | --- |
| **Par le serveur Procy** | Comme toujours. Fonctionne sur tout réseau qui permet aux appareils de joindre Procy. |
| **En direct si possible** | En direct là où les deux réseaux le permettent, sinon par le serveur Procy. |
| **Uniquement en direct** | Jamais par le serveur Procy. Là où les réseaux ne le permettent pas, les connexions sont refusées. |

Les deux appareils ont besoin du client Procy 0.52.0, et le serveur aussi si vous l’hébergez vous-même. Rien n’est à régler sur les appareils. La première connexion prend un peu plus de temps, le temps que les deux se trouvent : avec **En direct si possible**, 4 secondes au plus, après quoi elle passe par le serveur. S’il n’y avait pas de voie directe, le nouvel essai a lieu 2 minutes plus tard. Une connexion ouverte reste sur la voie par laquelle elle a commencé ; quand une connexion directe est coupée, l’application doit se reconnecter.

La page du tunnel et la **Carte** indiquent combien des connexions ouvertes sont directes. Ce que les réseaux doivent autoriser, et comment le vérifier, est décrit dans [connexions directes](/docs/devices/direct-connections/).

## Lignes dans rport.conf {#lines-in-rportconf}

Ignorez cette section lorsque la page du tunnel dans Procy ne demande rien sur les appareils. Un appareil a besoin de quelques lignes pour chacun de ses tunnels lorsque :

* son client est antérieur à la version 0.46.0 et ne peut pas être mis à jour ;
* son `rport.conf` contient `[remote-commands] enabled = false` ou `[connections] accept_from_server = false`. Il ne reçoit alors aucun tunnel entre appareils de Procy, sauf si vous ajoutez `from_server = true` sous `[doors]` ;
* son `rport.conf` n’autorise que certaines commandes, avec ses propres valeurs `allow`, `deny` ou `order` sous `[remote-commands]`, et les scripts sont désactivés. La même règle s’applique alors ;
* vous voulez figer ses tunnels dans le fichier, afin que Procy ne puisse pas les modifier. Ajoutez `from_server = false` sous `[doors]` :

  ```toml
  [doors]
    from_server = false
  ```

Un tel appareil n’utilise que les tunnels qui figurent à la fois dans ses lignes et dans Procy. L’autre appareil du tunnel n’a pas besoin de lignes pour autant. La page du tunnel affiche les lignes, déjà remplies, pour chaque appareil qui en a besoin.

Lorsqu’un client est mis à jour vers la version 0.46.0 ou ultérieure et reçoit ses tunnels de Procy, vous pouvez laisser ses lignes en place. C’est alors ce qu’indique Procy qui décide, à deux exceptions près : `sources` dans les lignes ne laisse toujours entrer que ces machines, et les cibles des `[[doors.exit]]` restent autorisées même si `tunnel_allowed` les exclut.

### Lire les clés des appareils {#read-the-device-keys}

{{< anchor "3-read-both-device-keys" >}}

Chaque appareil a sa propre clé. Les lignes fournies par Procy contiennent déjà l’empreinte de la clé de l’autre appareil. Comparez-la avec celle qu’affiche l’autre appareil, afin de ne pas avoir à vous fier au serveur pour cela.

Sous Linux :

```shell
sudo rport --print-device-key -c /etc/rport/rport.conf
```

Sous Windows, dans PowerShell en tant qu’administrateur :

```powershell
& 'C:\Program Files\rport\rport.exe' --print-device-key -c 'C:\Program Files\rport\rport.conf'
```

La commande affiche une ligne qui commence par `SHA256:`. La clé de l’appareil de **sortie** va dans le fichier de l’appareil d’**entrée** (`exit_key`), et la clé de l’appareil d’**entrée** dans le fichier de l’appareil de **sortie** (`entry_keys`).

Si chaque ligne commence par `#` et que la clé vaut `SHA256:…`, Procy ne connaît pas encore la clé de l’autre appareil. Placez-y la clé affichée et retirez le premier `#` de chaque ligne, ou connectez une fois l’autre appareil avec un client en version 0.33.0 ou ultérieure et copiez de nouveau les lignes.

### Ajouter les lignes {#add-the-lines}

{{< anchor "4-add-the-lines-on-each-device" >}}

Modifiez `/etc/rport/rport.conf` sous Linux. Sous Windows, ouvrez le fichier depuis PowerShell en tant qu’administrateur :

```powershell
notepad 'C:\Program Files\rport\rport.conf'
```

Sur l’appareil d’**entrée**, ajoutez à la fin du fichier :

```toml
[[doors.entry]]
  # tunnel Entrepôt vers ERP, vers l’appareil de sortie erp-gateway
  listen = '192.0.2.20:11112'
  target = '127.0.0.1:11112'
  exit_key = 'SHA256:<key of erp-gateway>'
  sources = ['192.0.2.0/28']
```

Sur l’appareil de **sortie** :

```toml
[[doors.exit]]
  # tunnel Entrepôt vers ERP, depuis l’appareil d’entrée warehouse-gateway
  target = '127.0.0.1:11112'
  entry_keys = ['SHA256:<key of warehouse-gateway>']
```

Les lignes suffisent : elles activent les tunnels entre appareils pour ce client. Ajoutez les lignes d’autres tunnels en dessous.

Une valeur erronée dans ces lignes n’arrête pas le client. Il tourne alors sans aucun tunnel entre appareils, et le statut du tunnel ainsi que le journal du client signalent l’erreur.

#### Clients en version 0.33.0 {#clients-of-version-0330}

Un client en version 0.33.0 n’utilise les lignes qu’avec cette section au-dessus d’elles :

```toml
[doors]
  enabled = true
```

**`[doors]` ne peut apparaître qu’une fois dans le fichier.** S’il y en a une seconde, le client ne peut pas lire le fichier et ne démarre pas, et l’appareil reste hors ligne jusqu’à ce que vous corrigiez le fichier sur l’appareil. Les versions ultérieures continuent de fonctionner avec cette section. Dans celles-ci, `enabled = false` désactive tous les tunnels entre appareils sur cet appareil, quelles que soient les lignes du fichier.

### Redémarrer le client {#restart-the-client}

{{< anchor "6-restart-both-clients" >}}

Sous Linux avec systemd :

```shell
sudo systemctl restart rport
```

Sous Windows, dans PowerShell en tant qu’administrateur :

```powershell
Restart-Service rport
```

## Statut {#status}

Le premier statut applicable est affiché, avec un détail qui nomme l’appareil ou le paramètre.

| Statut | Que faire |
| --- | --- |
| `listening` | Rien. L’appareil d’entrée écoute, et l’appareil de sortie le laisse entrer. Procy ne teste pas la cible. |
| `degraded` | Un tunnel à [plusieurs appareils](#failover-several-entry-or-exit-devices) fonctionne, mais au moins un de ses appareils ne fonctionne pas. Le détail, et l’état de chaque appareil, indiquent lequel. |
| `disabled` | Le tunnel est désactivé dans Procy. Activez-le. |
| `entry_offline`, `exit_offline` | L’appareil n’est pas connecté à Procy. Voir [le client ne démarre pas](#the-client-doesnt-start). |
| `entry_needs_update`, `exit_needs_update` | Mettez à jour le client sur cet appareil vers la version 0.33.0 ou ultérieure. Si le détail indique que le serveur est en cours de mise à jour, attendez simplement. |
| `entry_no_key`, `exit_no_key` | Le client ne peut pas utiliser son `device.key`. Son journal indique pourquoi, par exemple que d’autres utilisateurs peuvent lire le fichier. |
| `entry_not_configured`, `exit_not_configured` | L’appareil ne reçoit pas le tunnel de Procy, et son `rport.conf` ne contient pas [les lignes](#lines-in-rportconf), ne concorde pas, ou contient une valeur erronée. Ou bien `tunnel_allowed` sur l’appareil de sortie n’autorise pas la cible. Le détail indique lequel. Mettez à jour le client ou corrigez le fichier, puis redémarrez le client. |
| `address_in_use` | Un autre programme de l’appareil d’entrée utilise le port. Arrêtez-le ou choisissez un autre port. Voir ci-dessous. |
| `error` | L’appareil d’entrée ne peut pas écouter. Le détail indique pourquoi. Voir ci-dessous. |

`listening` avec un détail : `sources` sur l’appareil d’entrée laisse entrer moins de machines que le tunnel.

Si la cible est un nom d’hôte, le statut ne vérifie pas `tunnel_allowed`. Les connexions que cette liste n’autorise pas échouent avec `not_configured`.

Dans un détail, les paramètres sont comptés à partir de 0 : `doors.exit[1]` est le deuxième `[[doors.exit]]`.

Après avoir libéré un port qui était utilisé, le client réessaie dans les 5 minutes, ou immédiatement lorsque vous désactivez puis réactivez le tunnel dans Procy.

Détails de `error` :

* `permission denied` : un [port inférieur à 1024](#3-let-the-entry-device-listen) sous Linux.
* `cannot assign requested address` : l’appareil d’entrée n’a pas cette adresse IP.
* `hasn't answered for this tunnel yet` : attendez un instant et regardez de nouveau.
* `couldn't ask the node of the entry device` : le serveur est en cours de mise à jour, ou la personne qui le gère doit consulter son journal.

### Le client ne démarre pas {#the-client-doesnt-start}

Le client ne peut pas lire son `rport.conf`, par exemple parce qu’une section comme `[doors]` apparaît deux fois. Il nomme la ligne ou le paramètre.

Sous Linux avec systemd :

```shell
sudo journalctl -u rport -n 20
```

Sous Windows, démarrez le client à la main dans PowerShell en tant qu’administrateur. Il affiche l’erreur et s’arrête :

```powershell
& 'C:\Program Files\rport\rport.exe' -c 'C:\Program Files\rport\rport.conf'
```

S’il continue de tourner, le fichier est correct : arrêtez-le avec Ctrl+C et exécutez `Start-Service rport`.

## Quand une connexion échoue {#when-a-connection-fails}

La machine du réseau local voit seulement que la connexion est fermée ou refusée. La raison figure dans l’[activité des tunnels](/docs/remote-access/tunnel-activity/), en toutes lettres, et dans les journaux des deux clients. L’API renvoie les valeurs de ce tableau.

| Ce que voit la machine du réseau local | Raison dans l’activité des tunnels | Ce qui s’est passé |
| --- | --- | --- |
| Connexion refusée | aucune entrée | L’appareil d’entrée n’est pas connecté à Procy, ou le tunnel est désactivé ou n’est pas configuré. |
| Connexion fermée | `source not allowed` | L’adresse n’est pas une source autorisée. Ces entrées apparaissent en une minute environ, regroupées. |
| Connexion fermée | `exit_offline` | L’appareil de sortie n’est pas connecté. |
| Connexion fermée | `exit_needs_update` | Le client de l’appareil de sortie est trop ancien, ou le serveur était en cours de mise à jour. Le statut du tunnel indique lequel. |
| Connexion fermée | `exit_not_ready` | L’appareil de sortie ne reçoit aucun tunnel de Procy et n’a pas de lignes pour eux, les a désactivés, ou ne peut pas utiliser sa clé. Le statut du tunnel indique lequel. |
| Connexion fermée | `unreachable` | La cible a refusé la connexion ou n’a pas répondu dans les 10 secondes. |
| Connexion fermée | `wrong_key` | La clé de l’appareil de sortie n’est pas celle qu’attend l’appareil d’entrée : celle de `exit_key` dans ses lignes, ou celle de Procy. |
| Connexion fermée | `exit_unknown` | L’appareil d’entrée a demandé un appareil de sortie que le tunnel n’a pas (ou plus). |
| Connexion fermée | `not_configured` | L’appareil de sortie ne laisse pas l’appareil d’entrée atteindre cette cible : `tunnel_allowed` l’exclut, ou un appareil doté de lignes n’a pas de `[[doors.exit]]` avec cette cible et la clé de l’appareil d’entrée. |
| Connexion fermée | `no_direct_connection` | Le tunnel passe [uniquement en direct](#how-the-data-goes), et les deux réseaux ne le permettent pas. Voir [connexions directes](/docs/devices/direct-connections/#what-the-network-must-allow). |
| Connexion fermée | `door limit: …` | Le tunnel a atteint une [limite](#limits). |
| Connexion fermée | `the organization's transfer limit` | L’organisation a atteint son [plafond de transfert](/docs/hosted/billing-and-usage/). |

**Le statut est `listening`, mais une machine est refusée :** son adresse doit être autorisée dans Procy **et**, si l’appareil d’entrée a des lignes, dans leur `sources`. Le statut signale la différence lorsque `sources` est la liste la plus restreinte.

## Modifier, désactiver ou supprimer un tunnel {#change-turn-off-or-delete-a-tunnel}

{{< anchor "change-turn-off-or-delete-a-door" >}}

Les modifications dans Procy prennent effet en quelques secondes, sans redémarrage :

* **Désactiver ou supprimer un tunnel, ou modifier son adresse, sa cible ou ses appareils** met fin à ses connexions ouvertes.
* **Retirer une source autorisée** met fin aux connexions de cette source.
* **Sur un appareil doté de [lignes](#lines-in-rportconf)**, modifiez aussi les lignes, et redémarrez son client : pour une autre adresse ou une autre cible, et pour une nouvelle source autorisée si les lignes contiennent `sources`. Retirez les lignes d’un tunnel supprimé.
* **Sous Windows**, modifiez la règle de pare-feu de l’appareil d’entrée pour un autre port ou une nouvelle source autorisée.
* **Déplacer un appareil vers une autre organisation** n’est pas possible tant qu’un tunnel entre appareils l’utilise. Supprimez d’abord ces tunnels, ou retirez l’appareil du [profil d’appareils](/docs/devices/device-profiles/#tunnels) dont ils proviennent.

Les modifications figurent dans le journal d’audit sous `client.door`, avec les anciennes et les nouvelles valeurs. Supprimer un appareil de Procy supprime les tunnels entre appareils dont il est le seul appareil d’entrée ou le seul appareil de sortie. D’un tunnel qui a d’autres appareils dans le même rôle, il est seulement retiré ; s’il était le premier, le suivant prend sa place. La boîte de dialogue liste les deux cas avant que vous ne confirmiez, et le journal d’audit consigne chaque modification.

Avec `purge_disconnected_clients` activé, un appareil qui est appareil d’entrée ou de sortie d’un tunnel n’est jamais purgé pour être resté hors ligne plus longtemps que `keep_disconnected_clients` : il reste dans la liste des appareils jusqu’à ce que vous le supprimiez. Tant qu’il est hors ligne depuis aussi longtemps, il ne compte pas dans la limite d’appareils d’une organisation sur un cluster Postgres et, lorsqu’il se reconnecte, il est admis comme un nouvel appareil : une organisation qui a atteint sa limite d’appareils le refuse. Pensez-y pour un appareil de sortie de secours éteint pendant longtemps : laissez-lui de la place sous la limite, ou supprimez les appareils que vous n’utilisez plus.

Un tunnel qui provient d’un [profil d’appareils](/docs/devices/device-profiles/#tunnels) l’indique sur sa page. Modifiez-le ou supprimez-le dans le profil.

## Basculement : plusieurs appareils d’entrée ou de sortie {#failover-several-entry-or-exit-devices}

{{< hint type=important >}}
**Les nouvelles connexions continuent, les connexions ouvertes tombent.** Lorsqu’un appareil d’un tunnel tombe en panne, les connexions ouvertes par son intermédiaire se terminent. L’application de la machine du réseau local doit se reconnecter ; sa nouvelle connexion passe par un appareil qui fonctionne. Procy n’envoie jamais un octet deux fois : une connexion qui passe à un autre appareil de sortie n’a encore rien envoyé.
{{< /hint >}}

Un tunnel peut avoir jusqu’à 8 appareils d’entrée et jusqu’à 8 appareils de sortie. Cela nécessite la version 0.36.0 ou ultérieure du client sur chaque appareil, ainsi que du serveur si vous l’hébergez vous-même. Un appareil d’entrée plus ancien fonctionne toujours, mais uniquement par le premier appareil de sortie : le statut du tunnel est alors `degraded` et le nomme.

### Plusieurs appareils de sortie {#several-exit-devices}

L’appareil d’entrée essaie les appareils de sortie dans l’ordre du tunnel. Il passe au suivant lorsqu’un appareil de sortie n’est pas connecté, refuse, ne peut pas atteindre la cible ou ne répond pas dans les 12 secondes. Un appareil de sortie qui a échoué est essayé en dernier pendant un moment (de 5 secondes à une minute), afin que les nouvelles connexions ne l’attendent pas à chaque fois. Tant qu’un appareil de sortie laisse une connexion sans réponse pendant plus de 3 secondes, les nouvelles connexions essaient d’abord les autres.

Mesuré lors d’un test : lorsque le premier appareil de sortie s’arrête, ou que sa cible refuse, les nouvelles connexions ne s’en aperçoivent pas. Lorsque sa cible ou sa connexion à Procy devient muette, les connexions qui l’attendent déjà prennent environ 10 secondes de plus, et les nouvelles passent à l’appareil de sortie suivant au bout de 3 secondes. Aucune connexion n’a échoué dans l’un ou l’autre cas.

Lorsque tous échouent, une nouvelle connexion attend tant que la panne est récente : l’appareil d’entrée réessaie pendant 30 secondes au plus. Un appareil de sortie en panne depuis plus longtemps que `reconnect_grace` (30 secondes) obtient un seul essai par connexion, et la connexion est alors fermée immédiatement, comme sans basculement. Au plus autant de connexions d’un tunnel que sa limite de connexions ouvertes (100) attendent en même temps ; les suivantes sont refusées immédiatement, et l’activité les affiche comme refusées.

Pour retirer un appareil de sortie d’un tunnel, retirez-le dans Procy. Les appareils d’entrée cessent immédiatement de l’utiliser, même si leurs lignes contiennent encore sa clé ; retirez-y la clé plus tard.

Dans les exemples ci-dessous, une application ancienne du réseau local atteint une base de données sur le port 5432 par deux appareils de sortie situés sur le site de la base de données. Ajoutez les deux appareils de sortie au tunnel dans Procy ; c’est tout.

Uniquement sur les appareils dotés de [lignes](#lines-in-rportconf), chaque appareil de sortie a besoin de la cible et des clés de **tous** les appareils d’entrée, et chaque appareil d’entrée liste les clés de tous les appareils de sortie : `exit_key` pour le premier, `exit_keys` pour les autres. Les lignes que Procy affiche pour chaque appareil les contiennent.

```toml
[[doors.entry]]
  listen    = '192.0.2.20:5432'
  target    = '127.0.0.1:5432'
  exit_key  = 'SHA256:…'                # le premier appareil de sortie
  exit_keys = ['SHA256:…']              # les autres, dans l’ordre
  sources   = ['192.0.2.0/28']
```

### Plusieurs appareils d’entrée {#several-entry-devices}

Les machines du réseau local se connectent à une seule adresse. Quelque chose sur le site doit déplacer cette adresse vers un appareil d’entrée qui fonctionne. Procy ne déplace pas les adresses ; il indique à l’outil qui le fait si l’appareil d’entrée est prêt :

```shell
rport --doors-health -c /etc/rport/rport.conf
```

La commande affiche `ok` et se termine avec 0 lorsque le client tourne, est connecté à Procy et écoute sur les adresses de ses tunnels ; sinon, elle écrit la raison sur la sortie d’erreur et se termine avec 1. Pendant 10 secondes après la fermeture de sa connexion à Procy, elle se termine encore avec 0 tant que le client conserve les adresses : lorsque Procy redémarre, tous les appareils d’entrée la perdent en même temps, et l’adresse ne doit pas bouger.

Lorsqu’un tunnel a plusieurs appareils d’entrée, chaque client écoute sur l’adresse dès qu’elle arrive sur l’appareil. Si un appareil d’entrée a un tunnel avec une telle adresse partagée, seuls ces tunnels comptent pour la vérification. Sur un appareil doté de [lignes](#lines-in-rportconf), l’entrée l’indique avec `shared_address = true` :

```toml
[[doors.entry]]
  listen         = '192.0.2.20:5432'   # l’adresse partagée
  target         = '127.0.0.1:5432'
  exit_key       = 'SHA256:…'
  shared_address = true
```

#### Linux : keepalived {#linux-keepalived}

Sur deux appareils d’entrée Linux dotés de [keepalived](https://www.keepalived.org/), sur le même réseau que les machines du réseau local, utilisez le même `/etc/keepalived/keepalived.conf` sur les deux :

```text
global_defs {
  enable_script_security
  script_user root
}

vrrp_script procy_tunnels {
  script "/usr/local/bin/rport --doors-health -c /etc/rport/rport.conf"
  interval 2
  fall 2
  rise 2
  weight -50
}

vrrp_instance procy {
  state BACKUP
  interface eth0
  virtual_router_id 51
  priority 100
  advert_int 1
  virtual_ipaddress {
    192.0.2.20/24
  }
  track_script {
    procy_tunnels
  }
}
```

Utilisez les chemins, l’interface et un `virtual_router_id` libre de votre réseau. `rport --doors-health` lit le répertoire de données du client dans le `rport.conf` que désigne `-c`. keepalived n’exécute la vérification que si le programme `rport` appartient à root et que personne d’autre ne peut le modifier, comme le laisse le programme d’installation.

Le comportement, tel que mesuré lors d’un test avec cette configuration :

* L’appareil qui détient l’adresse et cesse de fonctionner perd sa priorité, et l’autre prend l’adresse : les nouvelles connexions échouent pendant 6 à 10 secondes lorsque le client s’arrête, environ 4 secondes lorsque l’appareil entier se bloque ou s’éteint, et environ 20 secondes lorsque sa connexion à Procy cesse de répondre sans se fermer (15 secondes pour le remarquer, puis le déplacement).
* Lorsqu’il fonctionne de nouveau, il ne reprend pas l’adresse : les deux ont la même priorité, l’adresse ne se déplace donc que lorsque l’appareil qui la détient tombe en panne. Les connexions ouvertes ne sont pas coupées une seconde fois.
* L’exception est un appareil entièrement figé qui reprend plus tard, comme une machine virtuelle mise en pause : il croit toujours détenir l’adresse. Si sa propre adresse IP est la plus élevée des deux, il reprend l’adresse partagée, et les connexions ouvertes se terminent de nouveau.
* Lorsque seul le client se fige et que l’appareil continue, les nouvelles connexions restent bloquées jusqu’à 20 secondes avant que l’adresse ne se déplace.
* Lorsque les deux appareils perdent Procy en même temps, par exemple pendant un redémarrage de Procy, la vérification reste bonne pendant 10 secondes ; l’adresse reste donc où elle est. Les nouvelles connexions attendent pendant ce temps, puis continuent (jusqu’à 8 secondes environ lors du test, aucune n’a échoué). Si Procy est absent plus longtemps, les deux perdent leur priorité, et l’adresse va à celui qui revient le premier ; les connexions qui attendaient sur l’autre appareil échouent.

#### Windows {#windows}

Rien sous Windows ne nécessite SSH pour cela. Choisissez l’une de ces options :

* **Deux petits appareils d’entrée Linux** (des machines virtuelles suffisent) avec keepalived comme ci-dessus, à côté des machines Windows. Les appareils de sortie peuvent être sous Windows.
* **Un cluster de basculement Windows** : ajoutez le client Procy (service `rport`) comme rôle *Service générique*, avec un *point d’accès client* qui porte l’adresse partagée. Le cluster déplace l’adresse et démarre le service sur l’autre nœud. Ajoutez les deux nœuds au tunnel comme appareils d’entrée.
* **Une application qui connaît deux destinations** : donnez à chaque appareil d’entrée sa propre adresse et son propre tunnel, et saisissez les deux adresses dans l’application.

### Redémarrages et mises à jour de Procy {#restarts-and-updates-of-procy}

Un client conserve les adresses de ses tunnels pendant 30 secondes après avoir perdu sa connexion à Procy. Il accepte de nouvelles connexions pendant ce temps et les sert dès qu’il est de nouveau connecté ; les connexions ouvertes à ce moment-là se terminent. Réglez `reconnect_grace` sous `[doors]` (de `0s` à `5m` ; `0s` arrête immédiatement l’écoute, comme auparavant).

Le client ne lit rien d’une connexion qu’il retient ; il ne remarque donc pas si l’application y renonce entre-temps : une telle connexion occupe toujours l’une des places du tunnel pour les connexions en attente et, lorsque le client est de nouveau connecté, elle est établie par un appareil de sortie comme les autres ; la cible peut donc voir une connexion qui se termine aussitôt sans données.

Sur un appareil d’entrée d’un tunnel doté de plusieurs appareils de sortie ou d’une adresse partagée, une connexion à Procy dont rien n’arrive pendant 15 secondes est fermée, et le client se reconnecte. Toute donnée compte ; une liaison chargée et lente n’est donc pas coupée. Les autres appareils conservent le réglage `keep_alive` propre au client.

## Limites {#limits}

| Limite | Valeur |
| --- | --- |
| Connexions ouvertes par tunnel | 100 |
| Nouvelles connexions par tunnel | 20 par seconde, jusqu’à 100 à la fois |
| Tunnels par appareil d’entrée | 50 |
| Délai d’établissement d’une connexion | 30 secondes |
| Durée d’inactivité | aucune limite |

Vous pouvez [les modifier](/docs/self-hosting/fine-tuning-the-server/#tunnels-between-devices) sur votre propre serveur, à l’exception de la durée d’inactivité.

* **Une connexion ouverte se termine lorsque l’un des deux appareils perd sa connexion à Procy**, par exemple lorsqu’un client redémarre. Sur Procy hébergé, comptez au moins une fois par jour. L’application doit se reconnecter. Avec le [basculement](#failover-several-entry-or-exit-devices), sa nouvelle connexion fonctionne immédiatement.
* Un tunnel a au plus 8 appareils d’entrée et 8 appareils de sortie.
* Les octets comptent comme trafic de tunnel de l’appareil d’entrée qui a pris la connexion, une fois par connexion. Ceux des connexions [directes](#how-the-data-goes) ne comptent pas.

## API {#api}

Dans l’API, un tunnel entre appareils est une *door*. Les administrateurs les gèrent. Les utilisateurs disposant de l’autorisation `tunnels` voient ceux dont ils peuvent accéder à tous les appareils. Les exemples utilisent un [jeton d’API](/docs/api-and-cli/api-authentication/) :

```bash
export PROCY=https://procy.sh/api/v1
export CREDS='you@example.com:<api-token>'

curl -s -u "$CREDS" -X POST "$PROCY/doors" -H 'Content-Type: application/json' --data-raw '{
  "name": "Warehouse to ERP",
  "entry_client_id": "warehouse-gateway",
  "listen": "192.0.2.20:11112",
  "sources": ["192.0.2.0/28"],
  "exit_client_id": "erp-gateway",
  "target": "127.0.0.1:11112"
}'
```

`entry_client_id` et `exit_client_id` sont les ID des appareils, pas leurs noms. La réponse contient l’`id` du tunnel, les lignes `entry_config` et `exit_config` destinées aux appareils qui en ont besoin, les deux empreintes, et `status` avec `status_detail`. Dans `devices`, `from_server` indique pour chaque appareil si Procy y met en place le tunnel : `on`, `off` (son `rport.conf` ne le permet pas) ou `needs_update` (son client est antérieur à la version 0.46.0).

* `GET /doors` les liste ; `filter[client_id]` limite la liste à un appareil. `GET /doors/{id}` en renvoie un.
* `PUT /doors/{id}` remplace le tunnel **entier** ; envoyez donc tous les champs. `"enabled": false` le désactive ; sans `enabled`, le tunnel est activé.
* `path` indique le [chemin des données](#how-the-data-goes) : `relay` (par défaut), `direct_first` ou `direct`. Absent d’un `PUT`, il reste inchangé. `open_direct` dans la réponse indique combien des connexions ouvertes sont directes.
* `DELETE /doors/{id}` le supprime.
* Pour le [basculement](#failover-several-entry-or-exit-devices), envoyez `entry_client_ids` et `exit_client_ids` avec tous les appareils, dans l’ordre, au lieu de `entry_client_id` et `exit_client_id`. La réponse contient les deux listes et `devices`, l’état et les lignes de chaque appareil. Un `PUT` sans les listes conserve les autres appareils, tant que le premier reste.

Sur un serveur où les tunnels entre appareils sont [désactivés](/docs/self-hosting/fine-tuning-the-server/#tunnels-between-devices), ces routes répondent `404`.
