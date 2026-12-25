---
title: "Envoyer des fichiers aux appareils"
weight: 40
slug: file-reception
source_hash: f0d396d8264b48110e196f82c723ea1f35910e3c659eebc2ad81f051d3378071
---
{{< toc >}}

Copiez un fichier de votre ordinateur vers un ou plusieurs appareils via le serveur Procy, par exemple pour distribuer des logiciels
ou des fichiers de configuration. Cela fonctionne sur Procy hébergé et sur les serveurs auto-hébergés.

{{< mermaid class="text-center">}}
flowchart TD
    1[Votre navigateur, procy-cli ou curl]-->|envoi en HTTPS|2[Serveur Procy]
    2-->|SFTP par la connexion de l’appareil|3[Appareil]
    2-->|SFTP par la connexion de l’appareil|4[Appareil]
    2-->|SFTP par la connexion de l’appareil|5[Appareil]
{{< /mermaid >}}

Vous envoyez le fichier une seule fois. Le serveur le conserve dans un dossier temporaire et le signale à chaque appareil par la
connexion que l’appareil maintient déjà. Chaque appareil le télécharge en SFTP par cette connexion, vérifie sa somme de contrôle MD5,
définit le mode et le propriétaire si cela est demandé, et le déplace vers la destination. Le serveur supprime ensuite sa copie.

## Avant de commencer {#before-you-start}

