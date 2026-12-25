---
title: Procy
draft: false
source_hash: 40a664ca5bad42d86650a2490fe423f79187cfe8dfc335f6a84bc463ed239e2b
---

![Procy : le raton laveur malin qui glisse un tunnel sécurisé sous un pare-feu jusqu’à un serveur](/docs/images/procy-hero.svg)

Procy vous permet d’accéder à distance à vos serveurs, routeurs et postes de travail et de les gérer, sans VPN, sans hôte
de rebond ni redirection de port. Un petit client (`rport`) installé sur chaque appareil se connecte au serveur Procy (`rportd`) et garde
la connexion ouverte. Par ce biais, vous voyez l’ensemble de votre parc, exécutez des commandes et des scripts, planifiez des tâches, ouvrez depuis le navigateur des tunnels SSH, de bureau à distance
et web, et conservez des secrets partagés dans un coffre-fort.

![Fonctionnement de Procy : les administrateurs et les utilisateurs accèdent au serveur Procy en HTTPS ; les clients des réseaux privés s’y connectent à travers leur pare-feu, et les tunnels empruntent cette connexion](/docs/images/procy-principle.svg)

Chaque connexion part de l’appareil. Rien sur le réseau de l’appareil n’a besoin d’accepter de connexions entrantes.
On accède aux appareils en se connectant à son compte Procy, sur le site web ou avec la commande [`procy`](/docs/api-and-cli/cli/),
sans ouvrir de port sur Internet. Les tunnels peuvent aussi relier directement deux appareils, par exemple les terminaux
d’un entrepôt et leur serveur ERP sur un autre site.

**Nouveau en décembre 2026 :** des connexions liées par défaut à votre compte Procy, un paramètre de ports publics par organisation,
les tunnels entre appareils et un seul programme `procy` pour tous les systèmes. Voir [Nouveautés](/docs/whats-new/).

## Choisissez votre formule {#choose-your-path}

**Procy hébergé.** Nous faisons tourner le serveur pour vous sur [procy.sh](https://procy.sh). Inscrivez-vous avec Google ou Microsoft, profitez d’un essai gratuit,
invitez votre équipe et ajoutez des appareils en quelques minutes.
{{< button relref="/hosted/getting-started" >}}Démarrer sur procy.sh{{< /button >}}

**Auto-hébergé.** Faites tourner le même serveur open source sur votre propre machine, avec SQLite ou Postgres, et sur plusieurs nœuds si
vous en avez besoin.
{{< button relref="/self-hosting/quick-start" >}}Démarrage rapide en auto-hébergement{{< /button >}}

Les deux utilisent le même logiciel. La plupart des pages s’appliquent aux deux. Les pages et sections qui ne concernent que l’un des deux l’indiquent en
haut.

## Contenu de cette documentation {#whats-in-these-docs}

| Section | Ce qu’elle couvre |
| --- | --- |
| [Procy hébergé](/docs/hosted/) | Inscription, organisations, membres, autorisations, facturation et règles de pare-feu pour procy.sh. |
| [Appareils](/docs/devices/) | Installation et appairage du client, qui peut accéder à un appareil, groupes d’appareils, tags et libellés, état des mises à jour et supervision. |
| [Tunnels et accès à distance](/docs/remote-access/) | Tunnels SSH, RDP, VNC et web, à la demande ou permanents, et les proxys du navigateur. |
| [Commandes et automatisation](/docs/automation/) | Commandes, scripts et bibliothèque de scripts, planifications, envoi de fichiers et coffre-fort. |
| [API et CLI](/docs/api-and-cli/) | Jetons d’API et authentification, l’API REST et la ligne de commande `procy`. |
| [Auto-hébergement](/docs/self-hosting/) | Installer, sécuriser et faire évoluer votre propre serveur : HTTPS, Postgres, connexion avec Google ou Microsoft, 2FA. |

L’API REST est décrite dans la [référence de l’API](/docs/api/).

{{< hint type=note >}}
Les programmes, paquets et fichiers de configuration portent toujours les noms `rport` : `rportd` (serveur), `rport` (client),
`/etc/rport/rportd.conf` et `/etc/rport/rport.conf`.
{{< /hint >}}

## Aide et retours {#help-and-feedback}

- **Bogues et demandes de fonctionnalités :** [ouvrez une issue](https://github.com/pohcee/procy-server/issues) sur GitHub.
- **Questions et discussion :** rejoignez le [Discord de Procy](https://discord.gg/uyTU7WkCrx).
- **Support de Procy hébergé :** [support@procy.sh](mailto:support@procy.sh).
- **Signalements de sécurité :** [security@procy.sh](mailto:security@procy.sh). Merci de ne pas ouvrir d’issue publique.

## Pourquoi Procy ? {#why-procy}

Tout projet a besoin d’une mascotte, et la nôtre est un raton laveur : habile de ses pattes, actif la nuit, et très doué pour se faufiler
là où il n’était jamais censé aller. C’est exactement le travail d’un tunnel distant.

Le premier nom sur la table était **Cannie**. Il sonne comme *canny* (« futé » en anglais), ce qu’est précisément un raton laveur, et il
rappelle aussi *can*, la poubelle que tout raton laveur sait ouvrir. Malheureusement, la moitié d’Internet avait eu la même idée.

Nous nous sommes donc tournés vers le latin. Le genre du raton laveur est *Procyon*, et *callidus* signifie habile ou rusé : ***Procyon callidus***,
le raton laveur rusé. En prime, Procyon est aussi l’étoile la plus brillante du *Petit Chien* (*Canis Minor*), si bien qu’un peu de Cannie survit dans
le ciel nocturne.

*Procyon callidus* étant un peu long à prononcer, c’est devenu **Procy** (prononcez « PRO-si »). Cela ressemble beaucoup à *proxy* ; pour un
outil de tunnels et d’accès à distance, nous avons décidé d’y voir une fonctionnalité, pas un bogue.

## Licence et remerciements {#license-and-credits}

Procy est un logiciel open source sous [licence publique générale GNU Affero v3.0](https://github.com/pohcee/procy-server/blob/main/LICENSE)
(AGPL-3.0-only). Si vous exploitez une version modifiée en tant que service réseau, vous devez en proposer le code source aux
utilisateurs de ce service.

Procy prolonge les projets open source rport et OpenRPort. Leur code a été publié sous licence MIT et est
inclus selon ses conditions d’origine. La notice se trouve dans
[LICENSES/MIT-rport-openrport.txt](https://github.com/pohcee/procy-server/blob/main/LICENSES/MIT-rport-openrport.txt),
et le fichier [NOTICE](https://github.com/pohcee/procy-server/blob/main/NOTICE) donne les détails. Merci à
[jpillora/chisel](https://github.com/jpillora/chisel) pour les fondations des tunnels.