* L’appareil doit accepter les fichiers. Lorsque vous installez un client depuis l’interface web, cochez **Activer le transfert de fichiers**
  (option `-r` du programme d’installation). Pour permettre à l’appareil d’écrire n’importe où et de changer le propriétaire des fichiers sous Linux, cochez aussi **Activer les droits
  sudo pour le transfert de fichiers** (`-b`) ; voir [où les fichiers peuvent aller](#where-files-may-go).
* Votre groupe d’utilisateurs a besoin de l’autorisation **uploads** (voir [autorisations](/docs/hosted/permissions-model/)).
* Les fichiers sont limités à 10 Mo par défaut (`[api] max_filepush_size` sur les serveurs auto-hébergés). Sur Procy hébergé, les envois
  comptent dans le transfert de votre organisation, et les nouveaux envois sont refusés une fois atteint le
  [plafond de transfert](/docs/hosted/billing-and-usage/#when-you-reach-the-transfer-allowance).

## Envoyer un fichier depuis l’interface web {#send-a-file-from-the-web-interface}

Ouvrez la page de l’appareil, onglet **Fichiers**, **Envoyer un fichier** :

1. **Fichier local** : choisissez le fichier.
2. **Chemin distant** : le dossier et le nom du fichier sur l’appareil, comme `/tmp/test.txt` ou `C:\Windows\temp\test.txt`.
3. Éventuellement :
   * **Forcer l’écrasement** : remplacer le fichier s’il existe déjà. Sans cette option, un fichier existant n’est pas touché.
   * **Synchroniser** : si le fichier existe, ne le remplacer que si son contenu diffère, et appliquer le mode et le propriétaire ci-dessous.
   * **Mode (facultatif)**, **Utilisateur (facultatif)**, **Groupe (facultatif)** (Unix uniquement) : les autorisations du fichier, comme
     `0644`, et son propriétaire. Par défaut, le fichier appartient à l’utilisateur et au groupe sous lesquels tourne le client Procy.
4. Envoyez.

## Envoyer un fichier par l’API {#send-a-file-through-the-api}

`POST /files` prend un formulaire multipart (et non du JSON). Le fichier va dans la partie `upload` ; les autres parties définissent les cibles
et les options :

```shell
curl -s -u 'you@example.com:<api-token>' -X POST https://procy.sh/api/v1/files \
  -F 'upload=@./nginx.conf' \
  -F 'client_id=89C4AB76-D90A-555C-85BF-9F8770A3036F' \
  -F 'client_id=b4f795ef-718f-4f69-8f6f-b304b38a904f' \
  -F 'dest=/etc/nginx/nginx.conf' \
  -F 'sync=true' \
  -F 'mode=0644' \
  -F 'user=root' \
  -F 'group=root'
```

`upload` (obligatoire)
: Le fichier.

`dest` (obligatoire)
: Le chemin absolu sur l’appareil, nom du fichier compris. Les chemins sous `/proc/`, `/sys/`, `/dev/` et `/run/`
  sont refusés.

`client_id`, `group_id`
: Un appareil ou un [groupe d’appareils](/docs/devices/client-groups/) destinataire. Répétez la partie pour en ajouter.

`tags`
: Au lieu des ID, envoyer aux appareils selon leurs tags, en JSON : `{"tags": ["linux"], "operator": "AND"}`.

`force`
: `true` écrase un fichier existant. Par défaut `false` : un fichier existant est ignoré.

`sync`
: `true` : si le fichier existe, ne l’écraser que si les sommes de contrôle MD5 diffèrent, et lui appliquer `mode`, `user` et `group`.
  Un fichier absent est créé normalement.

`mode` (Unix uniquement)
: Le mode du fichier en octal, comme `0644`. Par défaut `0764`.

`user`, `group` (Unix uniquement)
: Le propriétaire et le groupe. Par défaut : l’utilisateur sous lequel tourne le client Procy et son groupe.

Le serveur répond dès qu’il a reçu le fichier. Cela ne signifie pas que tous les appareils l’ont déjà.

### Suivre les résultats {#follow-the-results}

Chaque appareil signale la réussite ou l’échec. Pour les suivre en direct, ouvrez le WebSocket `/api/v1/ws/uploads` ; il transmet
des messages pour tous les envois qui ont lieu tant qu’il est ouvert, par exemple :

```json
{
  "client_id": "89C4AB76-D90A-555C-85BF-9F8770A3036F",
  "uuid": "482ae29e-d372-4d21-8cb4-58d75482b7e1",
  "filepath": "/etc/nginx/nginx.conf",
  "size": 17118,
  "message": "file successfully copied to destination",
  "status": "success"
}
```

`uuid` correspond à l’ID renvoyé par la requête d’envoi. Les erreurs arrivent sous la même forme avec `"status": "error"` et la
raison dans `message`. Le serveur ne conserve pas ces messages, mais le **Journal d’audit** enregistre chaque envoi et son
résultat par appareil.

**Auto-hébergé :** pour essayer le WebSocket dans un navigateur, définissez `enable_ws_test_endpoints = true` dans `[server]`, redémarrez
`rportd` et ouvrez `/api/v1/test/uploads/ui`.

## Où les fichiers peuvent aller {#where-files-may-go}

Sous Linux, le client Procy s’exécute sous l’utilisateur non privilégié `rport` : il ne peut donc écrire que là où cet utilisateur en a le droit. Déplacer un
fichier dans un dossier protégé ou changer son propriétaire nécessite des règles sudo. L’option **Activer les droits sudo pour le transfert
de fichiers** (`-b`) du programme d’installation crée celles-ci :

```text
# /etc/sudoers.d/rport-filereception
# Permet au client Procy de changer le propriétaire des fichiers qu'il a reçus du serveur
rport ALL=NOPASSWD: /usr/bin/chown * /var/lib/rport/filepush/*_rport_filepush
# Permet au client Procy de déplacer les fichiers reçus vers n'importe quel dossier
rport ALL=NOPASSWD: /usr/bin/mv /var/lib/rport/filepush/*_rport_filepush *
```

Restreignez-les si l’appareil ne doit recevoir des fichiers que dans certains dossiers.

Quoi que permettent les règles sudo, le client refuse d’écrire dans les dossiers listés dans `[file-reception] protected` de son
`rport.conf`. La liste contient des [motifs glob](https://en.wikipedia.org/wiki/Glob_(programming)) et s’applique au
dossier comme au chemin du fichier :

```toml
[file-reception]
  ## Recevoir les fichiers envoyés par le serveur.
  enabled = true
  ## Valeur par défaut sous Linux
  protected = ['/bin', '/sbin', '/boot', '/usr/bin', '/usr/sbin', '/dev', '/lib*', '/run']
  ## Valeur par défaut sous Windows
  #protected = ['C:\Windows\', 'C:\ProgramData']
```

Par exemple, `/bin` refuse `/bin/yourfile.txt` mais pas `/etc/bin/yourfile.txt`, et `C:\Windows\*.exe` refuse
`C:\Windows\program.exe` mais pas `C:\Windows\program.txt`.

Pour empêcher un appareil de recevoir des fichiers, définissez `[file-reception] enabled = false` et redémarrez le client.
